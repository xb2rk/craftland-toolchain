package sema

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// TypeIDSet is the resolved wire identity of one type handle:
// the three projections the later stages consume, each with an
// explicit presence bit (0 is a valid pin — object — so a
// missing ID must never be guessed from the zero value).
//
//   - Storage: the V1 storageTypeIDFor projection used at
//     graph call sites (erased collections, enum element pins).
//   - Declared: the identity lower recorded as SymbolID (the
//     allocated/derived/wire-joined ID of the declaration
//     itself), used by assembly property/manifest typing.
//   - Return: the V1 returnTypeID projection (Property and
//     enum results carry their own IDs, not storage).
type TypeIDSet struct {
	Storage     dialect.ID
	HasStorage  bool
	Declared    dialect.ID
	HasDeclared bool
	Return      dialect.ID
	HasReturn   bool
}

// storageCtx is the per-question input of storage resolution.
type storageCtx struct {
	reg *Registry
	al  *alloc.Allocator
	h   TypeHandle
}

// storageRules is the ordered storage decision list, ported
// from emit's storageTypeIDOK (V1 storageTypeIDFor) onto the
// shared contract runner. Row order is semantics: where
// payloads overlap (enum element pin before the generic named
// fallthrough, funcpoint derived before allocated lookup) the
// earlier row wins. IR TypeAlias roots never reach this table
// (they have no handle); lower stamps them object/0 directly,
// mirroring emit's name-less alias branch.
var storageRules = []contract.Row[storageCtx, dialect.ID]{
	{Rule: contract.Rule{ID: "storage-unknown-sentinel", Why: "invalid handle yields the RetSub sentinel", Source: "V1 storageTypeIDFor unknown branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if !x.h.Valid() {
			return dialect.RetSub, true
		}
		return 0, false
	}},
	{Rule: contract.Rule{ID: "storage-tuple-erased", Why: "tuple storage is the erased List<object> mirror type", Source: "V1 storageTypeIDFor tuple branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindTuple {
			return 0, false
		}
		return x.reg.mirrorTypeID(erasedListTypeName)
	}},
	{Rule: contract.Rule{ID: "storage-func-shape", Why: "inline func storage is the FuncPoint carrier", Source: "V1 storageTypeIDFor func branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*FuncTypePayload); !ok {
			return 0, false
		}
		return x.reg.mirrorTypeID(funcPointTypeName)
	}},
	{Rule: contract.Rule{ID: "storage-property-int64", Why: "Property carrier stores as int64", Source: "V1 storageTypeIDFor property branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*ScalarTypePayload)
		if !ok || p.Carrier != dialect.BuiltinProperty {
			return 0, false
		}
		return pinID(dialect.BuiltinInt64)
	}},
	{Rule: contract.Rule{ID: "storage-enum-element", Why: "enum storage is its element carrier pin", Source: "V1 enumElementTypeID via carrier table"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindEnum {
			return 0, false
		}
		car, ok := x.reg.ScalarCarrier(x.h)
		if !ok {
			return 0, false
		}
		return pinID(car)
	}},
	{Rule: contract.Rule{ID: "storage-entity", Why: "entity<T> storage: bare pin, graph-owner derived ID, else component/declared ID", Source: "V1 typid.go entity storage"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*GenericTypePayload)
		if !ok || p.Family != dialect.FamilyEntity {
			return 0, false
		}
		return x.entityStorageID(p)
	}},
	{Rule: contract.Rule{ID: "storage-list-erased", Why: "List<T> storage is the erased List<object> mirror type", Source: "V1 storageTypeIDFor list branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*ListTypePayload); !ok {
			return 0, false
		}
		return x.reg.mirrorTypeID(erasedListTypeName)
	}},
	{Rule: contract.Rule{ID: "storage-map-erased", Why: "Map<K,V> storage is the erased Map<object, object> mirror type", Source: "V1 storageTypeIDFor map branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*MapTypePayload); !ok {
			return 0, false
		}
		return x.reg.mirrorTypeID(erasedMapTypeName)
	}},
	{Rule: contract.Rule{ID: "storage-funcpoint-derived", Why: "named funcpoint storage is its interned derived ID", Source: "V1 typeIDOfSource funcpoint branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindFuncPoint {
			return 0, false
		}
		return x.reg.DerivedTypeID(x.h, x.al)
	}},
	{Rule: contract.Rule{ID: "storage-scalar-pin", Why: "scalar storage is the carrier pin", Source: "V1 typeIDOfSource scalar branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*ScalarTypePayload)
		if !ok {
			return 0, false
		}
		return pinID(p.Carrier)
	}},
	{Rule: contract.Rule{ID: "storage-named-allocated", Why: "project named types store as their allocated ID", Source: "V1 typeIDOfSource allocated branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*NamedTypePayload); !ok {
			return 0, false
		}
		return declaredOfNamed(x.h, x.al)
	}},
	{Rule: contract.Rule{ID: "storage-named-wire", Why: "builtin/editor named types store as their joined wire ID", Source: "V1 typeIDOfSource mirror/editor branch"}, Try: func(x storageCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok {
			return 0, false
		}
		if id, ok := x.reg.WireID(p.Target); ok {
			return id, true
		}
		return 0, false
	}},
	{Rule: contract.Rule{ID: "storage-named-scalar-pin", Why: "named type over a scalar carrier stores as that carrier pin", Source: "V1 typeIDOfSource carrier fallback"}, Try: func(x storageCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*NamedTypePayload); !ok {
			return 0, false
		}
		car, ok := x.reg.ScalarCarrier(x.h)
		if !ok {
			return 0, false
		}
		return pinID(car)
	}},
}

const (
	erasedListTypeName = "List<object>"
	erasedMapTypeName  = "Map<object, object>"
	funcPointTypeName  = "FuncPoint"
)

// TypeIDs resolves the storage/declared/return wire IDs of one
// checked handle. Emit and assembly consume the stamped set
// from IR; they never re-resolve names or kinds.
func (r *Registry) TypeIDs(h TypeHandle, al *alloc.Allocator) TypeIDSet {
	var out TypeIDSet
	if id, ok := r.declaredID(h, al); ok {
		out.Declared, out.HasDeclared = id, true
	}
	if id, _, ok := contract.RunOrdered(storageCtx{reg: r, al: al, h: h}, storageRules); ok {
		out.Storage, out.HasStorage = id, true
	}
	if id, ok := r.returnID(h, al, out); ok {
		out.Return, out.HasReturn = id, true
	}
	return out
}

// declaredID mirrors the identity lower recorded as SymbolID:
// allocated ID for project named types (never the wire join),
// interned derived ID for structural shapes, carrier pin for
// scalars.
func (r *Registry) declaredID(h TypeHandle, al *alloc.Allocator) (dialect.ID, bool) {
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		return pinID(p.Carrier)
	case *NamedTypePayload:
		if p.Target.Kind == KindFuncPoint {
			return r.DerivedTypeID(h, al)
		}
		return declaredOfNamed(h, al)
	case *ListTypePayload, *MapTypePayload, *FuncTypePayload, *GenericTypePayload:
		return r.DerivedTypeID(h, al)
	}
	return 0, false
}

func declaredOfNamed(h TypeHandle, al *alloc.Allocator) (dialect.ID, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || al == nil {
		return 0, false
	}
	space, hasSpace := SpaceForKind(p.Target.Kind)
	if !hasSpace {
		return 0, false
	}
	id, ok := al.IDFor(space, p.Target.String())
	return id, ok && id != 0
}

// returnID applies the V1 returnTypeID overrides on top of the
// storage projection: Property results carry the Property ID,
// project enum results their declared ID, stock enum results
// their wire ID, inline func results their derived ID.
func (r *Registry) returnID(h TypeHandle, al *alloc.Allocator, set TypeIDSet) (dialect.ID, bool) {
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		if p.Carrier == dialect.BuiltinProperty {
			if id, ok := r.mirrorTypeID(dialect.BuiltinProperty.Name()); ok {
				return id, true
			}
			return pinID(dialect.BuiltinProperty)
		}
	case *NamedTypePayload:
		if p.Target.Kind == KindEnum {
			if p.Target.Origin == OriginProject {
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
			if id, ok := r.entityReturnID(p, al); ok {
				return id, true
			}
		}
	}
	if set.HasStorage {
		return set.Storage, true
	}
	return 0, false
}

func (x storageCtx) entityStorageID(p *GenericTypePayload) (dialect.ID, bool) {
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
		return x.reg.DerivedTypeID(x.h, x.al)
	}
	if id, ok := declaredOfNamed(arg, x.al); ok {
		return id, true
	}
	if id, ok := x.reg.WireID(np.Target); ok {
		return id, true
	}
	return 0, false
}

// entityReturnID resolves the ReturnType projection of an
// entity<T> result (V1 entityReturnBinding + internType in
// returnTypeID, archived bind/entity_return.go): stock
// interns a derived entity ID per component instead of
// reusing the storage projection. Builtin Entity/Global
// reuse the receiver singletons; project components key by
// module#name; other builtin/editor components key by their
// joined wire ID. Bare entity and non-component arguments
// fall through to storage like V1.
func (r *Registry) entityReturnID(p *GenericTypePayload, al *alloc.Allocator) (dialect.ID, bool) {
	if al == nil {
		return 0, false
	}
	key, ok := r.entityReturnKey(p)
	if !ok {
		return 0, false
	}
	id := al.InternType(key, alloc.DerivedEntity, nil)
	return id, id != 0
}

// entityReturnKey is the intern key of an entity<T> return
// projection (see entityReturnID for the rule).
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
		return entityDerivedKey(t.Module, t.Name), true
	}
	if t.Origin == OriginProject {
		return entityDerivedKey(t.Module, t.Name), true
	}
	switch t.Name {
	case "Entity":
		return receiverReturnKey(false), true
	case "Global":
		return receiverReturnKey(true), true
	}
	if wid, ok := r.WireID(t); ok && wid != 0 {
		return entityWireKey(wid), true
	}
	return "", false
}

// ReturnClassKey is the semantic class name of a result type
// for parity witness binding (Phase 8 D2, after V1
// entityReturnClass / FunctionResultClass): derived entity
// and inline-func results key by their intern key; plain
// results have no class. Entity classes are editor-gated,
// matching returnID.
func (r *Registry) ReturnClassKey(h TypeHandle) (string, bool) {
	switch p := h.Payload.(type) {
	case *GenericTypePayload:
		if p.Family == dialect.FamilyEntity && r.hasEditor {
			return r.entityReturnKey(p)
		}
	case *FuncTypePayload:
		return r.FuncClassKey(h)
	}
	return "", false
}

// BuiltinReturnClasses maps builtin callable wire opcodes to
// their return-class keys (parity witness oracle input).
func (r *Registry) BuiltinReturnClasses() map[uint64]string {
	out := map[uint64]string{}
	for _, s := range r.Symbols() {
		if s.ID.Origin != OriginBuiltin || s.ID.Kind != KindFunc {
			continue
		}
		fd, ok := s.Decl.(*ast.FuncDecl)
		if !ok || fd.Sig.Result == nil {
			continue
		}
		h, ok := r.ResolveType(r.SourceModule(s.ID.Module), *fd.Sig.Result)
		if !ok {
			continue
		}
		key, ok := r.ReturnClassKey(h)
		if !ok {
			continue
		}
		if op, ok := r.APIID(string(s.ID.Module), s.ID.Name); ok && op != 0 {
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
		if s.ID.Origin != OriginProject || s.ID.Kind != KindFunc {
			continue
		}
		fd, ok := s.Decl.(*ast.FuncDecl)
		if !ok || fd.Sig.Result == nil {
			continue
		}
		h, ok := r.ResolveType(r.SourceModule(s.ID.Module), *fd.Sig.Result)
		if !ok {
			continue
		}
		key, ok := r.ReturnClassKey(h)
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
		for _, e := range r.ComponentEntries(owner.Name) {
			parts = append(parts, e.ID)
		}
	}
	for _, part := range parts {
		for _, m := range r.MembersOf(part) {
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
			ownerID, ok := r.symbolNumber(part, r.alloc)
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
func (r *Registry) symbolNumber(sym SymbolID, al *alloc.Allocator) (dialect.ID, bool) {
	if al != nil {
		space, hasSpace := SpaceForKind(sym.Kind)
		if !hasSpace && sym.Kind == KindField {
			space, hasSpace = alloc.SpaceProp, true
		}
		if hasSpace {
			if id, ok := al.IDFor(space, sym.String()); ok {
				return id, true
			}
		}
	}
	if id, ok := r.WireID(sym); ok {
		return id, true
	}
	return 0, false
}
