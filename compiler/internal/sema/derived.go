package sema

import (
	"encoding/json"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
)

// Derived shapes are the anonymous type identities that have no
// declaration: collection instantiations and inline function
// signatures. They intern through alloc.InternType under keys
// shaped like V1's FindTypeShape keys (bind/types.go, audit
// 15.32/15.33), rebuilt over typed handles instead of cleaned
// spellings: parts of a shape key are type *identities*, so two
// modules naming the same local type cannot collide, and there
// is no bare-name fallback anywhere (V1 baseTypeIDOf audit
// A-06 rule, kept).
//
// Scope of this increment: List/Map (nested) and func shapes
// intern here. Tuple handles resolve to their named ID (tuples
// are always allocated by the symbol phase — the recorded T6
// delta). Entity generics fail closed until the graph-refs
// family interns runtime:entity keys. The all-object assembly
// collapse (List<object>/Map<_,_> -> pinned family IDs 1/216)
// belongs to emit-assembly, where the editor TupleAssembly
// contract lives; sema always interns the structural shape.

// DerivedKey returns the intern key for a derived shape:
// `List["int"]`, `Map["string","int"]`, or the func class key
// for function shapes. ok is false for scalars, named types,
// and shapes deferred to later families.
func (r *Registry) DerivedKey(h TypeHandle) (string, bool) {
	switch p := h.Payload.(type) {
	case *ListTypePayload:
		if h.Class != TypeList {
			return "", false
		}
		return "List" + jsonStrings([]string{r.typeIdentity(p.Elem)}), true
	case *MapTypePayload:
		if h.Class != TypeMap {
			return "", false
		}
		return "Map" + jsonStrings([]string{r.typeIdentity(p.Key), r.typeIdentity(p.Elem)}), true
	case *FuncTypePayload:
		if h.Class != TypeFunc {
			return "", false
		}
		return r.FuncClassKey(h)
	case *NamedTypePayload:
		if p.Target.Kind == KindFuncPoint {
			return r.FuncClassKey(h)
		}
	}
	return "", false
}

func jsonStrings(parts []string) string {
	b, _ := json.Marshal(parts)
	return string(b)
}

// FuncClassKey returns the derived func-class key for an inline
// signature or a named funcpoint (V1 FunctionResultClass):
// named funcpoints key by declaration site; inline signatures
// key by structural JSON identity (async, per-parameter type
// identities, result identity — parameter names excluded).
func (r *Registry) FuncClassKey(h TypeHandle) (string, bool) {
	switch p := h.Payload.(type) {
	case *NamedTypePayload:
		if h.Class == TypeNamed && p.Target.Kind == KindFuncPoint {
			return "runtime:func-declaration:" + p.Target.Module + ":" + p.Target.Name, true
		}
	case *FuncTypePayload:
		if h.Class == TypeFunc {
			return "runtime:func:" + r.signatureIdentity(p), true
		}
	}
	return "", false
}

type signatureJSON struct {
	Async  bool
	Params []string
	Result string
}

func (r *Registry) signatureIdentity(p *FuncTypePayload) string {
	var params []string // nil when empty: JSON null, as V1
	for _, param := range p.Params {
		params = append(params, r.typeIdentity(param.Type))
	}
	result := ""
	if p.HasResult {
		result = r.typeIdentity(p.Result)
	}
	b, _ := json.Marshal(signatureJSON{Async: p.Async, Params: params, Result: result})
	return string(b)
}

// typeIdentity is the typed counterpart of V1 sourceTypeIdentity:
// scalars by carrier spelling, named types by kind:module:name,
// collections structural, funcs by signature JSON. Out flags are
// not part of a single type's identity (they distinguish
// signatures at the FuncTypePayload level, where sameParams
// already compares them) — matching V1, whose per-parameter
// identity strings also omit the out flag.
func (r *Registry) typeIdentity(h TypeHandle) string {
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		return p.Carrier.Name()
	case *NamedTypePayload:
		return namedKindSpelling(p.Target.Kind) + ":" + p.Target.Module + ":" + p.Target.Name
	case *ListTypePayload:
		return "List<int," + r.typeIdentity(p.Elem) + ">"
	case *MapTypePayload:
		return "Map<" + r.typeIdentity(p.Key) + "," + r.typeIdentity(p.Elem) + ">"
	case *FuncTypePayload:
		return r.signatureIdentity(p)
	case *GenericTypePayload:
		if p.Family == dialect.FamilyEntity && len(p.Args) == 0 {
			return "entity"
		}
		parts := make([]string, len(p.Args))
		for i, a := range p.Args {
			parts[i] = r.typeIdentity(a)
		}
		return p.Family.String() + "<" + strings.Join(parts, ",") + ">"
	}
	return ""
}

func namedKindSpelling(k Kind) string {
	switch k {
	case KindType:
		return "type"
	case KindEnum:
		return "enum"
	case KindComponent:
		return "component"
	case KindTuple:
		return "tuple"
	case KindAlias:
		return "alias"
	case KindFuncPoint:
		return "funcpoint"
	}
	return k.String()
}

// DerivedTypeID returns the stable ID for a resolved type:
// dialect pin for scalars, allocated named ID for project
// declared types, stock wire ID for builtin/editor parts
// (wire_ids.go join), and an interned derived ID for
// structural shapes (parts resolved recursively the same
// way). It fails closed (0,false) when a part has no ID yet,
// and after alloc.FreezeTypes for shapes not interned before
// the freeze (recorded in alloc.MissingTypes).
func (r *Registry) DerivedTypeID(h TypeHandle, al *alloc.Allocator) (dialect.ID, bool) {
	if !h.Valid() || al == nil {
		return 0, false
	}
	switch p := h.Payload.(type) {
	case *ScalarTypePayload:
		row, ok := dialect.CarrierOf(p.Carrier)
		if !ok || !row.HasPin {
			return 0, false
		}
		return dialect.ID(row.Pin), true
	case *NamedTypePayload:
		if p.Target.Kind == KindFuncPoint {
			key, _ := r.FuncClassKey(h)
			id := al.InternType(key, alloc.DerivedFunc, nil)
			return id, id != 0
		}
		if id, ok := al.TypeID(p.Target.String()); ok && id != 0 {
			return id, true
		}
		// Builtin/editor parts carry stock wire IDs from the
		// mirror/editor tables (wire_ids.go), not allocations.
		if id, ok := r.wireIDs[p.Target]; ok && id != 0 {
			return id, true
		}
		return 0, false
	case *ListTypePayload:
		// All-object collapse (V1 typid.go): erased families
		// carry the pinned assembly family ID, never an
		// interned derived entry.
		if isObjectScalar(p.Elem) {
			return dialect.ID(dialect.AssemblyFamilyList), true
		}
		elemID, ok := r.DerivedTypeID(p.Elem, al)
		if !ok {
			return 0, false
		}
		key, _ := r.DerivedKey(h)
		id := al.InternType(key, alloc.DerivedList, []uint64{elemID.Uint64()})
		return id, id != 0
	case *MapTypePayload:
		if isObjectScalar(p.Key) && isObjectScalar(p.Elem) {
			return dialect.ID(dialect.AssemblyFamilyMap), true
		}
		keyID, ok := r.DerivedTypeID(p.Key, al)
		if !ok {
			return 0, false
		}
		elemID, ok := r.DerivedTypeID(p.Elem, al)
		if !ok {
			return 0, false
		}
		key, _ := r.DerivedKey(h)
		id := al.InternType(key, alloc.DerivedMap, []uint64{keyID.Uint64(), elemID.Uint64()})
		return id, id != 0
	case *FuncTypePayload:
		key, _ := r.FuncClassKey(h)
		id := al.InternType(key, alloc.DerivedFunc, nil)
		return id, id != 0
	case *GenericTypePayload:
		if p.Family != dialect.FamilyEntity {
			return 0, false
		}
		if len(p.Args) == 0 {
			// Bare entity: dialect pin 240, never interned
			// (Phase 7 stock probe, #38 item 1).
			row, ok := dialect.CarrierOf(dialect.BuiltinEntity)
			if !ok || !row.HasPin {
				return 0, false
			}
			return dialect.ID(row.Pin), true
		}
		if len(p.Args) != 1 {
			return 0, false
		}
		if arg, ok := p.Args[0].Payload.(*NamedTypePayload); ok && arg.Target.Kind == KindGraph {
			id := al.InternType(entityDerivedKey(arg.Target.Module, arg.Target.Name), alloc.DerivedEntity, nil)
			return id, id != 0
		}
		// V1 falls back to the inner type's own ID.
		return r.DerivedTypeID(p.Args[0], al)
	}
	return 0, false
}

// entityDerivedKey is the single intern key shape for
// component-qualified entity derived types (Phase 8 D1:
// DerivedTypeID for entity<Graph> and entityReturnID for
// entity<ProjectComp> must intern identically).
func entityDerivedKey(module, name string) string {
	return "runtime:entity:" + module + "#" + name
}

// entityWireKey is the intern key shape for builtin/editor
// components keyed by their joined wire ID (V1
// entityReturnBinding fallback branch).
func entityWireKey(id dialect.ID) string {
	return "runtime:entity:" + strconv.FormatInt(int64(id), 10)
}

// receiverReturnKey is the intern key shape of the two
// entity singleton receivers (V1 runtimeEntity).
func receiverReturnKey(global bool) string {
	if global {
		return "runtime:globalEntity"
	}
	return "runtime:thisEntity"
}

// ReceiverReturnID interns the wire return ID of one entity
// singleton receiver (thisEntity / globalEntity). Stock
// carries one such ID per kind per generation (V1
// runtimeEntity interns "runtime:"+name, gated on its editor
// tier; archived bind/project_calls.go). The semantic type of
// both receivers stays the bare entity generic; only the
// caller ReturnType projection differs. No editor snapshot
// (or no allocator) means no stamp.
func (r *Registry) ReceiverReturnID(global bool, al *alloc.Allocator) (dialect.ID, bool) {
	if !r.hasEditor || al == nil {
		return 0, false
	}
	id := al.InternType(receiverReturnKey(global), alloc.DerivedEntity, nil)
	return id, id != 0
}

// ReceiverReturnIDValue is the allocator-bound form for emit
// oracle consumers (the Registry retains the allocator since
// Phase 8R Inc9b); lower stamps via ReceiverReturnID with its
// own allocator handle.
func (r *Registry) ReceiverReturnIDValue(global bool) (uint64, bool) {
	id, ok := r.ReceiverReturnID(global, r.alloc)
	if !ok {
		return 0, false
	}
	return id.Uint64(), true
}
