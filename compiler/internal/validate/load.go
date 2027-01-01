package validate

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// loadAssemblies decodes every .fccb in the bundle and builds
// the declared symbol tables, rejecting unknown wire fields,
// duplicate/zero aliases, conflicting declarations, and
// properties with no (or two) owners.
func (t *symbolTables) loadAssemblies(files map[string][]byte, msgs map[string]*wire.Msg, workers int, bag *contract.Bag, fail failFunc) {
	names := []string{}
	for name := range files {
		if strings.HasSuffix(name, ".fccb") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	// Decode phase (parallel): blob decode and the unknown-field
	// scan are per-file independent. Table building below stays
	// sequential in sorted-name order because declare/owner
	// conflicts are first-wins, so tables and diagnostics are
	// identical to the fully sequential load.
	type decoded struct {
		msg *wire.Msg
		bag *contract.Bag
	}
	results := parallel.Map(context.Background(), parallel.Effective(workers), len(names), func(i int) decoded {
		name := names[i]
		b := &contract.Bag{}
		m := msgs[name]
		if m == nil {
			m = wire.DecodeBlob(files[name], wire.MsgAssembly)
		}
		if m == nil {
			b.Errorf(RuleInvalid, contract.PhaseValidate, contract.Span{}, "validate: assembly %s: missing UGC blob envelope or empty payload", name)
		} else if err := checkUnknown(m); err != nil {
			b.Errorf(RuleUnknownField, contract.PhaseValidate, contract.Span{}, "validate: assembly %s: %v", name, err)
		}
		return decoded{msg: m, bag: b}
	})
	for i, name := range names {
		bag.Merge(results[i].bag)
		m := results[i].msg
		if m == nil {
			continue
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
				tname = wire.GenericDeclarationName(ty)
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
// the tables (positive IDs only, conflicts are errors). Runs
// after assembly load so assembly-vs-editor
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
// tables: types, enums, components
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
	for _, file := range contract.SortedKeys(m.APIsByFile) {
		for _, name := range contract.SortedKeys(m.APIsByFile[file]) {
			declareQuiet(wire.CustomAPI_ID, m.APIsByFile[file][name], name)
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
// resolution, and that every anonymous alias is reached
// from a named one. Cycles are tolerated: stock accepts
// cyclic alias declarations (unused or used as types), so
// a revisit on the active path simply stops descending.
func (t *symbolTables) validateAliases(fail failFunc) {
	visited, active := map[dialect.ID]bool{}, map[dialect.ID]bool{}
	var visit func(dialect.ID)
	visit = func(id dialect.ID) {
		if active[id] {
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
