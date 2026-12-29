package validate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// Diagnostic rules emitted by this package. One rule per check
// family so mutation fixtures can pin the exact rejection.
const (
	RuleInvalid      contract.RuleID = "validate.invalid"
	RuleUnknownField contract.RuleID = "validate.unknown_field"
	RuleUnresolved   contract.RuleID = "validate.unresolved"
	RuleOwner        contract.RuleID = "validate.owner"
	RuleLink         contract.RuleID = "validate.link"
	RuleInventory    contract.RuleID = "validate.inventory"
)

// Options is the complete input to an independent validation
// run. Files is the materialized bundle tree (assembly.Bundle
// .Files shape). Editor may be nil (hermetic bundles validate
// against assembly-declared tables only). Roles maps a
// FuncCaller opcode code to the operand-role profile (V1
// generation registry); nil skips caller-role checks, exactly
// as V1 skipped signature checks without a Context.
type Options struct {
	Files  map[string][]byte
	Editor *toolchain.EditorSnapshot
	// Mirror is the stock builtin mirror (BuiltinSymbol.json
	// tables): builtin assemblies are not part of the bundle,
	// so stock type/enum/component/prop/event references
	// resolve from these declarations, exactly like V1's
	// generation.Context tables.
	Mirror *toolchain.Mirror
	// AllocatedEnums maps locally allocated editor enum IDs
	// (negative snapshot enums allocated by the session
	// symbol phase) to their names.
	AllocatedEnums map[dialect.ID]string
	// DerivedIDs maps allocator-interned derived type IDs
	// (collection/func shapes from the session symbol phase)
	// to their structural keys. Stock declares no assembly
	// entry for func-class derived IDs either (probe P8:
	// signature-class IDs appear only in caller ReturnType),
	// so they resolve from this table, exactly like V1's
	// generation.Context derived tables.
	DerivedIDs map[dialect.ID]string
	Roles      map[uint64]assembly.OperandRole
	// Workers caps the per-graph fan-out pools; 0 selects
	// parallel.Effective's default. Diagnostics are identical
	// for any worker count (canonical-order merges).
	Workers int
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

// Validate re-checks a bundle from its bytes alone and returns
// every failure found as diagnostics (empty Bag = valid).
// Checks whose inputs are missing (undecodable manifest,
// missing graph blob) report and skip only their dependents,
// so one tamper yields its own rejection, not a cascade.
func Validate(opts Options) *contract.Bag {
	bag := &contract.Bag{}
	fail := func(rule contract.RuleID, format string, args ...any) {
		bag.Errorf(rule, contract.PhaseValidate, contract.Span{}, format, args...)
	}
	files := opts.Files
	if len(files) == 0 {
		fail(RuleInvalid, "validate: empty bundle")
		return bag
	}
	manifestData, ok := files[assembly.ScriptManifestFileName]
	if !ok {
		fail(RuleInventory, "validate: missing %s", assembly.ScriptManifestFileName)
		return bag
	}
	var manifest manifestDoc
	dec := json.NewDecoder(bytes.NewReader(manifestData))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&manifest); err != nil {
		fail(RuleInvalid, "validate: manifest: %v", err)
		return bag
	}
	if len(manifest.GraphID2Path) == 0 {
		fail(RuleInventory, "validate: manifest has no graph inventory")
	}
	if manifest.ScriptDepend == nil {
		fail(RuleInventory, "validate: manifest has no ScriptDepend table")
	}

	t := newSymbolTables(opts.Editor)
	t.loadAssemblies(files, fail)
	t.mergeEditor(opts.Editor, fail)
	t.mergeMirror(opts.Mirror, fail)
	for id, name := range opts.AllocatedEnums {
		t.declare(wire.EnumType_TypeID, id, name, fail)
	}
	for id := range opts.DerivedIDs {
		t.derived[id] = true
	}
	t.validateAliases(fail)
	t.mergeEditorProps(opts.Editor)

	// Graph inventory: every declared graph must exist, decode,
	// carry its own ID, and bind to its manifest path.
	graphsByID := inventoryGraphs(files, manifest, opts.Workers, bag, fail)

	// ScriptDepend rows: IDs must resolve, partial props must
	// belong to their declared owner.
	allowedProps := t.checkScriptDepend(files, manifest, opts.Workers, bag)

	// Per-graph semantic checks (signatures, rule events,
	// caller roles, cross-graph links).
	t.checkAllGraphs(graphsByID, manifest, allowedProps, opts, bag)

	validateForceExports(manifest, fail)
	return bag
}

// inventoryGraphs decodes every declared graph blob in parallel
// (per-graph Bags merged in sorted-gid order), then flags
// unreferenced files. Diagnostics land in bag in gid order.
func inventoryGraphs(files map[string][]byte, manifest manifestDoc, workers int, bag *contract.Bag, fail failFunc) map[string]*wire.Msg {
	// Graph inventory: every declared graph must exist, decode,
	// carry its own ID, and bind to its manifest path. Decoding
	// is independent per graph (files/manifest read-only), so it
	// fans out on the pool into per-index slots (Phase 9.3,
	// second wave); diagnostics and the graphsByID table rebuild
	// in sorted-gid order below.
	inventoryGids := contract.SortedKeys(manifest.GraphID2Path)
	decoded := make([]*wire.Msg, len(inventoryGids))
	decodeBags := make([]*contract.Bag, len(inventoryGids))
	parallel.ForContext(context.Background(), parallel.Effective(workers), len(inventoryGids), func(_, i int) {
		gid := inventoryGids[i]
		localBag := &contract.Bag{}
		defer func() { decodeBags[i] = localBag }()
		fail := func(rule contract.RuleID, format string, args ...any) {
			localBag.Errorf(rule, contract.PhaseValidate, contract.Span{}, format, args...)
		}
		rel := manifest.GraphID2Path[gid]
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid || strings.Contains(gid, "\\") {
			fail(RuleInventory, "validate: invalid graph ID %q", gid)
			return
		}
		if !strings.HasSuffix(rel, ".fcg") {
			fail(RuleInventory, "validate: graph path %q is not an .fcg", rel)
			return
		}
		if source := assembly.BlobSourcePath(gid); strings.TrimPrefix(source, "./") != strings.TrimPrefix(rel, "./") {
			fail(RuleInventory, "validate: graph ID %q does not bind to %q", gid, rel)
			return
		}
		data, ok := files[gid]
		if !ok {
			fail(RuleInventory, "validate: missing graph blob %q", gid)
			return
		}
		g := wire.DecodeBlob(data, wire.MsgGraph)
		if g == nil {
			fail(RuleInvalid, "validate: graph %s (%s): missing UGC blob envelope or empty payload", gid, rel)
			return
		}
		if err := checkUnknown(g); err != nil {
			fail(RuleUnknownField, "validate: graph %s: %v", gid, err)
		}
		if got := g.GetString(wire.Graph_ID); got != gid {
			fail(RuleInventory, "validate: graph %s (%s) carries ID %q", gid, rel, got)
			return
		}
		decoded[i] = g
	})
	graphsByID := map[string]*wire.Msg{}
	for i, gid := range inventoryGids {
		if b := decodeBags[i]; b != nil {
			for _, d := range b.Items() {
				bag.Add(d)
			}
		}
		if decoded[i] != nil {
			graphsByID[gid] = decoded[i]
		}
	}
	for _, name := range contract.SortedKeys(files) {
		if name == assembly.ScriptManifestFileName || strings.HasSuffix(name, ".fccb") || strings.HasSuffix(name, ".json") {
			continue
		}
		if _, known := graphsByID[name]; !known {
			fail(RuleInventory, "validate: unreferenced graph blob %q", name)
		}
	}
	return graphsByID
}

// checkScriptDepend validates ScriptDepend rows in parallel
// (per-gid Bags merged in sorted order) and returns each
// graph's allowed partial-prop set for the per-graph checks.
func (t *symbolTables) checkScriptDepend(files map[string][]byte, manifest manifestDoc, workers int, bag *contract.Bag) map[string]map[dialect.ID]bool {
	// ScriptDepend rows: IDs must resolve, partial props must
	// belong to their declared owner.
	// Dependency rows check independently per gid (symbol
	// tables/files read-only; the allowed set is built locally),
	// so this loop fans out the same way (Phase 9.3 wave 2).
	depGids := contract.SortedKeys(manifest.ScriptDepend)
	allowedSlots := make([]map[dialect.ID]bool, len(depGids))
	depBags := make([]*contract.Bag, len(depGids))
	parallel.ForContext(context.Background(), parallel.Effective(workers), len(depGids), func(_, i int) {
		gid := depGids[i]
		localBag := &contract.Bag{}
		defer func() { depBags[i] = localBag }()
		fail := func(rule contract.RuleID, format string, args ...any) {
			localBag.Errorf(rule, contract.PhaseValidate, contract.Span{}, format, args...)
		}
		row := manifest.ScriptDepend[gid]
		if !filepath.IsLocal(gid) || filepath.Base(gid) != gid || strings.Contains(gid, "\\") {
			fail(RuleInventory, "validate: invalid dependency key %q", gid)
			return
		}
		if manifest.GraphID2Path[gid] == "" {
			if _, ok := files[gid+".fccb"]; !ok {
				fail(RuleInventory, "validate: orphan dependency row %q", gid)
			}
		}
		for _, script := range row.Scripts {
			if !filepath.IsLocal(script) || filepath.Base(script) != script || strings.Contains(script, "\\") {
				fail(RuleInventory, "validate: %s: invalid script dependency %q", gid, script)
				continue
			}
			if manifest.GraphID2Path[script] == "" {
				if _, ok := files[script+".fccb"]; !ok {
					fail(RuleInventory, "validate: %s: missing script dependency %q", gid, script)
				}
			}
		}
		// Manifest rows stay uint64 on the wire artifact; the
		// typed conversion happens here, at validate's JSON edge.
		for _, raw := range row.ComponentItems {
			id := dialect.IDFromUint64(raw)
			if !t.resolvesType(id) && !t.resolvesEnum(id) && !t.scalarPins[id] {
				fail(RuleUnresolved, "validate: %s: ComponentItems has no declaration for %d", gid, id)
			}
		}
		for _, raw := range row.EnumItems {
			id := dialect.IDFromUint64(raw)
			if !t.resolvesEnum(id) {
				fail(RuleUnresolved, "validate: %s: EnumItems has no declaration for %d", gid, id)
			}
		}
		for _, raw := range row.EventItems {
			id := dialect.IDFromUint64(raw)
			if !t.resolvesEvent(id) {
				fail(RuleUnresolved, "validate: %s: EventItems has no declaration for %d", gid, id)
			}
		}
		allowed := map[dialect.ID]bool{}
		for _, ownerKey := range contract.SortedKeys(row.PartialPropItems) {
			ownerRaw, err := strconv.ParseUint(ownerKey, 10, 64)
			if err != nil || strconv.FormatUint(ownerRaw, 10) != ownerKey {
				fail(RuleOwner, "validate: %s: invalid partial owner %q", gid, ownerKey)
				continue
			}
			owner := dialect.IDFromUint64(ownerRaw)
			for _, raw := range row.PartialPropItems[ownerKey] {
				id := dialect.IDFromUint64(raw)
				if !t.propertyOwnedBy(owner, id) {
					fail(RuleOwner, "validate: %s: PropID %d does not belong to owner %d", gid, id, owner)
				}
				allowed[id] = true
			}
		}
		allowedSlots[i] = allowed
	})
	allowedProps := map[string]map[dialect.ID]bool{}
	for i, gid := range depGids {
		if b := depBags[i]; b != nil {
			for _, d := range b.Items() {
				bag.Add(d)
			}
		}
		if allowedSlots[i] != nil {
			allowedProps[gid] = allowedSlots[i]
		}
	}
	return allowedProps
}

// checkAllGraphs runs the per-graph semantic checks in
// parallel with per-index Bags merged in sorted-gid order
// (diagnostics identical for any worker count).
func (t *symbolTables) checkAllGraphs(graphsByID map[string]*wire.Msg, manifest manifestDoc, allowedProps map[string]map[dialect.ID]bool, opts Options, bag *contract.Bag) {
	// Per-graph semantic checks (signatures, rule events,
	// caller roles, cross-graph links). checkGraph only reads
	// the symbol tables/manifest/members, so graphs check in
	// parallel with per-index Bags merged in sorted-gid order
	// (Phase 9.3): diagnostics identical for any worker count.
	members := graphMembersOf(graphsByID)
	gids := contract.SortedKeys(graphsByID)
	graphBags := make([]*contract.Bag, len(gids))
	parallel.ForContext(context.Background(), parallel.Effective(opts.Workers), len(gids), func(_, i int) {
		b := &contract.Bag{}
		gfail := func(rule contract.RuleID, format string, args ...any) {
			b.Errorf(rule, contract.PhaseValidate, contract.Span{}, format, args...)
		}
		t.checkGraph(gids[i], graphsByID[gids[i]], manifest, members, allowedProps[gids[i]], opts, gfail)
		graphBags[i] = b
	})
	for _, b := range graphBags {
		for _, d := range b.Items() {
			bag.Add(d)
		}
	}
}

// graphMember inventory: functions and fields a graph declares,
// keyed by registration string, for cross-graph link checks.
type graphMembers struct {
	functions map[string]string
	fields    map[string]bool
}

func graphMembersOf(graphsByID map[string]*wire.Msg) map[string]graphMembers {
	members := map[string]graphMembers{}
	for gid, g := range graphsByID {
		m := graphMembers{functions: map[string]string{}, fields: map[string]bool{}}
		for _, f := range g.GetMessages(wire.Graph_Functions) {
			m.functions[f.GetString(wire.FuncCaller_ID)] = f.GetString(wire.FuncCaller_Name)
		}
		for _, v := range g.GetMessages(wire.Graph_Variables) {
			m.fields[v.GetString(wire.VarDef_ID)] = true
		}
		members[gid] = m
	}
	return members
}

// opcodeCode resolves a dialect opcode handle to its pinned
// wire code for role/link tables keyed by code.
func opcodeCode(op dialect.Opcode) uint64 {
	code, _ := op.Code()
	return code
}

var (
	opInvokeGraphFunc = opcodeCode(dialect.OpInvokeGraphFunc)
	opStartGraphFunc  = opcodeCode(dialect.OpStartGraphFunc)
	opSetGraphField   = opcodeCode(dialect.OpSetGraphField)
	opGetGraphField   = opcodeCode(dialect.OpGetGraphField)
	opGlobalEntity    = opcodeCode(dialect.OpGlobalEntity)
)

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func genericDeclarationName(m *wire.Msg) string {
	tag, _ := m.GetVar(wire.UgcType_GenericsID)
	t0, _ := m.GetVar(wire.UgcType_T0ID)
	t1, _ := m.GetVar(wire.UgcType_T1ID)
	switch {
	case tag == 1 && t1 == 0:
		return fmt.Sprintf("struct:List<%d>", t0)
	case tag == 216:
		return fmt.Sprintf("struct:Map<%d,%d>", t0, t1)
	default:
		return fmt.Sprintf("struct:generic:%d<%d,%d>", tag, t0, t1)
	}
}
