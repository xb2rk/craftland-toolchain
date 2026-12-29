package sema

import (
	"path"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
)

// Wire-ID join for builtin/editor named parts. Project parts
// get IDs from the allocator (symbol phase); stock parts carry
// IDs owned by the mirror/editor tables, so DerivedTypeID
// resolves them from this precomputed map instead of failing
// closed (lower's type_id_missing flood on real projects).

// AttachMirror joins builtin wire IDs from the stock mirror
// (BuiltinSymbol.json). Session calls it once after Build,
// before allocation/checking. A nil mirror is a no-op:
// builtin parts then stay unresolved, exactly as before.
func (r *Registry) AttachMirror(m *toolchain.Mirror) {
	if m == nil {
		return
	}
	r.mirror = m
	if r.wireIDs == nil {
		r.wireIDs = map[SymbolID]dialect.ID{}
	}
	for i := range r.symbols {
		id := r.symbols[i].ID
		if id.Origin != OriginBuiltin {
			continue
		}
		if _, joined := r.wireIDs[id]; joined {
			continue
		}
		if wid, ok := mirrorWireID(m, id); ok {
			r.wireIDs[id] = wid
		}
	}
}

// WireID returns the joined stock wire ID for a
// builtin/editor named part, when one was joined.
func (r *Registry) WireID(id SymbolID) (dialect.ID, bool) {
	v, ok := r.wireIDs[id]
	return v, ok && v != 0
}

// mirrorWireID resolves one builtin named part through the
// mirror tables by kind: types/aliases/tuples by global type
// name, enums by global enum name (0 = ambiguous sentinel),
// components by declaring library file.
func mirrorWireID(m *toolchain.Mirror, id SymbolID) (dialect.ID, bool) {
	if id.Owner != "" {
		// Component property members join through the owning
		// component's mirror props (same library file).
		if id.Kind != KindField {
			return 0, false
		}
		comp, ok := m.ComponentsByFile[path.Base(id.Module)][id.Owner]
		if !ok {
			return 0, false
		}
		for _, p := range comp.Props {
			if p.Name == id.Name && p.ID != 0 {
				return dialect.ID(p.ID), true
			}
		}
		return 0, false
	}
	switch id.Kind {
	case KindType, KindAlias, KindTuple:
		if v, ok := m.TypeID(id.Name); ok && v != 0 {
			return dialect.ID(v), true
		}
	case KindEnum:
		if v, ok := m.EnumID(id.Name); ok && v != 0 {
			return dialect.ID(v), true
		}
	case KindComponent:
		if comp, ok := m.ComponentsByFile[path.Base(id.Module)][id.Name]; ok && comp.ID != 0 {
			return dialect.ID(comp.ID), true
		}
	case KindEvent:
		if v, ok := m.EventsByFile[path.Base(id.Module)][id.Name]; ok && v != 0 {
			return dialect.ID(v), true
		}
	}
	return 0, false
}

// joinEditorWireIDs records editor-tier wire IDs available at
// Build from the snapshot tables (components/enums). Called
// from joinEditorTables.
func (r *Registry) joinEditorWireIDs(ed *toolchain.EditorSnapshot) {
	if ed == nil {
		return
	}
	if r.wireIDs == nil {
		r.wireIDs = map[SymbolID]dialect.ID{}
	}
	for i := range r.symbols {
		id := r.symbols[i].ID
		if id.Origin != OriginEditor {
			continue
		}
		if id.Owner != "" {
			if id.Kind == KindField {
				if v, ok := ed.PropID(id.Owner, id.Name); ok && v != 0 {
					r.wireIDs[id] = dialect.ID(v)
				}
			}
			continue
		}
		switch id.Kind {
		case KindComponent:
			if v, ok := ed.ComponentID(id.Name); ok && v != 0 {
				r.wireIDs[id] = dialect.ID(v)
			}
		case KindEnum:
			if v, ok := ed.EnumID(id.Name); ok && v != 0 {
				r.wireIDs[id] = dialect.ID(v)
			}
		case KindEvent:
			if v, ok := ed.EventID(id.Name); ok && v != 0 {
				r.wireIDs[id] = dialect.ID(v)
			}
		}
	}
}
