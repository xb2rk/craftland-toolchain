package sema

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// TypeIDs resolves one handle to dialect.TypeIDs: Storage
// (storageTypeIDFor projection), Declared (allocated/derived/
// wire-joined identity), and Return (Property/enum results
// carry their own IDs, not storage).

// storageID resolves the storage projection directly by
// payload shape. Order mirrors the former storageRules
// table: tuple/funcpoint/enum special cases first, then the
// generic named fallthrough (allocated, wire, scalar pin).
// IR TypeAlias roots never reach here (they have no handle);
// lower stamps them object/0 directly.
func (r *Registry) storageID(h TypeHandle) (dialect.ID, bool) {
	if !h.Valid() {
		return dialect.RetSub, true
	}
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		if p.Carrier == dialect.BuiltinProperty {
			if id, ok := pinID(dialect.BuiltinInt64); ok {
				return id, true
			}
		}
		return pinID(p.Carrier)
	case *NamedTypePayload:
		switch p.Target.Kind {
		case KindTuple:
			if id, ok := r.mirrorTypeID(erasedListTypeName); ok {
				return id, true
			}
		case KindEnum:
			if car, ok := r.ScalarCarrier(h); ok {
				if id, ok := pinID(car); ok {
					return id, true
				}
			}
		case KindFuncPoint:
			if id, ok := r.DerivedTypeID(h); ok {
				return id, true
			}
		}
		return r.namedStorageID(h, p.Target)
	case *FuncTypePayload:
		return r.mirrorTypeID(funcPointTypeName)
	case *ListTypePayload:
		return r.mirrorTypeID(erasedListTypeName)
	case *MapTypePayload:
		return r.mirrorTypeID(erasedMapTypeName)
	case *GenericTypePayload:
		if p.Family == dialect.FamilyEntity {
			return r.entityStorageID(h, p)
		}
	}
	return 0, false
}

// namedStorageID is the generic named-type fallthrough:
// allocated ID, then joined wire ID, then scalar pin.
func (r *Registry) namedStorageID(h TypeHandle, target SymbolID) (dialect.ID, bool) {
	if id, ok := r.declaredOfNamed(h); ok {
		return id, true
	}
	if id, ok := r.WireID(target); ok {
		return id, true
	}
	if car, ok := r.ScalarCarrier(h); ok {
		return pinID(car)
	}
	return 0, false
}

const (
	erasedListTypeName = "List<object>"
	erasedMapTypeName  = "Map<object, object>"
	funcPointTypeName  = "FuncPoint"
)

// TypeIDs resolves the storage/declared/return wire IDs of one
// checked handle. Emit and assembly consume the stamped set
// from IR; they never re-resolve names or kinds.
func (r *Registry) TypeIDs(h TypeHandle) dialect.TypeIDs {
	var out dialect.TypeIDs
	if id, ok := r.declaredID(h); ok {
		out.Declared, out.HasDeclared = id, true
	}
	if id, ok := r.storageID(h); ok {
		out.Storage, out.HasStorage = id, true
	}
	if id, ok := r.returnID(h, out); ok {
		out.Return, out.HasReturn = id, true
	}
	return out
}

// declaredID mirrors the identity lower records as
// SymbolID: carrier pin for scalars, interned derived ID for
// structural shapes and named funcpoints, allocated ID for
// project named types (never the wire join), then the joined
// wire ID for stock named types.
func (r *Registry) declaredID(h TypeHandle) (dialect.ID, bool) {
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		return pinID(p.Carrier)
	case *NamedTypePayload:
		if p.Target.Kind == KindFuncPoint {
			if id, ok := r.DerivedTypeID(h); ok {
				return id, true
			}
		}
		if id, ok := r.declaredOfNamed(h); ok {
			return id, true
		}
		return r.WireID(p.Target)
	case *ListTypePayload, *MapTypePayload, *FuncTypePayload, *GenericTypePayload:
		return r.DerivedTypeID(h)
	}
	return 0, false
}

func (r *Registry) declaredOfNamed(h TypeHandle) (dialect.ID, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || r.alloc == nil {
		return 0, false
	}
	space, hasSpace := SpaceForKind(p.Target.Kind)
	if !hasSpace {
		return 0, false
	}
	id, ok := r.alloc.IDFor(space, p.Target.String())
	return id, ok && id != 0
}

// returnID applies the returnTypeID overrides on top of the
// storage projection, in the former table order: Property
// results carry the Property ID, project enum results their
// declared ID, stock enum results their wire ID, inline func
// results their derived ID, entity results their derived
// entity ID; everything else follows storage.
func (r *Registry) returnID(h TypeHandle, set dialect.TypeIDs) (dialect.ID, bool) {
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		if p.Carrier == dialect.BuiltinProperty {
			if id, ok := r.mirrorTypeID(dialect.BuiltinProperty.Name()); ok {
				return id, true
			}
			// The carrier pin is validated fail-closed at
			// dialect load; if it ever misses, storage
			// below applies.
			if id, ok := pinID(dialect.BuiltinProperty); ok {
				return id, true
			}
		}
	case *NamedTypePayload:
		if p.Target.Kind == KindEnum {
			if p.Target.Module.Origin == OriginProject {
				if set.HasDeclared {
					return set.Declared, true
				}
			} else if id, ok := r.WireID(p.Target); ok {
				return id, true
			}
		}
	case *FuncTypePayload:
		if set.HasDeclared {
			return set.Declared, true
		}
	case *GenericTypePayload:
		if p.Family == dialect.FamilyEntity && r.hasEditor {
			if id, ok := r.entityReturnID(p); ok {
				return id, true
			}
		}
	}
	if !set.HasStorage {
		return 0, false
	}
	return set.Storage, true
}

func (r *Registry) entityStorageID(h TypeHandle, p *GenericTypePayload) (dialect.ID, bool) {
	if len(p.Args) == 0 {
		return pinID(dialect.BuiltinEntity)
	}
	if len(p.Args) != 1 {
		return 0, false
	}
	arg := p.Args[0]
	np, ok := arg.Payload.(*NamedTypePayload)
	if !ok {
		return 0, false
	}
	if np.Target.Kind == KindGraph {
		return r.DerivedTypeID(h)
	}
	if id, ok := r.declaredOfNamed(arg); ok {
		return id, true
	}
	if id, ok := r.WireID(np.Target); ok {
		return id, true
	}
	return 0, false
}

// entityReturnID resolves the ReturnType projection of an
// entity<T> result (entityReturnBinding + internType in
// returnTypeID, archived bind/entity_return.go): stock
// interns a derived entity ID per component instead of
// reusing the storage projection. Builtin Entity/Global
// reuse the receiver singletons; project components key by
// module#name; other builtin/editor components key by their
// joined wire ID. Bare entity and non-component arguments
// fall through to storage like.
func (r *Registry) entityReturnID(p *GenericTypePayload) (dialect.ID, bool) {
	if r.alloc == nil {
		return 0, false
	}
	key, ok := r.entityReturnKey(p)
	if !ok {
		return 0, false
	}
	id := r.alloc.InternType(key, alloc.DerivedEntity, nil)
	return id, id != 0
}

// entityReturnKey is the intern key of an entity<T> return
// projection (see entityReturnID for the rule). The two
// receiver singletons are recognized by joined wire identity —
// the mirror IDs of the canonical Entity/Global components —
// not by name spelling (D2: the post-join name switch replaced
// with identity comparison; a join miss now fails closed like
// the id==0 branch instead of keying by name alone).
func (r *Registry) entityReturnKey(p *GenericTypePayload) (string, bool) {
	if len(p.Args) != 1 {
		return "", false
	}
	np, ok := p.Args[0].Payload.(*NamedTypePayload)
	if !ok || (np.Target.Kind != KindComponent && np.Target.Kind != KindGraph) {
		return "", false
	}
	t := np.Target
	if t.Kind == KindGraph {
		return entityDerivedKey(t.Module.Path, t.Name), true
	}
	if t.Module.Origin == OriginProject {
		return entityDerivedKey(t.Module.Path, t.Name), true
	}
	wid, ok := r.WireID(t)
	if !ok || wid == 0 {
		return "", false
	}
	if eid, eok := r.mirrorTypeID("Entity"); eok && wid == eid {
		return receiverReturnKey(false), true
	}
	if gid, gok := r.mirrorTypeID("Global"); gok && wid == gid {
		return receiverReturnKey(true), true
	}
	return entityWireKey(wid), true
}

// returnClassKey is the semantic class name of a result type
// for parity witness binding (D2, after
// entityReturnClass / FunctionResultClass): derived entity
// and inline-func results key by their intern key; plain
// results have no class. Entity classes are editor-gated,
// matching returnID.
func (r *Registry) returnClassKey(h TypeHandle) (string, bool) {
	switch p := h.Payload.(type) {
	case *GenericTypePayload:
		if p.Family == dialect.FamilyEntity && r.hasEditor {
			return r.entityReturnKey(p)
		}
	case *FuncTypePayload:
		return r.funcClassKey(h)
	}
	return "", false
}

// ReturnClassOracle answers the semantic return-class key of
// a caller for parity witness binding (D7 interface home: sema
// owns the class keys and tables; parity and session only
// consume answers): builtin callables by wire opcode, declared
// funcs by (display file key, func name). The same oracle
// serves both comparison sides; class keys are generation
// semantics (ReturnClassKey), never bundle-derived.
type ReturnClassOracle interface {
	BuiltinReturnClass(opcode uint64) (string, bool)
	DeclaredReturnClass(fileKey, name string) (string, bool)
}

// BuiltinReturnClasses maps builtin callable wire opcodes to
// their return-class keys (parity witness oracle input).
func (r *Registry) BuiltinReturnClasses() map[uint64]string {
	out := map[uint64]string{}
	for _, s := range r.Symbols() {
		if s.ID.Module.Origin != OriginBuiltin || s.ID.Kind != KindFunc {
			continue
		}
		fd, ok := s.Decl.(*ast.FuncDecl)
		if !ok || fd.Sig.Result == nil {
			continue
		}
		h, ok := r.resolveType(r.SourceModule(s.ID.Module.Path), *fd.Sig.Result)
		if !ok {
			continue
		}
		key, ok := r.returnClassKey(h)
		if !ok {
			continue
		}
		if op, ok := r.APIID(s.ID.Module.Path, s.ID.Name); ok && op != 0 {
			out[op.Uint64()] = key
		}
	}
	return out
}

// DeclaredReturnClasses maps project func declarations to
// their return-class keys, keyed by decl file path and func
// name (path + "\x00" + name). Session converts paths to
// display form for the parity oracle.
func (r *Registry) DeclaredReturnClasses() map[string]string {
	out := map[string]string{}
	for _, s := range r.Symbols() {
		if s.ID.Module.Origin != OriginProject || s.ID.Kind != KindFunc {
			continue
		}
		fd, ok := s.Decl.(*ast.FuncDecl)
		if !ok || fd.Sig.Result == nil {
			continue
		}
		h, ok := r.resolveType(r.SourceModule(s.ID.Module.Path), *fd.Sig.Result)
		if !ok {
			continue
		}
		key, ok := r.returnClassKey(h)
		if !ok {
			continue
		}
		out[fd.Span().Path+"\x00"+s.ID.Name] = key
	}
	return out
}

func pinID(c dialect.BuiltinType) (dialect.ID, bool) {
	row, ok := dialect.CarrierOf(c)
	if !ok || !row.HasPin {
		return 0, false
	}
	return dialect.ID(row.Pin), true
}

// mirrorTypeID resolves an erased/carrier type spelling
// through the retained stock mirror (no registry symbol to
// join for these synthetic names).
func (r *Registry) mirrorTypeID(name string) (dialect.ID, bool) {
	if r.mirror == nil {
		return 0, false
	}
	v, ok := r.mirror.TypeID(name)
	if !ok || v == 0 {
		return 0, false
	}
	return dialect.ID(v), true
}

// PropBinding resolves (owner, member) to its property ID and
// declaring-owner ID — the single member-lookup owner for
// emit and assembly/facts. Component identity is by name
// across tiers (Pattern A): the declaring part may live in
// another origin's split part, so every part is searched and
// the declaring part is reported as binding owner.
func (r *Registry) PropBinding(owner SymbolID, member string) (dialect.ID, dialect.ID, bool) {
	parts := []SymbolID{owner}
	if owner.Kind == KindComponent {
		parts = parts[:0]
		for _, e := range r.componentEntries(owner.Name) {
			parts = append(parts, e.ID)
		}
	}
	for _, part := range parts {
		for _, m := range r.membersOf(part) {
			if m.ID.Kind != KindField || m.ID.Name != member {
				continue
			}
			var id dialect.ID
			var ok bool
			if r.alloc != nil {
				id, ok = r.alloc.IDFor(alloc.SpaceProp, m.ID.String())
			}
			if !ok {
				id, ok = r.WireID(m.ID)
			}
			if !ok {
				continue
			}
			ownerID, ok := r.symbolNumber(part)
			if !ok {
				continue
			}
			return id, ownerID, true
		}
	}
	return 0, 0, false
}

// symbolNumber resolves one symbol to its numeric ID:
// allocated space first, joined wire ID for stock parts.
func (r *Registry) symbolNumber(sym SymbolID) (dialect.ID, bool) {
	if r.alloc != nil {
		space, hasSpace := SpaceForKind(sym.Kind)
		if !hasSpace && sym.Kind == KindField {
			space, hasSpace = alloc.SpaceProp, true
		}
		if hasSpace {
			if id, ok := r.alloc.IDFor(space, sym.String()); ok {
				return id, true
			}
		}
	}
	if id, ok := r.WireID(sym); ok {
		return id, true
	}
	return 0, false
}
