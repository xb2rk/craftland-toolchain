// Package validate independently verifies an emitted bundle. It must not
// import the emitter/compiler package: it re-decodes the output wire blobs
// and manifest, then checks identity, proof, ownership, events, types and
// graph links against the declared assemblies and pinned generation context.
package validate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/compwire"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/generation"
)

// Options is the complete input to an independent validation run.
type Options struct {
	Files        map[string][]byte
	Identity     contract.BundleIdentity
	Proof        contract.Proof
	Context      *generation.Context
	EditorGenDir string
	Editor       generation.EditorDeclarations
}

type manifestDoc struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}

const (
	manifestFile = "ScriptManifest.json"

	opInvokeGraphFunc = 1012
	opStartGraphFunc  = 1013
	opSetGraphField   = 2002
	opGetGraphField   = 2003
	opGlobalEntity    = 10002
)

func genericDeclarationName(m *compwire.Msg) string {
	tag, _ := compwire.MsgVar(m, compwire.UgcTypeFieldGenericsID)
	t0, _ := compwire.MsgVar(m, compwire.UgcTypeFieldT0ID)
	t1, _ := compwire.MsgVar(m, compwire.UgcTypeFieldT1ID)
	switch {
	case tag == 1 && t1 == 0:
		return fmt.Sprintf("struct:List<%d>", t0)
	case tag == 216:
		return fmt.Sprintf("struct:Map<%d,%d>", t0, t1)
	default:
		return fmt.Sprintf("struct:generic:%d<%d,%d>", tag, t0, t1)
	}
}

func validateExternalGraphLink(f *compwire.Msg, fields map[string]bool, fieldID string) error {
	op, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
	if op != opGetGraphField || !fields[fieldID] {
		return fmt.Errorf("invalid external graph field reference")
	}
	params := compwire.MsgList(f, compwire.FuncCallerFieldParams)
	if len(params) == 0 {
		return fmt.Errorf("incomplete external graph field reference")
	}
	host := compwire.MsgFirst(params[0], compwire.VarValueFieldFuncValue)
	hostOp, _ := compwire.MsgVar(host, compwire.FuncCallerFieldType)
	if hostOp != opGlobalEntity || compwire.MsgStr(host, compwire.FuncCallerFieldName) != "Invoke GetGlobalEntity" ||
		len(compwire.MsgList(host, compwire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph receiver")
	}
	return nil
}

var callerKindTags = map[uint64]bool{55: true, 56: true, 1012: true, 1013: true, 1014: true, 1015: true}

// Validate returns a structured result; Result.Valid is true only when
// every check passes.
func Validate(opts Options) contract.ValidationResult {
	if err := ValidateErr(opts); err != nil {
		return contract.ValidationResult{Valid: false, Errors: []string{err.Error()}}
	}
	return contract.ValidationResult{Valid: true}
}

// ValidateErr performs the checks and returns the first failure.
func ValidateErr(opts Options) error {
	files := opts.Files
	if len(files) == 0 {
		return fmt.Errorf("validate: empty bundle")
	}
	if err := contract.VerifyIdentity(opts.Identity); err != nil {
		return fmt.Errorf("validate: identity: %w", err)
	}
	if opts.Proof.Identity != opts.Identity {
		return fmt.Errorf("validate: proof identity differs from bundle identity")
	}
	if opts.Proof.Version != contract.ValidatorVersion {
		return fmt.Errorf("validate: unsupported proof version %q", opts.Proof.Version)
	}
	if err := contract.VerifyProof(opts.Proof, files); err != nil {
		return fmt.Errorf("validate: proof: %w", err)
	}
	manifestData, ok := files[manifestFile]
	if !ok {
		return fmt.Errorf("validate: missing %s", manifestFile)
	}
	var manifest manifestDoc
	dec := json.NewDecoder(bytes.NewReader(manifestData))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&manifest); err != nil {
		return fmt.Errorf("validate: manifest: %w", err)
	}
	if len(manifest.GraphID2Path) == 0 {
		return fmt.Errorf("validate: manifest has no graph inventory")
	}
	if manifest.ScriptDepend == nil {
		return fmt.Errorf("validate: manifest has no ScriptDepend table")
	}

	// Decode every assembly and build the declared symbol tables.
	types := map[uint64]string{}
	enums := map[uint64]string{}
	components := map[uint64]string{}
	events := map[uint64]string{}
	apis := map[uint64]string{}
	propNames := map[uint64]string{}
	propOwners := map[uint64]uint64{}
	propsByOwner := map[uint64]map[uint64]bool{}
	declare := func(space string, id uint64, name string) error {
		if id == 0 || name == "" {
			return fmt.Errorf("validate: invalid %s declaration %d=%q", space, id, name)
		}
		var table map[uint64]string
		switch space {
		case "type":
			table = types
		case "enum":
			table = enums
		case "event":
			table = events
		case "api":
			table = apis
		}
		if old, exists := table[id]; exists && old != name {
			return fmt.Errorf("validate: %s %d conflicts: %q vs %q", space, id, old, name)
		}
		table[id] = name
		return nil
	}

	assemblies := map[string]*compwire.Msg{}
	var assemblyIDs []string
	for name := range files {
		if strings.HasSuffix(name, ".fccb") {
			assemblyIDs = append(assemblyIDs, name)
		}
	}
	sort.Strings(assemblyIDs)
	for _, name := range assemblyIDs {
		m, err := decodeBlob(files[name], "Assembly")
		if err != nil {
			return fmt.Errorf("validate: assembly %s: %w", name, err)
		}
		if err := checkUnknown(m, "Assembly"); err != nil {
			return fmt.Errorf("validate: assembly %s: %w", name, err)
		}
		assemblies[name] = m
		tree := compwire.MsgFirst(m, compwire.AssemblyFieldCustomTypeMap)
		for _, ty := range compwire.MsgList(tree, compwire.TypeTreeFieldTypeMap) {
			id, _ := compwire.MsgVar(ty, compwire.UgcTypeFieldID)
			name := compwire.MsgStr(ty, compwire.UgcTypeFieldName)
			declareKind, _ := compwire.MsgVar(ty, compwire.UgcTypeFieldDeclare)
			if name == "" && declareKind == 16 {
				// Structural generic declarations (List/Map instantiations)
				// carry no display name; give them a deterministic structural
				// identity so signature/store type references resolve.
				name = genericDeclarationName(ty)
			}
			if err := declare("type", id, name); err != nil {
				return err
			}
		}
		for _, en := range compwire.MsgList(m, compwire.AssemblyFieldCustomEnumData) {
			id, _ := compwire.MsgVar(en, compwire.EnumTypeFieldTypeID)
			if name := compwire.MsgStr(en, compwire.EnumTypeFieldName); name != "" {
				if err := declare("enum", id, name); err != nil {
					return err
				}
			}
		}
		for _, ev := range compwire.MsgList(m, compwire.AssemblyFieldCustomEventData) {
			id, _ := compwire.MsgVar(ev, compwire.CustomEventFieldID)
			if err := declare("event", id, compwire.MsgStr(ev, compwire.CustomEventFieldName)); err != nil {
				return err
			}
		}
		for _, api := range compwire.MsgList(m, 4) {
			id, _ := compwire.MsgVar(api, 2)
			if err := declare("api", id, compwire.MsgStr(api, 3)); err != nil {
				return err
			}
		}
		for _, prop := range compwire.MsgList(tree, compwire.TypeTreeFieldCmpProps) {
			id, _ := compwire.MsgVar(prop, compwire.TypePropFieldID)
			pname := compwire.MsgStr(prop, compwire.TypePropFieldName)
			if id == 0 || pname == "" {
				return fmt.Errorf("validate: assembly %s has invalid property %d=%q", name, id, pname)
			}
			if old := propNames[id]; old != "" && old != pname {
				return fmt.Errorf("validate: property %d conflicts: %q vs %q", id, old, pname)
			}
			propNames[id] = pname
		}
		for _, comp := range compwire.MsgList(tree, compwire.TypeTreeFieldComponents) {
			owner, _ := compwire.MsgVar(comp, compwire.TypeCompFieldID)
			ownerName := types[owner]
			if ownerName == "" {
				return fmt.Errorf("validate: assembly %s component %d has no type declaration", name, owner)
			}
			components[owner] = ownerName
			for _, pid := range compwire.MsgPacked(comp, compwire.TypeCompFieldProps) {
				if propNames[pid] == "" {
					return fmt.Errorf("validate: assembly %s component %s references undefined property %d", name, ownerName, pid)
				}
				if old, exists := propOwners[pid]; exists && old != owner {
					return fmt.Errorf("validate: property %d has multiple owners %d and %d", pid, old, owner)
				}
				propOwners[pid] = owner
				if propsByOwner[owner] == nil {
					propsByOwner[owner] = map[uint64]bool{}
				}
				propsByOwner[owner][pid] = true
			}
		}
	}
	for pid := range propNames {
		if _, owned := propOwners[pid]; !owned {
			return fmt.Errorf("validate: property %d (%s) has no owner", pid, propNames[pid])
		}
	}

	// Merge EditorGen declarations supplied by the caller (paired input).
	editor := opts.Editor
	for id, name := range editor.Components {
		if err := declare("type", id, name); err != nil {
			return err
		}
		components[id] = name
	}
	for id, name := range editor.Enums {
		if err := declare("enum", id, name); err != nil {
			return err
		}
	}
	for id, name := range editor.Events {
		if err := declare("event", id, name); err != nil {
			return err
		}
	}
	partial := generation.PartialFields{}
	if opts.EditorGenDir != "" {
		for id, field := range generation.ReadPartialFields(opts.EditorGenDir) {
			partial[id] = field
		}
	}
	for id, field := range editor.Properties {
		partial[id] = field
	}
	for id, field := range partial {
		if _, exists := propOwners[id]; exists {
			continue
		}
		if field.Owner == 0 || field.Component == "" || field.Name == "" {
			// Ignore synthetic zero fields rather than accepting an empty owner.
			continue
		}
		propOwners[id] = field.Owner
		propNames[id] = field.Name
	}
	var resourceKeys map[uint64]string
	if opts.EditorGenDir != "" {
		resourceKeys = generation.ResourceKeyIDs(opts.EditorGenDir)
	}

	// Validate graph inventory and graph blobs.
	graphs := map[string]*compwire.Msg{}
	graphsByID := map[string]*compwire.Msg{}
	for gid, rel := range manifest.GraphID2Path {
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid || strings.Contains(gid, "\\") {
			return fmt.Errorf("validate: invalid graph ID %q", gid)
		}
		if !strings.HasSuffix(rel, ".fcg") {
			return fmt.Errorf("validate: graph path %q is not an .fcg", rel)
		}
		if source := generation.BlobSourcePath(gid); strings.TrimPrefix(source, "./") != strings.TrimPrefix(rel, "./") {
			return fmt.Errorf("validate: graph ID %q does not bind to %q", gid, rel)
		}
		data, ok := files[gid]
		if !ok {
			return fmt.Errorf("validate: missing graph blob %q", gid)
		}
		g, err := decodeBlob(data, "Graph")
		if err != nil {
			return fmt.Errorf("validate: graph %s (%s): %w", gid, rel, err)
		}
		if err := checkUnknown(g, "Graph"); err != nil {
			return fmt.Errorf("validate: graph %s: %w", gid, err)
		}
		if got := compwire.MsgStr(g, compwire.GraphFieldID); got != gid {
			return fmt.Errorf("validate: graph %s (%s) carries ID %q", gid, rel, got)
		}
		graphs[rel] = g
		graphsByID[gid] = g
	}
	for name := range files {
		if name == manifestFile || strings.HasSuffix(name, ".fccb") || strings.HasSuffix(name, ".json") {
			continue
		}
		if _, known := graphsByID[name]; !known {
			return fmt.Errorf("validate: unreferenced graph blob %q", name)
		}
	}

	// Validate ScriptDepend rows and collect partial property allowances.
	allowedProps := map[string]map[uint64]bool{}
	for graphID, row := range manifest.ScriptDepend {
		if !filepath.IsLocal(graphID) || filepath.Base(graphID) != graphID || strings.Contains(graphID, "\\") {
			return fmt.Errorf("validate: invalid dependency key %q", graphID)
		}
		if manifest.GraphID2Path[graphID] == "" {
			if _, ok := files[graphID+".fccb"]; !ok {
				return fmt.Errorf("validate: orphan dependency row %q", graphID)
			}
		}
		for _, script := range row.Scripts {
			if !filepath.IsLocal(script) || filepath.Base(script) != script || strings.Contains(script, "\\") {
				return fmt.Errorf("validate: %s: invalid script dependency %q", graphID, script)
			}
			if manifest.GraphID2Path[script] == "" {
				if _, ok := files[script+".fccb"]; !ok {
					return fmt.Errorf("validate: %s: missing script dependency %q", graphID, script)
				}
			}
		}
		for _, id := range row.ComponentItems {
			if !resolvesType(types, components, id) && !ctxScalar(opts.Context, id) && resourceKeys[id] == "" {
				return fmt.Errorf("validate: %s: ComponentItems has no declaration for %d", graphID, id)
			}
		}
		for _, id := range row.EnumItems {
			if !resolvesEnum(enums, types, id, opts.Context) && resourceKeys[id] == "" {
				return fmt.Errorf("validate: %s: EnumItems has no declaration for %d", graphID, id)
			}
		}
		for _, id := range row.EventItems {
			if !resolvesEvent(events, id, opts.Context) {
				return fmt.Errorf("validate: %s: EventItems has no declaration for %d", graphID, id)
			}
		}
		allowed := map[uint64]bool{}
		for ownerKey, ids := range row.PartialPropItems {
			owner, err := strconv.ParseUint(ownerKey, 10, 64)
			if err != nil || strconv.FormatUint(owner, 10) != ownerKey {
				return fmt.Errorf("validate: %s: invalid partial owner %q", graphID, ownerKey)
			}
			for _, id := range ids {
				if !propertyOwnedBy(owner, id, types, components, propNames, propOwners, partial, opts.Context) {
					return fmt.Errorf("validate: %s: PropID %d does not belong to owner %d", graphID, id, owner)
				}
				allowed[id] = true
			}
		}
		allowedProps[graphID] = allowed
	}

	// Build generation maps for the shared signature validator.
	gm := generation.GenMaps{TypeByID: map[uint64]string{}, EnumByTID: map[uint64]generation.EnumInfo{}}
	for id, name := range types {
		gm.TypeByID[id] = name
	}
	for id, name := range enums {
		gm.EnumByTID[id] = generation.EnumInfo{Name: name}
	}
	for id, name := range editor.Components {
		gm.TypeByID[id] = name
	}
	for id, name := range editor.Enums {
		gm.EnumByTID[id] = generation.EnumInfo{Name: name}
	}
	for id := range resourceKeys {
		if _, ok := gm.EnumByTID[id]; !ok {
			gm.EnumByTID[id] = generation.EnumInfo{}
		}
	}

	// Graph member inventory for link validation.
	type graphMembers struct {
		functions map[string]string // FuncCaller.ID -> name
		fields    map[string]bool
	}
	members := map[string]graphMembers{}
	for gid, g := range graphsByID {
		m := graphMembers{functions: map[string]string{}, fields: map[string]bool{}}
		for _, f := range compwire.MsgList(g, compwire.GraphFieldFunctions) {
			m.functions[compwire.MsgStr(f, compwire.FuncCallerFieldID)] = compwire.MsgStr(f, compwire.FuncCallerFieldName)
		}
		for _, v := range compwire.MsgList(g, compwire.GraphFieldVariables) {
			m.fields[compwire.MsgStr(v, compwire.VarDefFieldID)] = true
		}
		members[gid] = m
	}

	for gid, g := range graphsByID {
		rel := manifest.GraphID2Path[gid]
		if opts.Context != nil {
			if err := generation.ValidateGraphSignatures(files[gid], gm, opts.Context); err != nil {
				return fmt.Errorf("validate: %s: %w", rel, err)
			}
		}
		// Rule event listeners must reference declared events.
		for _, rule := range compwire.MsgList(g, compwire.GraphFieldRules) {
			if id, ok := compwire.MsgVar(rule, compwire.RuleFieldEventType); ok && id != 0 {
				if !resolvesEvent(events, id, opts.Context) {
					return fmt.Errorf("validate: %s: unresolved rule event %d", rel, id)
				}
			}
			if c := compwire.MsgFirst(rule, compwire.RuleFieldCallerData); c != nil {
				if err := checkCallerRoles(c, opts.Context, events, allowedProps[gid], rel); err != nil {
					return err
				}
			}
		}
		for _, fn := range compwire.MsgList(g, compwire.GraphFieldFunctions) {
			if err := checkCallerRoles(fn, opts.Context, events, allowedProps[gid], rel); err != nil {
				return err
			}
		}
		for _, v := range compwire.MsgList(g, compwire.GraphFieldVariables) {
			if vv := compwire.MsgFirst(v, compwire.VarDefFieldValue); vv != nil {
				if err := checkVVRoles(vv, opts.Context, events, allowedProps[gid], rel); err != nil {
					return err
				}
			}
		}
		// Cross-graph links require a recorded dependency edge.
		row := manifest.ScriptDepend[gid]
		if err := walkCallers(g, "Graph", func(f *compwire.Msg) error {
			op, _ := compwire.MsgVar(f, compwire.FuncCallerFieldType)
			fn := op == opInvokeGraphFunc || op == opStartGraphFunc
			if !fn && op != opGetGraphField && op != opSetGraphField {
				return nil
			}
			p := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			if len(p) < 3 {
				return fmt.Errorf("%s: incomplete graph link", rel)
			}
			to := compwire.MsgStr(p[1], compwire.VarValueFieldStringValue)
			at := compwire.MsgStr(p[2], compwire.VarValueFieldStringValue)
			if fields, external := opts.Editor.Graphs[to]; external {
				if manifest.GraphID2Path[to] != "" || containsString(row.Scripts, to) {
					return fmt.Errorf("%s: external graph registration appears in project inventory", rel)
				}
				if err := validateExternalGraphLink(f, fields, at); err != nil {
					return fmt.Errorf("%s: %w", rel, err)
				}
				return nil
			}
			target, ok := members[to]
			if !ok || manifest.GraphID2Path[to] == "" {
				return fmt.Errorf("%s: unknown graph link target %q", rel, to)
			}
			if to != gid && !containsString(row.Scripts, to) {
				return fmt.Errorf("%s: graph link %q missing from Scripts dependency", rel, to)
			}
			if fn {
				name := strings.TrimPrefix(compwire.MsgStr(f, compwire.FuncCallerFieldName), "Invoke ")
				if target.functions[at] == "" || target.functions[at] != name {
					return fmt.Errorf("%s: function %q does not belong to linked graph", rel, name)
				}
			} else if !target.fields[at] {
				return fmt.Errorf("%s: property %q does not belong to linked graph", rel, at)
			}
			return nil
		}); err != nil {
			return fmt.Errorf("validate: %w", err)
		}
	}
	if err := validateForceExports(manifest, files); err != nil {
		return err
	}
	return nil
}

func validateForceExports(manifest manifestDoc, files map[string][]byte) error {
	for gid, list := range manifest.ForceExportScripts {
		if manifest.GraphID2Path[gid] == "" {
			return fmt.Errorf("validate: ForceExportScripts references unknown graph %q", gid)
		}
		for _, item := range list {
			if item != gid && manifest.GraphID2Path[item] == "" {
				return fmt.Errorf("validate: ForceExportScripts references unknown script %q", item)
			}
		}
	}
	return nil
}

func checkCallerRoles(f *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	return walkFuncTree(f, false, ctx, events, allowed, rel)
}

func checkVVRoles(v *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldListValue) {
		if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldFuncValue) {
		if err := checkCallerRoles(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, compwire.VarValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldKeys) {
			if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldValues) {
			if err := checkVVRoles(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

func walkFuncTree(f *compwire.Msg, declared bool, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if f == nil {
		return nil
	}
	if ctx != nil {
		role := ctx.RoleOf(f)
		if role.Space != "" && role.Position >= 0 {
			args := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			if role.Position < len(args) {
				arg := args[role.Position]
				if id, ok := compwire.MsgVar(arg, compwire.VarValueFieldInt64Value); ok {
					switch role.Space {
					case "event":
						if !resolvesEvent(events, id, ctx) {
							return fmt.Errorf("validate: %s: unresolved event operand %d (%s)", rel, id, compwire.MsgStr(f, compwire.FuncCallerFieldName))
						}
					case "prop":
						if int64(id) > 0 && !ctx.ReservedID(id) && !allowed[id] {
							return fmt.Errorf("validate: %s: unbound property operand %d (%s)", rel, id, compwire.MsgStr(f, compwire.FuncCallerFieldName))
						}
					}
				}
			}
		}
	}
	for _, p := range compwire.MsgList(f, compwire.FuncCallerFieldParams) {
		if err := checkVVSub(p, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, sub := range compwire.MsgList(f, compwire.FuncCallerFieldSubCallerData) {
		if err := walkFuncTree(sub, false, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	return nil
}

func checkVVSub(v *compwire.Msg, ctx *generation.Context, events map[uint64]string, allowed map[uint64]bool, rel string) error {
	if v == nil {
		return nil
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldListValue) {
		if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	for _, x := range compwire.MsgList(v, compwire.VarValueFieldFuncValue) {
		if err := walkFuncTree(x, false, ctx, events, allowed, rel); err != nil {
			return err
		}
	}
	if mv := compwire.MsgFirst(v, compwire.VarValueFieldMapValue); mv != nil {
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldKeys) {
			if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
		for _, x := range compwire.MsgList(mv, compwire.MapValueFieldValues) {
			if err := checkVVSub(x, ctx, events, allowed, rel); err != nil {
				return err
			}
		}
	}
	return nil
}

func walkCallers(m *compwire.Msg, schema string, visit func(*compwire.Msg) error) error {
	if m == nil {
		return nil
	}
	if schema == "FuncCaller" {
		if err := visit(m); err != nil {
			return err
		}
	}
	for field, values := range m.V {
		spec := compwire.Schemas[schema][field]
		for _, value := range values {
			if sub, ok := value.(*compwire.Msg); ok {
				if err := walkCallers(sub, spec.Sub, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resolvesType(types, components map[uint64]string, id uint64) bool {
	return types[id] != "" || components[id] != ""
}

func ctxScalar(ctx *generation.Context, id uint64) bool {
	if ctx == nil {
		return false
	}
	return ctx.ScalarNames()[id] != "" || len(ctx.Registry.TypeAliases[id]) > 0
}

func resolvesEnum(enums, types map[uint64]string, id uint64, ctx *generation.Context) bool {
	if enums[id] != "" {
		return true
	}
	if ctx != nil {
		if _, ok := ctx.Registry.Enums[id]; ok {
			return true
		}
	}
	return false
}

func resolvesEvent(events map[uint64]string, id uint64, ctx *generation.Context) bool {
	if id == 0 || id == ^uint64(0) || id == ^uint64(1) {
		return true
	}
	if events[id] != "" {
		return true
	}
	if ctx != nil {
		return ctx.StableOperand("event", id)
	}
	return false
}

func propertyOwnedBy(owner, id uint64, types, components map[uint64]string, propNames map[uint64]string, propOwners map[uint64]uint64, partial generation.PartialFields, ctx *generation.Context) bool {
	if pidOwner, ok := propOwners[id]; ok {
		if pidOwner == owner {
			return true
		}
		// EditorGen partial fields carry the canonical component owner.
		if field, ok := partial[id]; ok && field.Owner == owner {
			return true
		}
	}
	if field, ok := partial[id]; ok {
		if field.Owner != owner {
			// Owner aliases are only accepted when both sides resolve.
			if ctx == nil || !ctx.OwnerMatches(owner, field.Component) || !ctx.OwnerMatches(owner, componentName(types, components, field.Owner)) {
				return false
			}
		}
		return ctx == nil || field.Component == "" || componentName(types, components, owner) == field.Component || ctx.OwnerMatches(owner, field.Component)
	}
	if pname := propNames[id]; pname != "" {
		dot := strings.IndexByte(pname, '.')
		if dot > 0 && componentName(types, components, owner) == pname[:dot] {
			return true
		}
	}
	if ctx != nil {
		for _, p := range ctx.Registry.Properties[int64(id)] {
			dot := strings.LastIndexByte(p, '.')
			if dot > 0 && ctx.OwnerMatches(owner, p[:dot]) {
				return true
			}
		}
	}
	return false
}

func componentName(types, components map[uint64]string, id uint64) string {
	if name := components[id]; name != "" {
		return name
	}
	return types[id]
}

func decodeBlob(data []byte, schema string) (*compwire.Msg, error) {
	var wrapped bool
	for _, f := range compwire.ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		return nil, fmt.Errorf("missing UGC blob envelope")
	}
	inner := compwire.UnwrapBlob(data)
	if len(inner) == 0 {
		return nil, fmt.Errorf("empty %s payload", schema)
	}
	m := compwire.DecodeMsg(inner, schema)
	if m == nil {
		return nil, fmt.Errorf("unreadable %s payload", schema)
	}
	return m, nil
}

func checkUnknown(m *compwire.Msg, schema string) error {
	if m == nil {
		return nil
	}
	if len(m.U) != 0 {
		return fmt.Errorf("unknown %s field(s)", schema)
	}
	for field, values := range m.V {
		spec := compwire.Schemas[schema][field]
		for _, v := range values {
			if sub, ok := v.(*compwire.Msg); ok {
				if err := checkUnknown(sub, spec.Sub); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
