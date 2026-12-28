package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

// Erased collection type spellings in the mirror (V1
// storageTypeIDFor). Single-sourced here because emit is the
// only consumer.
const (
	erasedListType = "List<object>"
	erasedMapType  = "Map<object, object>"
	funcPointType  = "FuncPoint"
)

// carrierOf returns the builtin carrier handle for a type when
// one is directly recorded (scalar types and named types over
// a scalar record Scalar on the envelope).
func carrierOf(t ir.TypeRef) dialect.BuiltinType {
	if t.Carrier != dialect.BuiltinUnknown {
		return t.Carrier
	}
	switch t.Scalar {
	case dialect.ScalarBool:
		return dialect.BuiltinBool
	case dialect.ScalarString:
		return dialect.BuiltinString
	case dialect.ScalarInt:
		return dialect.BuiltinInt
	case dialect.ScalarFloat:
		return dialect.BuiltinFloat
	}
	return dialect.BuiltinUnknown
}

func pinOf(c dialect.BuiltinType) (uint64, bool) {
	row, ok := dialect.CarrierOf(c)
	if !ok || !row.HasPin {
		return 0, false
	}
	return row.Pin, true
}

func (b *builder) mirrorTypeID(name string) (uint64, bool) {
	if b.deps.Mirror == nil || name == "" {
		return 0, false
	}
	id, ok := b.deps.Mirror.TypeID(name)
	if !ok || id == 0 {
		return 0, false
	}
	return uint64(id), true
}

// mirrorOrEditorTypeID resolves a type name through the
// mirror, then the editor snapshot (component/enum tables).
func (b *builder) mirrorOrEditorTypeID(name string) (uint64, bool) {
	if id, ok := b.mirrorTypeID(name); ok {
		return id, true
	}
	if b.deps.Editor != nil {
		if id, ok := b.deps.Editor.ComponentID(name); ok && id != 0 {
			return id, true
		}
		if id, ok := b.deps.Editor.EnumID(name); ok && id != 0 {
			return id, true
		}
	}
	return 0, false
}

// storageTypeIDOK is the V1 storageTypeIDFor decision list over
// IR types, in V1 order (each stage locked by fixtures; do not
// reorder without updating them):
//  1. unknown → RetSub sentinel;
//  2. alias → object (0), unless the name is a real
//     mirror/editor carrier (Number → component ID);
//  3. tuple → erased List<object>;
//  4. func type → FuncPoint carrier (signature interning is
//     return/typeof-only);
//  5. Property carrier → int64 pin;
//  6. enum → element carrier pin;
//  7. entity<T> → entity storage ID;
//  8. List/Map families → erased collection IDs;
//  9. scalar pin / named allocation / mirror-editor name.
func (b *builder) storageTypeIDOK(t ir.TypeRef) (uint64, bool) {
	if t.Class == ir.TypeUnknown {
		return dialect.RetSub, true
	}
	if t.Class == ir.TypeAlias {
		if id, ok := b.mirrorOrEditorTypeID(t.Name); ok && id != 0 {
			return id, true
		}
		return 0, true
	}
	if sym, ok := b.symbolOf(t); ok && sym.Kind == sema.KindTuple {
		return b.mirrorTypeID(erasedListType)
	}
	if t.Class == ir.TypeFunc {
		return b.mirrorTypeID(funcPointType)
	}
	if carrierOf(t) == dialect.BuiltinProperty {
		return pinOf(dialect.BuiltinInt64)
	}
	if sym, ok := b.symbolOf(t); ok && sym.Kind == sema.KindEnum {
		if id, ok2 := b.enumStorageID(sym); ok2 {
			return id, true
		}
	}
	if t.Class == ir.TypeGeneric {
		if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity {
			return b.entityStorageID(t, gp)
		}
	}
	if t.Class == ir.TypeGeneric {
		if gp, ok := t.Payload.(*ir.GenericPayload); ok {
			switch gp.Family {
			case ir.FamilyList:
				return b.mirrorTypeID(erasedListType)
			case ir.FamilyMap:
				return b.mirrorTypeID(erasedMapType)
			}
		}
	}
	return b.typeIDOfOK(t)
}

// symbolOf recovers the sema identity of a named IR type from
// its numeric ID (lower filled SymbolID from the allocator).
func (b *builder) symbolOf(t ir.TypeRef) (sema.SymbolID, bool) {
	if !t.HasSymbol {
		return sema.SymbolID{}, false
	}
	id, ok := b.numToSym[t.SymbolID]
	return id, ok
}

// enumStorageID resolves an enum's storage ID: the pin of its
// element carrier (V1 enumElementTypeID via carrier table).
func (b *builder) enumStorageID(sym sema.SymbolID) (uint64, bool) {
	if b.deps.Reg == nil {
		return 0, false
	}
	car, ok := b.deps.Reg.ScalarCarrier(sema.NamedType(sym))
	if !ok {
		return 0, false
	}
	return pinOf(car)
}

// entityStorageID resolves entity<T> storage (V1 typid.go):
// bare entity → dialect pin; graph owners → the pre-interned
// derived entity ID; component owners → the component ID.
func (b *builder) entityStorageID(t ir.TypeRef, gp *ir.GenericPayload) (uint64, bool) {
	if len(gp.Args) == 0 {
		return pinOf(dialect.BuiltinEntity)
	}
	arg := gp.Args[0]
	if sym, ok := b.symbolOf(arg); ok {
		if sym.Kind == sema.KindGraph {
			h := sema.GenericType("entity", []sema.TypeHandle{sema.NamedType(sym)})
			if b.deps.Reg != nil && b.deps.Alloc != nil {
				if id, ok2 := b.deps.Reg.DerivedTypeID(h, b.deps.Alloc); ok2 {
					return id, true
				}
			}
			return 0, false
		}
		if arg.HasSymbol {
			return arg.SymbolID, true
		}
	}
	if arg.HasSymbol {
		return arg.SymbolID, true
	}
	if id, ok := b.mirrorOrEditorTypeID(arg.Name); ok {
		return id, true
	}
	return 0, false
}

// typeIDOfOK resolves a named/scalar type ID: scalar pins from
// dialect, allocated IDs for named project types, then
// mirror/editor by name.
func (b *builder) typeIDOfOK(t ir.TypeRef) (uint64, bool) {
	if t.Class == ir.TypeScalar {
		if id, ok := pinOf(t.Carrier); ok {
			return id, true
		}
	}
	if t.HasSymbol {
		if sym, ok := b.symbolOf(t); ok && sym.Kind == sema.KindFuncPoint {
			h := sema.NamedType(sym)
			if b.deps.Reg != nil && b.deps.Alloc != nil {
				if id, ok2 := b.deps.Reg.DerivedTypeID(h, b.deps.Alloc); ok2 {
					return id, true
				}
			}
			return 0, false
		}
		return t.SymbolID, true
	}
	if t.Name != "" {
		if id, ok := b.mirrorOrEditorTypeID(t.Name); ok {
			return id, true
		}
	}
	if car := carrierOf(t); car != dialect.BuiltinUnknown {
		return pinOf(car)
	}
	return 0, false
}

// returnTypeIDOf resolves a ReturnType ID (V1 returnTypeID):
// Property returns carry the Property ID (not its int64
// storage carrier); enum results carry the declared enum ID;
// func results carry the pre-interned signature-class ID
// lower recorded; entity results use entity storage (the V3
// editor runtime-key interning is deferred with the entity
// debt — post-freeze interning cannot mint new keys anyway);
// everything else uses storage.
func (b *builder) returnTypeIDOf(t ir.TypeRef) (uint64, bool) {
	if carrierOf(t) == dialect.BuiltinProperty {
		if id, ok := b.mirrorTypeID(dialect.BuiltinProperty.Name()); ok {
			return id, true
		}
		return pinOf(dialect.BuiltinProperty)
	}
	if sym, ok := b.symbolOf(t); ok && sym.Kind == sema.KindEnum {
		if sym.Origin == sema.OriginProject {
			if t.HasSymbol {
				return t.SymbolID, true
			}
		} else if id, ok2 := b.mirrorOrEditorTypeID(t.Name); ok2 && id != 0 {
			return id, true
		}
	}
	if t.Class == ir.TypeFunc && t.HasSymbol {
		return t.SymbolID, true
	}
	return b.storageTypeIDOK(t)
}

// storageTypeID is the diag-free convenience form for sites
// where a miss has already been diagnosed upstream.
func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	id, _ := b.storageTypeIDOK(t)
	return id
}

// typePresent reports whether t carries any identity facts
// worth diagnosing over when its ID misses.
func typePresent(t ir.TypeRef) bool {
	return t.Class != ir.TypeUnknown && t.Class != ir.TypeVoid
}
