package sema

import (
	"path"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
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

// AttachAllocator retains the compilation allocator so
// emit consumes numeric identity through Registry oracle
// methods (Phase 8R Inc9b) instead of holding the allocator
// itself. Session calls it once after alloc.New, before
// AllocateNamedSymbols. Nil is a no-op.
func (r *Registry) AttachAllocator(al *alloc.Allocator) {
	if al == nil {
		return
	}
	r.alloc = al
}

// HasAllocator reports whether AttachAllocator has run.
func (r *Registry) HasAllocator() bool { return r.alloc != nil }

// IDFor resolves an allocated ID through the attached
// allocator (false when none is attached).
func (r *Registry) IDFor(space alloc.Space, identity string) (dialect.ID, bool) {
	if r.alloc == nil {
		return 0, false
	}
	return r.alloc.IDFor(space, identity)
}

// StableID derives a keyed-hash ID through the attached
// allocator (0 when none is attached).
func (r *Registry) StableID(namespace, key string) dialect.ID {
	if r.alloc == nil {
		return 0
	}
	return r.alloc.StableID(namespace, key)
}

// DerivedByID returns the frozen derived shape for id
// through the attached allocator.
func (r *Registry) DerivedByID(id dialect.ID) (alloc.DerivedType, bool) {
	if r.alloc == nil {
		return alloc.DerivedType{}, false
	}
	return r.alloc.DerivedByID(id)
}

// AliasChildID derives the assembly alias-child ID for one site
// through the attached allocator. The "alias" namespace spelling
// is the one emit has always used for nested alias entries; D3
// moves this minting to a lower stamp, after which this oracle
// method is deleted with the rest of emit's identity lookups.
func (r *Registry) AliasChildID(site string) dialect.ID {
	return r.StableID("alias", site)
}

// APIID resolves a stock API ID by (library, name) through
// the retained mirror: exact module, then basename, then
// the unique-across-files reading. This is the single
// mirror-API lookup owner (moved from emit apiID in Inc9b).
func (r *Registry) APIID(module, name string) (dialect.ID, bool) {
	if r.mirror == nil || name == "" {
		return 0, false
	}
	for _, mod := range []string{module, path.Base(module)} {
		if byFile, ok := r.mirror.APIsByFile[mod]; ok {
			if id, ok2 := byFile[name]; ok2 && id != 0 {
				return id, true
			}
		}
	}
	return r.mirror.UniqueAPI(name)
}

// EventIDByName resolves a stock event ID by bare name
// through the retained mirror (moved from emit eventIDFor
// in Inc9b).
func (r *Registry) EventIDByName(name string) (dialect.ID, bool) {
	if r.mirror == nil || name == "" {
		return 0, false
	}
	for _, file := range contract.SortedKeys(r.mirror.EventsByFile) {
		if id, ok := r.mirror.EventsByFile[file][name]; ok && id != 0 {
			return id, true
		}
	}
	return 0, false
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
				return p.ID, true
			}
		}
		return 0, false
	}
	switch id.Kind {
	case KindType, KindAlias, KindTuple:
		if v, ok := m.TypeID(id.Name); ok && v != 0 {
			return v, true
		}
	case KindEnum:
		if v, ok := m.EnumID(id.Name); ok && v != 0 {
			return v, true
		}
	case KindComponent:
		if comp, ok := m.ComponentsByFile[path.Base(id.Module)][id.Name]; ok && comp.ID != 0 {
			return comp.ID, true
		}
	case KindEvent:
		if v, ok := m.EventsByFile[path.Base(id.Module)][id.Name]; ok && v != 0 {
			return v, true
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
					r.wireIDs[id] = v
				}
			}
			continue
		}
		switch id.Kind {
		case KindComponent:
			if v, ok := ed.ComponentID(id.Name); ok && v != 0 {
				r.wireIDs[id] = v
			}
		case KindEnum:
			if v, ok := ed.EnumID(id.Name); ok && v != 0 {
				r.wireIDs[id] = v
			}
		case KindEvent:
			if v, ok := ed.EventID(id.Name); ok && v != 0 {
				r.wireIDs[id] = v
			}
		}
	}
}
