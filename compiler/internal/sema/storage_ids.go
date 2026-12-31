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
		return x.reg.DerivedTypeID(x.h)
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
		return x.reg.declaredOfNamed(x.h)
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
func (r *Registry) TypeIDs(h TypeHandle) TypeIDSet {
	var out TypeIDSet
	if id, ok := r.declaredID(h); ok {
		out.Declared, out.HasDeclared = id, true
	}
	if id, _, ok := contract.RunOrdered(storageCtx{reg: r, h: h}, storageRules); ok {
		out.Storage, out.HasStorage = id, true
	}
	if id, ok := r.returnID(h, out); ok {
		out.Return, out.HasReturn = id, true
	}
	return out
}

// declaredCtx is the per-question input of declared-ID
// resolution (the identity lower records as SymbolID).
type declaredCtx struct {
	reg *Registry
	h   TypeHandle
}

// declaredRules is the ordered declared-ID decision list (D2:
// one table per projection question, like storageRules). Rows
// are disjoint by payload shape except funcpoint-named, which
// must precede the allocated-named row.
var declaredRules = []contract.Row[declaredCtx, dialect.ID]{
	{Rule: contract.Rule{ID: "declared-scalar-pin", Why: "scalar declared identity is its carrier pin", Source: "V1 typid.go scalar branch"}, Try: func(x declaredCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*ScalarTypePayload)
		if !ok {
			return 0, false
		}
		return pinID(p.Carrier)
	}},
	{Rule: contract.Rule{ID: "declared-funcpoint-derived", Why: "named funcpoint declared identity is its interned derived ID", Source: "V1 typid.go funcpoint branch"}, Try: func(x declaredCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindFuncPoint {
			return 0, false
		}
		return x.reg.DerivedTypeID(x.h)
	}},
	{Rule: contract.Rule{ID: "declared-structural-derived", Why: "structural shapes declared identity is the interned derived ID", Source: "V1 derivedTypeOf"}, Try: func(x declaredCtx) (dialect.ID, bool) {
		switch x.h.Payload.(type) {
		case *ListTypePayload, *MapTypePayload, *FuncTypePayload, *GenericTypePayload:
			return x.reg.DerivedTypeID(x.h)
		}
		return 0, false
	}},
	{Rule: contract.Rule{ID: "declared-named-allocated", Why: "project named types declared identity is the allocated ID (never the wire join)", Source: "V1 typid.go allocated branch"}, Try: func(x declaredCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*NamedTypePayload); !ok {
			return 0, false
		}
		return x.reg.declaredOfNamed(x.h)
	}},
	{Rule: contract.Rule{ID: "declared-named-wire", Why: "builtin/editor named types without allocation carry their joined wire ID as declared identity (stock TypeProp.Type for editor enums, probe 2026-12-30)", Source: "V1 typid.go mirror/editor branch"}, Try: func(x declaredCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok {
			return 0, false
		}
		return x.reg.WireID(p.Target)
	}},
}

// declaredID mirrors the identity lower recorded as SymbolID:
// allocated ID for project named types (never the wire join),
// interned derived ID for structural shapes, carrier pin for
// scalars.
func (r *Registry) declaredID(h TypeHandle) (dialect.ID, bool) {
	id, _, ok := contract.RunOrdered(declaredCtx{reg: r, h: h}, declaredRules)
	return id, ok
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

// returnCtx is the per-question input of return-ID resolution:
// the handle plus its already-computed declared/storage
// projections (rows may fall back to them in order).
type returnCtx struct {
	reg *Registry
	h   TypeHandle
	set TypeIDSet
}

// returnRules is the ordered return-ID decision list (D2): the
// V1 returnTypeID overrides on top of the storage projection.
// Row order is semantics where shapes overlap (project enum
// declared before stock-enum wire join; entity derived before
// the storage fallback).
var returnRules = []contract.Row[returnCtx, dialect.ID]{
	{Rule: contract.Rule{ID: "return-property", Why: "Property results carry the Property identity, not the int64 storage carrier", Source: "V1 returnTypeID Property branch"}, Try: func(x returnCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*ScalarTypePayload)
		if !ok || p.Carrier != dialect.BuiltinProperty {
			return 0, false
		}
		if id, ok := x.reg.mirrorTypeID(dialect.BuiltinProperty.Name()); ok {
			return id, true
		}
		// The carrier pin is validated fail-closed at dialect
		// load, so this miss is unreachable in practice; if it
		// ever misses, the storage fallback below applies.
		return pinID(dialect.BuiltinProperty)
	}},
	{Rule: contract.Rule{ID: "return-enum-project", Why: "project enum results carry their allocated declared ID", Source: "V1 returnTypeID project-enum branch"}, Try: func(x returnCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindEnum || p.Target.Origin != OriginProject || !x.set.HasDeclared {
			return 0, false
		}
		return x.set.Declared, true
	}},
	{Rule: contract.Rule{ID: "return-enum-stock", Why: "stock enum results carry their joined wire ID", Source: "V1 returnTypeID editor/builtin-enum branch"}, Try: func(x returnCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*NamedTypePayload)
		if !ok || p.Target.Kind != KindEnum || p.Target.Origin == OriginProject {
			return 0, false
		}
		return x.reg.WireID(p.Target)
	}},
	{Rule: contract.Rule{ID: "return-func-declared", Why: "inline func results carry their interned derived ID", Source: "V1 returnTypeID func branch"}, Try: func(x returnCtx) (dialect.ID, bool) {
		if _, ok := x.h.Payload.(*FuncTypePayload); !ok || !x.set.HasDeclared {
			return 0, false
		}
		return x.set.Declared, true
	}},
	{Rule: contract.Rule{ID: "return-entity-derived", Why: "entity<T> results carry the derived entity return ID, editor-gated like V1", Source: "V1 entityReturnBinding + returnTypeID"}, Try: func(x returnCtx) (dialect.ID, bool) {
		p, ok := x.h.Payload.(*GenericTypePayload)
		if !ok || p.Family != dialect.FamilyEntity || !x.reg.hasEditor {
			return 0, false
		}
		return x.reg.entityReturnID(p)
	}},
	{Rule: contract.Rule{ID: "return-storage-fallback", Why: "unmatched results follow the storage projection", Source: "V1 returnTypeID storage fallthrough"}, Try: func(x returnCtx) (dialect.ID, bool) {
		if !x.set.HasStorage {
			return 0, false
		}
		return x.set.Storage, true
	}},
}

// returnID applies the V1 returnTypeID overrides on top of the
// storage projection: Property results carry the Property ID,
// project enum results their declared ID, stock enum results
// their wire ID, inline func results their derived ID.
func (r *Registry) returnID(h TypeHandle, set TypeIDSet) (dialect.ID, bool) {
	id, _, ok := contract.RunOrdered(returnCtx{reg: r, h: h, set: set}, returnRules)
	return id, ok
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
		return x.reg.DerivedTypeID(x.h)
	}
	if id, ok := x.reg.declaredOfNamed(arg); ok {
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
// not by name spelling (D2: V1's post-join name switch replaced
// with identity comparison; a join miss now fails closed like
// V1's id==0 branch instead of keying by name alone).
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
