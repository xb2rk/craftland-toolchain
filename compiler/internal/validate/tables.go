package validate

import (
	"fmt"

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
