package sema

import (
	"fmt"
	"strings"

	"craftland/compiler-v2/ast"
)

type AssignContext uint8

const (
	AssignLocal AssignContext = iota + 1
	AssignArgument
	AssignReturn
	AssignCast
	AssignField
	AssignElement
)

// TypeSystem owns accept/reject and conversion selection by context.
type TypeSystem struct {
	index    *Registry
	carriers *CarrierRegistry
}

func NewTypeSystem(ix *Registry, carriers *CarrierRegistry) *TypeSystem {
	return &TypeSystem{index: ix, carriers: carriers}
}

// Assignable decides whether src can be used where dst is expected. All rules
// are derived from the reviewed authority (OB56 V-01..V-05, B-05; V1
// bind/source_types.go:16-319, binding_types.go:121-190).
func (ts *TypeSystem) Assignable(dstInfo, srcInfo TypeInfo, ctx AssignContext) bool {
	// S-013 (GRAMMAR §10.2; OB56 §3.2; V1 bind/source_types.go:84-109,143):
	// a nil literal (empty carrier) is assignable only to nullable declared
	// types ([notnull] declarations reject it). Expected fixtures:
	// S001_scope, S006_alias, S010_collection; rejects: ScalarNil,
	// NonNullAlias (CustomUIWidgetID is [notnull]).
	if srcInfo.Name == "" && srcInfo.Func == nil {
		if dstInfo.Name == "" {
			return true
		}
		return ts.index.NullableDeclared(dstInfo)
	}
	// Integer literal into an int-carried enum (V1 enumAcceptsValue).
	if srcInfo.LiteralInt && ts.index.HasEnum(dstInfo.Name) && ts.index.EnumBases[dstInfo.Name] == "int" {
		return true
	}
	dst := ts.refOf(dstInfo)
	src := ts.refOf(srcInfo)
	return ts.assignableRefs(dst, src, ctx, map[string]bool{})
}

// refOf resolves a TypeInfo to a TypeRef, preserving structured refs and
// function signatures.
func (ts *TypeSystem) refOf(ti TypeInfo) TypeRef {
	if ti.Ref != nil {
		return *ti.Ref
	}
	if ti.Func != nil {
		return TypeRef{Name: ti.Name, Func: ti.Func}
	}
	return ts.index.ParseTypeRef(ast.TypeRef{Name: ti.Name}, ts.carriers)
}

func (ts *TypeSystem) assignableRefs(dst, src TypeRef, ctx AssignContext, seen map[string]bool) bool {
	if dst.Func != nil || src.Func != nil {
		return ts.funcAssignable(dst, src, ctx, seen)
	}
	if (dst.AliasOp != ast.AliasNone && len(dst.Args) > 0) || (src.AliasOp != ast.AliasNone && len(src.Args) > 0) {
		return ts.aliasAssignable(dst, src, ctx, seen)
	}
	if dst.Unknown || src.Unknown || dst.Name == "" || src.Name == "" {
		return false
	}
	if dst.Name == src.Name && dst.Family == src.Family {
		return true
	}
	// Qualified and bare spellings of one declaration (CameraAPI.CameraType
	// vs CameraType), or two names sharing one mirror type ID.
	if ts.index.SameDeclaration(dst.Name, src.Name) {
		return true
	}
	// Special ID pairs (OB56 V-01): BigFloat<-int/int64/float outside
	// containers, float/int64<-int, int<-Type, ScriptID<-StaticScriptID.
	if ts.StrictIDPair(dst.Name, src.Name, ctx == AssignElement) {
		return true
	}
	// Nominal upcast along the define parent chain (ItemID -> AssetConfigID).
	if ts.nominalAssignable(dst.Name, src.Name) {
		return true
	}
	// Transparent `alias` destination derefs to its target identity
	// (alias MyInt = int). `define` destinations are nominal and opaque:
	// no deref, so ItemID never widens to AssetConfigID by this rule.
	if parent := ts.index.AliasTarget(dst.Name); parent != "" {
		parentRef := ts.index.ParseTypeRef(ast.TypeRef{Name: parent}, ts.carriers)
		if ts.assignableRefs(parentRef, src, ctx, seen) {
			return true
		}
	}
	// Root object accepts any typed operand (V1 binding_types.go:121-127).
	if dst.Name == "object" && dst.Family == "" {
		return true
	}
	// Stock accepts any typed operand assigned to string (V1
	// source_types.go:33; e.g. Display = label where label is an entity).
	if dst.Name == "string" && dst.Family == "" && src.Name != "" {
		return true
	}
	// Stock accepts any typed operand assigned to string (V1 source_types.go:33).
	if dst.Name == "string" && dst.Family == "" {
		return true
	}
	// Entity views accept a bare entity/object operand (V1 binding_types.go:151-165).
	if dst.Family == "entity" && (src.Name == "object" || src.Name == "entity" || src.Family == "entity") {
		return true
	}
	// Erased object collections widen to typed collections (V1 source_types.go:143).
	if dst.Family == src.Family && (dst.Family == "List" || dst.Family == "Map") &&
		len(src.Args) > 0 && src.Args[0].Name == "object" {
		return true
	}
	// Typed collections compare element-wise in container context
	// (V1 collectionAssignable): List<LevelObjectID> rejects List<ItemID>.
	if dst.Family == src.Family && (dst.Family == "List" || dst.Family == "Map") &&
		len(dst.Args) == len(src.Args) && len(dst.Args) > 0 {
		ok := true
		for i := range dst.Args {
			if !ts.assignableRefs(dst.Args[i], src.Args[i], AssignElement, seen) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	// Enum values assign to their declared carrier only (V1 enumAssignableTo);
	// a different nominal enum is never interchangeable. Element enums
	// ([element T]) also assign to T itself (V1 bind/element_enums.go).
	if ts.index.HasEnum(src.Name) {
		if elem := ts.index.EnumElements[src.Name]; elem != "" && (dst.Name == elem || ts.index.SameDeclaration(dst.Name, elem)) {
			return true
		}
		if carrier := ts.enumCarrier(src.Name); carrier != "" && dst.Family == "" && dst.Name == carrier {
			return true
		}
		// Element enums ([element T]) assign only to T (or its mirror-equal
		// spelling, handled above); a plain enum assigns only to its carrier.
		// Enum values widen to a nominal destination sharing the scalar
		// carrier in return position regardless of element target (OB56
		// V-01: return follows declared type; stock ReturnUnrelatedCarrier),
		// and in argument position only for plain (non-element) enums.
		// Element position never widens this way: stock rejects
		// List<ItemID>{EResWidget.First} (carrier fixtures).
		if carrier := ts.enumCarrier(src.Name); carrier != "" && !ts.index.HasEnum(dst.Name) &&
			(ctx == AssignReturn || (ctx == AssignArgument && ts.index.EnumElements[src.Name] == "")) &&
			ts.index.ScalarCarrier(dst.Name) == carrier {
			return true
		}
	}
	// Numeric promotion / literal widening (scalar identities only; nominal
	// and enum identities are handled above and never widen implicitly).
	if !ts.index.HasEnum(dst.Name) && !ts.index.HasEnum(src.Name) &&
		ts.isNumeric(dst.Carrier) && ts.isNumeric(src.Carrier) {
		if ctx == AssignArgument || ctx == AssignLocal || ctx == AssignField || ctx == AssignReturn {
			if dst.Name == "float" || dst.Name == "Number" || dst.Name == "BigFloat" || dst.Name == "int64" {
				return true
			}
		}
		if (dst.Name == "Number" || src.Name == "Number") && (ctx == AssignReturn || ctx == AssignField || ctx == AssignElement) {
			return true
		}
	}
	return false
}

// nominalAssignable reports whether src upcasts to dst along its define
// parent chain (V1 source_types.go nominalAssignable).
func (ts *TypeSystem) nominalAssignable(dst, src string) bool {
	for _, parent := range ts.index.NominalParents(src) {
		if parent == dst {
			return true
		}
	}
	return false
}

// enumCarrier returns the declared storage carrier of an enum type.
func (ts *TypeSystem) enumCarrier(name string) string {
	if base := ts.index.EnumBases[name]; base != "" {
		return base
	}
	if ts.index.HasEnum(name) {
		return "int"
	}
	return ts.index.ScalarCarrier(name)
}

// funcAssignable compares function-point types structurally (V1
// source_types.go sameFunctionType: parameter count/out-flags/types and result).
func (ts *TypeSystem) funcAssignable(dst, src TypeRef, ctx AssignContext, seen map[string]bool) bool {
	if dst.Func == nil || src.Func == nil {
		return false
	}
	if len(dst.Func.Params) != len(src.Func.Params) {
		return false
	}
	for i := range dst.Func.Params {
		dp, sp := dst.Func.Params[i], src.Func.Params[i]
		if dp.IsOut != sp.IsOut {
			return false
		}
		if !ts.assignableRefs(dp.Type, sp.Type, AssignArgument, seen) {
			return false
		}
	}
	if dst.Func.Result.Name == "" && src.Func.Result.Name == "" {
		return true
	}
	return ts.assignableRefs(dst.Func.Result, src.Func.Result, AssignReturn, seen)
}

func aliasRefKey(r TypeRef) string {
	parts := make([]string, len(r.Args))
	for i, a := range r.Args {
		parts[i] = a.Name
	}
	return fmt.Sprintf("%s|%d|%s", r.Name, r.AliasOp, strings.Join(parts, ","))
}

// aliasAssignable applies alias union/intersection semantics (GRAMMAR §4.3/§9.4,
// V1 bind/aliases.go:59-92): a union target needs one matching alternative, an
// intersection target needs all of them; a union source needs every
// alternative assignable, an intersection source needs one. The seen set is a
// recursion stack (deleted on return) so cyclic aliases fail closed.
func (ts *TypeSystem) aliasAssignable(dst, src TypeRef, ctx AssignContext, seen map[string]bool) bool {
	if dst.AliasOp == ast.AliasUnion {
		key := "dst|" + aliasRefKey(dst)
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		for _, alt := range dst.Args {
			if ts.assignableRefs(alt, src, ctx, seen) {
				return true
			}
		}
		return false
	}
	if dst.AliasOp == ast.AliasIntersection {
		key := "dst|" + aliasRefKey(dst)
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		for _, alt := range dst.Args {
			if !ts.assignableRefs(alt, src, ctx, seen) {
				return false
			}
		}
		return len(dst.Args) > 0
	}
	if src.AliasOp == ast.AliasUnion {
		key := "src|" + aliasRefKey(src)
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		for _, alt := range src.Args {
			if !ts.assignableRefs(dst, alt, ctx, seen) {
				return false
			}
		}
		return len(src.Args) > 0
	}
	if src.AliasOp == ast.AliasIntersection {
		key := "src|" + aliasRefKey(src)
		if seen[key] {
			return false
		}
		seen[key] = true
		defer delete(seen, key)
		for _, alt := range src.Args {
			if ts.assignableRefs(dst, alt, ctx, seen) {
				return true
			}
		}
		return false
	}
	return ts.assignableRefs(dst, src, ctx, seen)
}

// StrictIDPair implements the OB56 special ID-pair table (V1
// bind/source_types.go:54-79 by mirror ID 69/4/108/3/1027/286/287; here by
// type name, directional): BigFloat<-int/int64/float outside containers,
// float/int64<-int, int<-Type, ScriptID/GraphID<-StaticScriptID/StaticGraphID.
// Mirror type IDs for the strict-pair table (V1 carrier pins; OB56 V-01).
const (
	pinInt            = 3
	pinFloat          = 4
	pinBigFloat       = 69
	pinInt64          = 108
	pinScriptID       = 286
	pinStaticScriptID = 287
	pinType           = 1027
)

func (ts *TypeSystem) StrictIDPair(dst, src string, inContainer bool) bool {
	if ts.index != nil && ts.index.Mirror != nil {
		lookup := func(name string) (uint64, bool) {
			base := name
			if i := strings.LastIndex(base, "."); i >= 0 {
				base = base[i+1:]
			}
			if id, ok := ts.index.Mirror.TypesByName[base]; ok && id != 0 {
				return id, true
			}
			if id, ok := ts.index.Mirror.EnumsByName[base]; ok && id != 0 {
				return id, true
			}
			return 0, false
		}
		if dstID, ok1 := lookup(dst); ok1 {
			if srcID, ok2 := lookup(src); ok2 {
				switch dstID {
				case pinBigFloat:
					if inContainer {
						return false
					}
					return srcID == pinInt || srcID == pinInt64 || srcID == pinFloat
				case pinFloat, pinInt64:
					return srcID == pinInt
				case pinInt:
					return srcID == pinType
				case pinScriptID:
					return srcID == pinStaticScriptID
				}
				return false
			}
		}
	}
	// Name fallback for mirror-less unit contexts.
	switch dst {
	case "BigFloat":
		if inContainer {
			return false
		}
		return src == "int" || src == "int64" || src == "float"
	case "float", "int64":
		return src == "int"
	case "int":
		return src == "Type"
	case "ScriptID", "GraphID":
		return src == "StaticScriptID" || src == "StaticGraphID"
	}
	return false
}
