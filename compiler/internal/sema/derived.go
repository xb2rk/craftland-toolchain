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
// shaped like the FindTypeShape keys (bind/types.go, audit
// 15.32/15.33), rebuilt over typed handles instead of cleaned
// spellings: parts of a shape key are type *identities*, so two
// modules naming the same local type cannot collide, and there
// is no bare-name fallback anywhere (baseTypeIDOf audit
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

// derivedKey returns the intern key for a derived shape:
// `List["int"]`, `Map["string","int"]`, or the func class key
// for function shapes. ok is false for scalars, named types,
// and shapes deferred to later families.
func (r *Registry) derivedKey(h TypeHandle) (string, bool) {
	f := r.FactsOf(h)
	if f.IsCollection {
		switch f.Family {
		case dialect.FamilyList:
			return "List" + jsonStrings([]string{r.typeIdentity(f.ElemType)}), true
		case dialect.FamilyMap:
			return "Map" + jsonStrings([]string{r.typeIdentity(f.KeyType), r.typeIdentity(f.ElemType)}), true
		}
	}
	if f.Func != nil {
		return r.funcClassKey(h)
	}
	if f.NamedOK && f.Named.Kind == KindFuncPoint {
		return r.funcClassKey(h)
	}
	return "", false
}

func jsonStrings(parts []string) string {
	b, _ := json.Marshal(parts)
	return string(b)
}

// funcClassKey returns the derived func-class key for an inline
// signature or a named funcpoint:
// named funcpoints key by declaration site; inline signatures
// key by structural JSON identity (async, per-parameter type
// identities, result identity — parameter names excluded).
func (r *Registry) funcClassKey(h TypeHandle) (string, bool) {
	f := r.FactsOf(h)
	if f.NamedOK && f.Named.Kind == KindFuncPoint {
		return "runtime:func-declaration:" + f.Named.Module.Path + ":" + f.Named.Name, true
	}
	if f.Func != nil {
		return "runtime:func:" + r.signatureIdentity(f.Func), true
	}
	return "", false
}

type signatureJSON struct {
	Async  bool
	Params []string
	Result string
}

func (r *Registry) signatureIdentity(p *FuncTypePayload) string {
	var params []string // nil when empty: JSON null identity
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

// typeIdentity is the typed counterpart of sourceTypeIdentity:
// scalars by carrier spelling, named types by kind:module:name,
// collections structural, funcs by signature JSON. Out flags are
// not part of a single type's identity (they distinguish
// signatures at the FuncTypePayload level, where sameParams
// already compares them) — matching, whose per-parameter
// identity strings also omit the out flag. Checker call
// binding deliberately validates out arguments against each
// declared type's own flags instead of the interned shape
// (FEATURE-MATRIX row func-out-interning).
func (r *Registry) typeIdentity(h TypeHandle) string {
	f := r.FactsOf(h)
	if f.ExactOK {
		return f.ExactCarrier.Name()
	}
	if f.NamedOK {
		return namedKindSpelling(f.Named.Kind) + ":" + f.Named.Module.Path + ":" + f.Named.Name
	}
	if f.IsCollection {
		switch f.Family {
		case dialect.FamilyList:
			return "List<int," + r.typeIdentity(f.ElemType) + ">"
		case dialect.FamilyMap:
			return "Map<" + r.typeIdentity(f.KeyType) + "," + r.typeIdentity(f.ElemType) + ">"
		}
	}
	if f.Func != nil {
		return r.signatureIdentity(f.Func)
	}
	if f.Family == dialect.FamilyEntity && len(f.GenericArgs) == 0 && h.Class == TypeGeneric {
		return "entity"
	}
	if h.Class == TypeGeneric {
		parts := make([]string, len(f.GenericArgs))
		for i, a := range f.GenericArgs {
			parts[i] = r.typeIdentity(a)
		}
		return f.Family.String() + "<" + strings.Join(parts, ",") + ">"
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
func (r *Registry) DerivedTypeID(h TypeHandle) (dialect.ID, bool) {
	if !h.Valid() || r.alloc == nil {
		return 0, false
	}
	f := r.FactsOf(h)
	if f.ExactOK {
		return pinID(f.ExactCarrier)
	}
	if f.NamedOK {
		target := f.Named
		if target.Kind == KindFuncPoint {
			key, _ := r.funcClassKey(h)
			id := r.alloc.InternType(key, alloc.DerivedFunc, nil)
			return id, id != 0
		}
		if id, ok := r.alloc.TypeID(target.String()); ok && id != 0 {
			return id, true
		}
		// Builtin/editor parts carry stock wire IDs from the
		// mirror/editor tables (wire_ids.go), not allocations.
		if id, ok := r.wireIDs[target]; ok && id != 0 {
			return id, true
		}
		return 0, false
	}
	if f.IsCollection {
		// All-object collapse: erased families carry the
		// pinned assembly family ID, never an interned
		// derived entry.
		switch f.Family {
		case dialect.FamilyList:
			if isObjectScalar(f.ElemType) {
				return dialect.ID(dialect.AssemblyFamilyList), true
			}
		case dialect.FamilyMap:
			if isObjectScalar(f.KeyType) && isObjectScalar(f.ElemType) {
				return dialect.ID(dialect.AssemblyFamilyMap), true
			}
		}
		partIDs := make([]dialect.ID, 0, len(f.Children))
		for _, child := range f.Children {
			id, ok := r.DerivedTypeID(child)
			if !ok {
				return 0, false
			}
			partIDs = append(partIDs, id)
		}
		key, _ := r.derivedKey(h)
		kind := alloc.DerivedList
		if f.Family == dialect.FamilyMap {
			kind = alloc.DerivedMap
		}
		id := r.alloc.InternType(key, kind, partIDs)
		return id, id != 0
	}
	if f.Func != nil {
		key, _ := r.funcClassKey(h)
		id := r.alloc.InternType(key, alloc.DerivedFunc, nil)
		return id, id != 0
	}
	if h.Class == TypeGeneric && f.Family == dialect.FamilyEntity {
		if len(f.GenericArgs) == 0 {
			// Bare entity: dialect pin 240, never interned
			// (stock probe, #38 item 1).
			return pinID(dialect.BuiltinEntity)
		}
		if len(f.GenericArgs) != 1 {
			return 0, false
		}
		if argFacts := r.FactsOf(f.GenericArgs[0]); argFacts.NamedOK && argFacts.Named.Kind == KindGraph {
			id := r.alloc.InternType(entityDerivedKey(argFacts.Named.Module.Path, argFacts.Named.Name), alloc.DerivedEntity, nil)
			return id, id != 0
		}
		// falls back to the inner type's own ID.
		return r.DerivedTypeID(f.GenericArgs[0])
	}
	return 0, false
}

// entityDerivedKey is the single intern key shape for
// component-qualified entity derived types (D1:
// DerivedTypeID for entity<Graph> and entityReturnID for
// entity<ProjectComp> must intern identically).
func entityDerivedKey(module, name string) string {
	return "runtime:entity:" + module + "#" + name
}

// entityWireKey is the intern key shape for builtin/editor
// components keyed by their joined wire ID (
// entityReturnBinding fallback branch).
func entityWireKey(id dialect.ID) string {
	return "runtime:entity:" + strconv.FormatInt(int64(id), 10)
}

// receiverReturnKey is the intern key shape of the two
// entity singleton receivers.
func receiverReturnKey(global bool) string {
	if global {
		return "runtime:globalEntity"
	}
	return "runtime:thisEntity"
}

// ReceiverReturnID interns the wire return ID of one entity
// singleton receiver (thisEntity / globalEntity). Stock
// carries one such ID per kind per generation (
// runtimeEntity interns "runtime:"+name, gated on its editor
// tier; archived bind/project_calls.go). The semantic type of
// both receivers stays the bare entity generic; only the
// caller ReturnType projection differs. No editor snapshot
// (or no allocator) means no stamp.
func (r *Registry) ReceiverReturnID(global bool) (dialect.ID, bool) {
	if !r.hasEditor || r.alloc == nil {
		return 0, false
	}
	id := r.alloc.InternType(receiverReturnKey(global), alloc.DerivedEntity, nil)
	return id, id != 0
}
