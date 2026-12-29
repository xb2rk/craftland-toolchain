package validate

// Per-graph semantic checks: signature type resolution, rule
// events, caller operand roles, cross-graph links, and
// force-export consistency (V1 internal/validate graph.go +
// the checkGraph closure in validate.go).

import (
	"fmt"
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

func validateForceExports(manifest assembly.ScriptManifest, fail failFunc) {
	for _, gid := range contract.SortedKeys(manifest.ForceExportScripts) {
		list := manifest.ForceExportScripts[gid]
		if manifest.GraphID2Path[gid] == "" {
			fail(RuleInventory, "validate: ForceExportScripts references unknown graph %q", gid)
		}
		for _, item := range list {
			if item != gid && manifest.GraphID2Path[item] == "" {
				fail(RuleInventory, "validate: ForceExportScripts references unknown script %q", item)
			}
		}
	}
}

// checkGraph runs signature, rule-event, caller-role and
// cross-graph link checks for one graph.
func (t *symbolTables) checkGraph(gid string, g *wire.Msg, manifest assembly.ScriptManifest, members map[string]graphMembers, allowedProps map[dialect.ID]bool, opts Options, fail failFunc) {
	rel := manifest.GraphID2Path[gid]
	row := manifest.ScriptDepend[gid]

	// One generic caller walk runs both signature-type and
	// cross-graph link checks per caller (Phase 10.3: previously
	// two identical schema traversals). The diagnostic set is
	// unchanged; within a graph, signature/link diagnostics now
	// interleave in walk order instead of grouping by check.
	_ = walkCallers(g, func(f *wire.Msg) error {
		t.checkCallerSignature(f, rel, fail)
		t.checkGraphLink(f, gid, rel, manifest, members, row, fail)
		return nil
	})

	// Rule events must resolve; rule/function/variable
	// caller trees carry role-checked operands.
	for _, rule := range g.GetMessages(wire.Graph_Rules) {
		if raw, ok := rule.GetVar(wire.Rule_EventType); ok {
			if id := dialect.IDFromUint64(raw); id != 0 && !t.resolvesEvent(id) {
				fail(RuleUnresolved, "validate: %s: unresolved rule event %d", rel, id)
			}
		}
		if c := rule.GetMessage(wire.Rule_CallerData); c != nil {
			t.checkCallerRoles(c, allowedProps, opts, rel, fail)
		}
	}
	for _, fn := range g.GetMessages(wire.Graph_Functions) {
		t.checkCallerRoles(fn, allowedProps, opts, rel, fail)
	}
	for _, v := range g.GetMessages(wire.Graph_Variables) {
		if vv := v.GetMessage(wire.VarDef_Value); vv != nil {
			t.checkVVRoles(vv, allowedProps, opts, rel, fail)
		}
	}
}

// checkCallerSignature verifies every type ID carried by one
// caller (return, params, def-param infos) resolves.
func (t *symbolTables) checkCallerSignature(f *wire.Msg, rel string, fail failFunc) {
	if rt, ok := f.GetVar(wire.FuncCaller_ReturnType); ok {
		rid := dialect.IDFromUint64(rt)
		if rid != 0 && !rid.IsReturnSentinel() && !t.resolvesTypeLike(rid) {
			fail(RuleUnresolved, "validate: %s: unresolved return type %d", rel, rid)
		}
	}
	for _, pt := range packedIDs(f.GetPacked(wire.FuncCaller_ParamTypes)) {
		if pt != 0 && !t.resolvesTypeLike(pt) {
			fail(RuleUnresolved, "validate: %s: unresolved param type %d", rel, pt)
		}
	}
	for _, dp := range f.GetMessages(wire.FuncCaller_DefParamInfos) {
		for _, fld := range []wire.Field{wire.FuncDefParam_Type, wire.FuncDefParam_OutType} {
			if v, ok := dp.GetVar(fld); ok {
				vid := dialect.IDFromUint64(v)
				if vid != 0 && !t.resolvesTypeLike(vid) {
					fail(RuleUnresolved, "validate: %s: unresolved def param type %d", rel, vid)
				}
			}
		}
	}
}

// checkGraphLink verifies one caller's cross-graph link
// target against the member inventory and the recorded
// Scripts dependency edge (or the editor-graph rules).
func (t *symbolTables) checkGraphLink(f *wire.Msg, gid, rel string, manifest assembly.ScriptManifest, members map[string]graphMembers, row assembly.DependencyRow, fail failFunc) {
	op, _ := f.GetVar(wire.FuncCaller_Type)
	isFunc := op == opInvokeGraphFunc || op == opStartGraphFunc
	if !isFunc && op != opGetGraphField && op != opSetGraphField {
		return
	}
	p := f.GetMessages(wire.FuncCaller_Params)
	if len(p) < 3 {
		fail(RuleLink, "validate: %s: incomplete graph link", rel)
		return
	}
	to := p[1].GetString(wire.VarValue_StringValue)
	at := p[2].GetString(wire.VarValue_StringValue)
	if ext, external := t.editorGraphs[to]; external {
		if manifest.GraphID2Path[to] != "" || containsString(row.Scripts, to) {
			fail(RuleLink, "validate: %s: external graph registration appears in project inventory", rel)
			return
		}
		if err := validateExternalGraphLink(f, ext, at, op); err != nil {
			fail(RuleLink, "validate: %s: %v", rel, err)
		}
		return
	}
	target, ok := members[to]
	if !ok || manifest.GraphID2Path[to] == "" {
		fail(RuleLink, "validate: %s: unknown graph link target %q", rel, to)
		return
	}
	if to != gid && !containsString(row.Scripts, to) {
		fail(RuleLink, "validate: %s: graph link %q missing from Scripts dependency", rel, to)
		return
	}
	if isFunc {
		name := strings.TrimPrefix(f.GetString(wire.FuncCaller_Name), "Invoke ")
		if target.functions[at] == "" || target.functions[at] != name {
			fail(RuleLink, "validate: %s: function %q does not belong to linked graph", rel, name)
		}
	} else if !target.fields[at] {
		fail(RuleLink, "validate: %s: property %q does not belong to linked graph", rel, at)
	}
	return
}

// validateExternalGraphLink pins an editor-registered graph
// field read: GetGraphField whose receiver is the parameterless
// Invoke GetGlobalEntity (V1 validateExternalGraphLink, with
// the snapshot's FieldIDs values as the field set).
func validateExternalGraphLink(f *wire.Msg, ext toolchain.EditorGraph, fieldID string, op uint64) error {
	if op != opGetGraphField {
		return fmt.Errorf("invalid external graph field reference")
	}
	found := false
	for _, regID := range ext.FieldIDs {
		if regID == fieldID {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("invalid external graph field reference")
	}
	params := f.GetMessages(wire.FuncCaller_Params)
	if len(params) == 0 {
		return fmt.Errorf("incomplete external graph field reference")
	}
	host := params[0].GetMessage(wire.VarValue_FuncValue)
	hostOp, _ := host.GetVar(wire.FuncCaller_Type)
	if hostOp != opGlobalEntity || host.GetString(wire.FuncCaller_Name) != "Invoke GetGlobalEntity" ||
		len(host.GetMessages(wire.FuncCaller_Params)) != 0 {
		return fmt.Errorf("invalid external graph receiver")
	}
	return nil
}

func (t *symbolTables) checkCallerRoles(f *wire.Msg, allowed map[dialect.ID]bool, opts Options, rel string, fail failFunc) {
	t.walkFuncTree(f, allowed, opts, rel, fail)
}

func (t *symbolTables) checkVVRoles(v *wire.Msg, allowed map[dialect.ID]bool, opts Options, rel string, fail failFunc) {
	if v == nil {
		return
	}
	for _, x := range v.GetMessages(wire.VarValue_ListValue) {
		t.checkVVRoles(x, allowed, opts, rel, fail)
	}
	for _, x := range v.GetMessages(wire.VarValue_FuncValue) {
		t.checkCallerRoles(x, allowed, opts, rel, fail)
	}
	if mv := v.GetMessage(wire.VarValue_MapValue); mv != nil {
		for _, x := range mv.GetMessages(wire.MapValue_Keys) {
			t.checkVVRoles(x, allowed, opts, rel, fail)
		}
		for _, x := range mv.GetMessages(wire.MapValue_Values) {
			t.checkVVRoles(x, allowed, opts, rel, fail)
		}
	}
}

func (t *symbolTables) walkFuncTree(f *wire.Msg, allowed map[dialect.ID]bool, opts Options, rel string, fail failFunc) {
	if f == nil {
		return
	}
	args := f.GetMessages(wire.FuncCaller_Params)
	if opts.Roles != nil {
		if role, ok := opts.Roles[func() uint64 { c, _ := f.GetVar(wire.FuncCaller_Type); return c }()]; ok && role.Position >= 0 {
			if role.Position < len(args) {
				if raw, ok := args[role.Position].GetVar(wire.VarValue_Int64Value); ok {
					id := dialect.IDFromUint64(raw)
					switch role.Space {
					case assembly.SpaceEvent:
						if !t.resolvesEvent(id) {
							fail(RuleUnresolved, "validate: %s: unresolved event operand %d (%s)", rel, id, f.GetString(wire.FuncCaller_Name))
						}
					case assembly.SpaceProp:
						// Allocated-range property operands must
						// be bound by the graph's
						// PartialPropItems (provenance predicate,
						// dialect-owned range law — D6).
						if id.IsAllocated() && !allowed[id] {
							fail(RuleUnresolved, "validate: %s: unbound property operand %d (%s)", rel, id, f.GetString(wire.FuncCaller_Name))
						}
					}
				}
			}
		}
	}
	for _, p := range args {
		t.checkVVSub(p, allowed, opts, rel, fail)
	}
	for _, sub := range f.GetMessages(wire.FuncCaller_SubCallerData) {
		t.walkFuncTree(sub, allowed, opts, rel, fail)
	}
}

func (t *symbolTables) checkVVSub(v *wire.Msg, allowed map[dialect.ID]bool, opts Options, rel string, fail failFunc) {
	if v == nil {
		return
	}
	for _, x := range v.GetMessages(wire.VarValue_ListValue) {
		t.checkVVSub(x, allowed, opts, rel, fail)
	}
	for _, x := range v.GetMessages(wire.VarValue_FuncValue) {
		t.walkFuncTree(x, allowed, opts, rel, fail)
	}
	if mv := v.GetMessage(wire.VarValue_MapValue); mv != nil {
		for _, x := range mv.GetMessages(wire.MapValue_Keys) {
			t.checkVVSub(x, allowed, opts, rel, fail)
		}
		for _, x := range mv.GetMessages(wire.MapValue_Values) {
			t.checkVVSub(x, allowed, opts, rel, fail)
		}
	}
}
