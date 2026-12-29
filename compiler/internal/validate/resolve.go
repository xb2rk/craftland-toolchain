package validate

// Symbol tables re-derived from bundle assemblies plus the
// editor snapshot, and the resolution predicates the checks
// in validate.go/graph.go share (V1 internal/validate
// resolve.go, adapted: no generation.Context — dialect pins
// and the in-memory editor snapshot take its place).

import (
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

type failFunc func(contract.RuleID, string, ...any)

type symbolTables struct {
	types      map[dialect.ID]string
	enums      map[dialect.ID]string
	events     map[dialect.ID]string
	apis       map[dialect.ID]string
	components map[dialect.ID]string
	propNames  map[dialect.ID]string
	propOwners map[dialect.ID]dialect.ID
	aliases    map[dialect.ID]*wire.Msg
	scalarPins map[dialect.ID]bool
	// derived: allocator-interned derived type IDs injected
	// via Options.DerivedIDs (func-class shapes stock never
	// declares in assemblies). Kept out of the declare tables
	// so a derived ID an assembly also declares generically
	// cannot conflict by name.
	derived     map[dialect.ID]bool
	editorProps map[dialect.ID]toolchain.EditorProperty
	// editorEvents: IDs declared by the editor snapshot.
	editorEvents map[dialect.ID]bool
	editorEnums  map[dialect.ID]bool
	// editorGraphs keyed by registration ID.
	editorGraphs map[string]toolchain.EditorGraph
}

func newSymbolTables(ed *toolchain.EditorSnapshot) *symbolTables {
	t := &symbolTables{
		types:        map[dialect.ID]string{},
		enums:        map[dialect.ID]string{},
		events:       map[dialect.ID]string{},
		apis:         map[dialect.ID]string{},
		components:   map[dialect.ID]string{},
		propNames:    map[dialect.ID]string{},
		propOwners:   map[dialect.ID]dialect.ID{},
		aliases:      map[dialect.ID]*wire.Msg{},
		scalarPins:   map[dialect.ID]bool{},
		derived:      map[dialect.ID]bool{},
		editorEvents: map[dialect.ID]bool{},
		editorEnums:  map[dialect.ID]bool{},
		editorGraphs: map[string]toolchain.EditorGraph{},
	}
	for _, pin := range dialect.Pins() {
		t.scalarPins[dialect.IDFromUint64(pin.ID)] = true
	}
	if ed != nil {
		for _, ev := range ed.Events {
			if ev.ID != 0 {
				t.editorEvents[ev.ID] = true
			}
		}
		for id := range ed.EnumIDs {
			_ = id
		}
		for id := range ed.EnumTypes {
			t.editorEnums[id] = true
		}
		for _, name := range contract.SortedKeys(ed.EnumIDs) {
			t.editorEnums[ed.EnumIDs[name]] = true
		}
		for _, g := range ed.Graphs {
			if g.ID != "" {
				t.editorGraphs[g.ID] = g
			}
		}
	}
	return t
}

// spaceHandler is one validate registration row (Phase 8R
// Inc7): declarations register by the wire field that carries
// them, and the row asserts wire.IDSpaceOf(field) == space at
// init, so a schema reclassification fails loudly instead of
// silently landing declarations in the wrong table. The label
// preserves the historical diagnostic wording only.
type spaceHandler struct {
	field wire.Field
	space wire.IDSpace
	label string
	table func(*symbolTables) map[dialect.ID]string
}

var spaceHandlers = []spaceHandler{
	{wire.UgcType_ID, wire.IDSpaceType, "type", func(t *symbolTables) map[dialect.ID]string { return t.types }},
	{wire.EnumType_TypeID, wire.IDSpaceType, "enum", func(t *symbolTables) map[dialect.ID]string { return t.enums }},
	{wire.CustomEvent_ID, wire.IDSpaceEvent, "event", func(t *symbolTables) map[dialect.ID]string { return t.events }},
	{wire.CustomAPI_ID, wire.IDSpaceAPI, "api", func(t *symbolTables) map[dialect.ID]string { return t.apis }},
}

var spaceHandlerByField = func() map[wire.Field]spaceHandler {
	byField := make(map[wire.Field]spaceHandler, len(spaceHandlers))
	for _, h := range spaceHandlers {
		space, ok := wire.IDSpaceOf(h.field)
		if !ok || space != h.space {
			panic(fmt.Sprintf("validate: space handler for field %v claims space %q, wire says %q (ok=%v)", h.field, h.space, space, ok))
		}
		if _, dup := byField[h.field]; dup {
			panic(fmt.Sprintf("validate: duplicate space handler for field %v", h.field))
		}
		byField[h.field] = h
	}
	return byField
}()

// declare registers one declaration in the space handler row
// registered for field; ids arrive already typed at the wire
// edge (IDFromUint64), the table never sees raw varints.
func (t *symbolTables) declare(field wire.Field, id dialect.ID, name string, fail failFunc) {
	h, ok := spaceHandlerByField[field]
	if !ok {
		fail(RuleInvalid, "validate: unregistered declaration field %v", field)
		return
	}
	if id == 0 || name == "" {
		fail(RuleInvalid, "validate: invalid %s declaration %d=%q", h.label, id, name)
		return
	}
	table := h.table(t)
	if old, exists := table[id]; exists && old != name {
		fail(RuleInvalid, "validate: %s %d conflicts: %q vs %q", h.label, id, old, name)
		return
	}
	table[id] = name
}

// loadAssemblies decodes every .fccb in the bundle and builds
// the declared symbol tables, rejecting unknown wire fields,
// duplicate/zero aliases, conflicting declarations, and
// properties with no (or two) owners.
func (t *symbolTables) loadAssemblies(files map[string][]byte, fail failFunc) {
	names := []string{}
	for name := range files {
		if strings.HasSuffix(name, ".fccb") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		m := decodeBlob(files[name], wire.MsgAssembly)
		if m == nil {
			fail(RuleInvalid, "validate: assembly %s: missing UGC blob envelope or empty payload", name)
			continue
		}
		if err := checkUnknown(m); err != nil {
			fail(RuleUnknownField, "validate: assembly %s: %v", name, err)
		}
		tree := m.GetMessage(wire.Assembly_CustomTypeMap)
		for _, ty := range tree.GetMessages(wire.TypeTree_TypeMap) {
			rawID, _ := ty.GetVar(wire.UgcType_ID)
			id := dialect.IDFromUint64(rawID)
			tname := ty.GetString(wire.UgcType_Name)
			declareKind, _ := ty.GetVar(wire.UgcType_Declare)
			if declareKind == 4 {
				if id == 0 || t.aliases[id] != nil {
					fail(RuleInvalid, "validate: duplicate or zero alias ID %d", id)
				} else {
					t.aliases[id] = ty
				}
				if tname == "" {
					tname = fmt.Sprintf("anonymous alias %d", id)
				}
			}
			if tname == "" && declareKind == 16 {
				// Structural generic declarations carry no
				// display name (List/Map instantiations).
				tname = genericDeclarationName(ty)
			}
			t.declare(wire.UgcType_ID, id, tname, fail)
		}
		for _, en := range m.GetMessages(wire.Assembly_CustomEnumData) {
			rawID, _ := en.GetVar(wire.EnumType_TypeID)
			if ename := en.GetString(wire.EnumType_Name); ename != "" {
				t.declare(wire.EnumType_TypeID, dialect.IDFromUint64(rawID), ename, fail)
			}
		}
		for _, ev := range m.GetMessages(wire.Assembly_CustomEventData) {
			rawID, _ := ev.GetVar(wire.CustomEvent_ID)
			t.declare(wire.CustomEvent_ID, dialect.IDFromUint64(rawID), ev.GetString(wire.CustomEvent_Name), fail)
		}
		for _, api := range m.GetMessages(wire.Assembly_CustomAPIData) {
			rawID, _ := api.GetVar(wire.CustomAPI_ID)
			t.declare(wire.CustomAPI_ID, dialect.IDFromUint64(rawID), api.GetString(wire.CustomAPI_Name), fail)
		}
		for _, prop := range tree.GetMessages(wire.TypeTree_CmpProps) {
			rawID, _ := prop.GetVar(wire.TypeProp_ID)
			id := dialect.IDFromUint64(rawID)
			pname := prop.GetString(wire.TypeProp_Name)
			if id == 0 || pname == "" {
				fail(RuleInvalid, "validate: assembly %s has invalid property %d=%q", name, id, pname)
				continue
			}
			if old := t.propNames[id]; old != "" && old != pname {
				fail(RuleInvalid, "validate: property %d conflicts: %q vs %q", id, old, pname)
				continue
			}
			t.propNames[id] = pname
		}
		for _, comp := range tree.GetMessages(wire.TypeTree_Components) {
			rawOwner, _ := comp.GetVar(wire.TypeComp_ID)
			owner := dialect.IDFromUint64(rawOwner)
			ownerName := t.types[owner]
			if ownerName == "" {
				fail(RuleInvalid, "validate: assembly %s component %d has no type declaration", name, owner)
				continue
			}
			t.components[owner] = ownerName
			for _, rawPID := range comp.GetPacked(wire.TypeComp_Props) {
				pid := dialect.IDFromUint64(rawPID)
				if t.propNames[pid] == "" {
					fail(RuleUnresolved, "validate: assembly %s component %s references undefined property %d", name, ownerName, pid)
					continue
				}
				if old, exists := t.propOwners[pid]; exists && old != owner {
					fail(RuleOwner, "validate: property %d has multiple owners %d and %d", pid, old, owner)
					continue
				}
				t.propOwners[pid] = owner
			}
		}
	}
	for pid := range t.propNames {
		if _, owned := t.propOwners[pid]; !owned {
			if _, ok := t.editorProps[pid]; ok {
				continue
			}
			fail(RuleOwner, "validate: property %d (%s) has no owner", pid, t.propNames[pid])
		}
	}
}

// mergeEditor declares editor component/enum/event types into
// the tables (V1 editor merge; positive IDs only, conflicts
// are errors). Runs after assembly load so assembly-vs-editor
// conflicts surface.
func (t *symbolTables) mergeEditor(ed *toolchain.EditorSnapshot, fail failFunc) {
	if ed == nil {
		return
	}
	for _, name := range contract.SortedKeys(ed.Components) {
		id := ed.Components[name]
		t.declare(wire.UgcType_ID, id, name, fail)
		t.components[id] = name
	}
	for _, name := range contract.SortedKeys(ed.Types) {
		t.declare(wire.UgcType_ID, ed.Types[name], name, fail)
	}
	for _, name := range contract.SortedKeys(ed.EnumIDs) {
		t.declare(wire.EnumType_TypeID, ed.EnumIDs[name], name, fail)
	}
	for id, name := range ed.EnumTypes {
		t.declare(wire.EnumType_TypeID, id, name, fail)
	}
	for site, ev := range ed.Events {
		_, name, _ := strings.Cut(site, "\x00")
		if ev.ID != 0 && name != "" {
			t.declare(wire.CustomEvent_ID, ev.ID, name, fail)
		}
	}
}

// mergeMirror declares builtin stock symbols from the mirror
// tables (V1 generation.Context): types, enums, components
// with their (signed native) properties, and events. The
// mirror is trusted stock data: alias names sharing an ID
// within it (and bundle declarations loaded first) win
// silently — set-if-absent, never a conflict diagnostic.
func (t *symbolTables) mergeMirror(m *toolchain.Mirror, fail failFunc) {
	if m == nil {
		return
	}
	declareQuiet := func(field wire.Field, id dialect.ID, name string) {
		if id == 0 || name == "" {
			return
		}
		h, ok := spaceHandlerByField[field]
		if !ok {
			return
		}
		table := h.table(t)
		if _, exists := table[id]; !exists {
			table[id] = name
		}
	}
	for _, name := range contract.SortedKeys(m.TypesByName) {
		declareQuiet(wire.UgcType_ID, m.TypesByName[name], name)
	}
	for _, name := range contract.SortedKeys(m.EnumsByName) {
		declareQuiet(wire.EnumType_TypeID, m.EnumsByName[name], name)
	}
	for _, file := range contract.SortedKeys(m.ComponentsByFile) {
		for _, name := range contract.SortedKeys(m.ComponentsByFile[file]) {
			comp := m.ComponentsByFile[file][name]
			if comp.ID == 0 {
				continue
			}
			declareQuiet(wire.UgcType_ID, comp.ID, name)
			if _, exists := t.components[comp.ID]; !exists {
				t.components[comp.ID] = name
			}
			for _, pr := range comp.Props {
				if pr.ID == 0 {
					continue
				}
				if old, exists := t.propOwners[pr.ID]; exists && old != comp.ID {
					continue // first file wins; mirror IDs are global
				}
				t.propOwners[pr.ID] = comp.ID
				t.propNames[pr.ID] = name + "." + pr.Name
			}
		}
	}
	for _, file := range contract.SortedKeys(m.EventsByFile) {
		for _, name := range contract.SortedKeys(m.EventsByFile[file]) {
			declareQuiet(wire.CustomEvent_ID, m.EventsByFile[file][name], name)
		}
	}
}

func (t *symbolTables) mergeEditorProps(ed *toolchain.EditorSnapshot) {
	t.editorProps = map[dialect.ID]toolchain.EditorProperty{}
	if ed == nil {
		return
	}
	for id, p := range ed.Props {
		t.editorProps[id] = p
	}
}

// validateAliases checks alias relation shape, reference
// resolution, cycles, and that every anonymous alias is
// reached from a named one (V1 validateAliases).
func (t *symbolTables) validateAliases(fail failFunc) {
	visited, active := map[dialect.ID]bool{}, map[dialect.ID]bool{}
	var visit func(dialect.ID)
	visit = func(id dialect.ID) {
		if active[id] {
			fail(RuleInvalid, "validate: cyclic alias %d", id)
			return
		}
		if visited[id] {
			return
		}
		active[id] = true
		alias := t.aliases[id]
		base := packedIDs(alias.GetPacked(wire.UgcType_BaseTypeIDs))
		accept := packedIDs(alias.GetPacked(wire.UgcType_AcceptTypeIDs))
		if (len(base) == 0) == (len(accept) == 0) {
			fail(RuleInvalid, "validate: invalid alias relation %d", id)
			delete(active, id)
			visited[id] = true
			return
		}
		refs := base
		if len(refs) == 0 {
			refs = accept
		}
		for _, ref := range refs {
			if t.aliases[ref] != nil {
				visit(ref)
			} else if ref != 0 && !t.resolvesType(ref) && !t.scalarPins[ref] && !t.resolvesEnum(ref) {
				fail(RuleUnresolved, "validate: alias %d references unknown type %d", id, ref)
			}
		}
		delete(active, id)
		visited[id] = true
	}
	for id, alias := range t.aliases {
		if alias.GetString(wire.UgcType_Name) != "" {
			visit(id)
		}
	}
	if len(visited) != len(t.aliases) {
		fail(RuleInvalid, "validate: unreferenced anonymous alias")
	}
}

// packedIDs converts wire varints to typed IDs at the decode
// edge (the one conversion validate performs on wire values).
func packedIDs(raw []uint64) []dialect.ID {
	out := make([]dialect.ID, len(raw))
	for i, v := range raw {
		out[i] = dialect.IDFromUint64(v)
	}
	return out
}

func (t *symbolTables) resolvesType(id dialect.ID) bool {
	return t.types[id] != "" || t.components[id] != ""
}

func (t *symbolTables) resolvesEnum(id dialect.ID) bool {
	return t.enums[id] != "" || t.editorEnums[id]
}

// resolvesEvent: sentinels (unset 0, return sentinels via the
// named predicate, negative stock IDs) always resolve; otherwise
// the event must be declared in an assembly or by the editor
// snapshot (V1 StableOperand).
func (t *symbolTables) resolvesEvent(id dialect.ID) bool {
	if id == 0 || id.IsReturnSentinel() || id < 0 {
		return true
	}
	return t.events[id] != "" || t.editorEvents[id]
}

// resolvesTypeLike admits type, enum, alias (already in types)
// and scalar pin IDs — signature positions (V1 gm maps).
func (t *symbolTables) resolvesTypeLike(id dialect.ID) bool {
	return t.resolvesType(id) || t.resolvesEnum(id) || t.scalarPins[id] || t.derived[id]
}

func (t *symbolTables) componentName(id dialect.ID) string {
	if name := t.components[id]; name != "" {
		return name
	}
	return t.types[id]
}

// propertyOwnedBy: direct assembly ownership, editor partial
// ownership (by owner ID or component name), or the dotted
// "Component.member" prop-name convention.
func (t *symbolTables) propertyOwnedBy(owner, id dialect.ID) bool {
	if pidOwner, ok := t.propOwners[id]; ok && pidOwner == owner {
		return true
	}
	if p, ok := t.editorProps[id]; ok {
		if p.OwnerID == owner {
			return true
		}
		if p.Component != "" && t.componentName(owner) == p.Component {
			return true
		}
		return false
	}
	if pname := t.propNames[id]; pname != "" {
		if dot := strings.IndexByte(pname, '.'); dot > 0 && t.componentName(owner) == pname[:dot] {
			return true
		}
	}
	return false
}

// decodeBlob requires the UGC envelope (field 2) and a
// non-empty payload, then schema-decodes.
func decodeBlob(data []byte, kind wire.MessageKind) *wire.Msg {
	var wrapped bool
	for _, f := range wire.ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		return nil
	}
	inner := wire.UnwrapBlob(data)
	if len(inner) == 0 {
		return nil
	}
	return wire.DecodeMsg(inner, kind)
}

// checkUnknown rejects any message carrying fields the schema
// did not claim (unknown numbers or wire mismatches land in U).
func checkUnknown(m *wire.Msg) error {
	if m == nil {
		return nil
	}
	if len(m.U) != 0 {
		return fmt.Errorf("unknown %s field(s)", m.Kind)
	}
	for _, spec := range wire.Schemas[m.Kind] {
		if spec.Kind != wire.KindMessage {
			continue
		}
		for _, sub := range m.GetMessages(spec.Field) {
			if err := checkUnknown(sub); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkCallers visits every FuncCaller in the tree rooted at m.
func walkCallers(m *wire.Msg, visit func(*wire.Msg) error) error {
	if m == nil {
		return nil
	}
	if m.Kind == wire.MsgFuncCaller {
		if err := visit(m); err != nil {
			return err
		}
	}
	for _, spec := range wire.Schemas[m.Kind] {
		if spec.Kind != wire.KindMessage {
			continue
		}
		for _, sub := range m.GetMessages(spec.Field) {
			if err := walkCallers(sub, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
