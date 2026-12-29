package emit

import (
	"sort"

	"craftland/compiler/internal/alloc"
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

// scalarType builds the IR scalar TypeRef for a carrier.
func scalarType(c dialect.BuiltinType) ir.TypeRef {
	row, _ := dialect.CarrierOf(c)
	return ir.TypeRef{Class: ir.TypeScalar, Carrier: c, Scalar: row.Scalar}
}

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

// apiID resolves a mirror API ID by (library, name), falling
// back to the unique-across-files reading. Module may be a
// full path or a basename; both are tried (V3 apiID shape).
func (b *builder) apiID(module, name string) (uint64, bool) {
	if b.deps.Mirror == nil || name == "" {
		return 0, false
	}
	m := b.deps.Mirror
	for _, mod := range []string{module, baseName(module)} {
		if mod == "" || mod == "." {
			continue
		}
		if byFile, ok := m.APIsByFile[mod]; ok {
			if id, ok2 := byFile[name]; ok2 && id != 0 {
				return uint64(id), true
			}
		}
	}
	if id, ok := m.UniqueAPI(name); ok {
		return uint64(id), true
	}
	return 0, false
}

func baseName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

// propID resolves a component property ID: allocated space
// for project components, mirror component tables or the
// editor snapshot for builtin/editor components.
func (b *builder) propID(owner sema.SymbolID, member string) (uint64, bool) {
	if b.deps.Reg != nil && b.deps.Alloc != nil && owner.Origin == sema.OriginProject {
		for _, m := range b.deps.Reg.MembersOf(owner) {
			if m.ID.Kind == sema.KindField && m.ID.Name == member {
				if id, ok := b.deps.Alloc.IDFor(alloc.SpaceProp, m.ID.String()); ok {
					return id, true
				}
			}
		}
	}
	if b.deps.Mirror != nil {
		files := make([]string, 0, len(b.deps.Mirror.ComponentsByFile))
		for f := range b.deps.Mirror.ComponentsByFile {
			files = append(files, f)
		}
		sort.Strings(files)
		for _, file := range files {
			for _, comp := range b.deps.Mirror.ComponentsByFile[file] {
				if comp.Name != owner.Name {
					continue
				}
				for _, pr := range comp.Props {
					if pr.Name == member && pr.ID != 0 {
						return uint64(pr.ID), true
					}
				}
			}
		}
	}
	if b.deps.Editor != nil && owner.Name != "" {
		if id, ok := b.deps.Editor.PropID(owner.Name, member); ok && id != 0 {
			return id, true
		}
	}
	return 0, false
}

// eventIDForSymbol resolves an event value ID: allocated
// space for project events, joined stock/editor wire ID
// next (mirror/editor tables precomputed at Build), then the
// bare-name mirror fallback for registries built without the
// join.
func (b *builder) eventIDForSymbol(target sema.SymbolID) (uint64, bool) {
	if b.deps.Alloc != nil && target.Kind == sema.KindEvent {
		if space, ok := sema.SpaceForKind(target.Kind); ok {
			if id, ok2 := b.deps.Alloc.IDFor(space, target.String()); ok2 {
				return id, true
			}
		}
	}
	if b.deps.Reg != nil {
		if id, ok := b.deps.Reg.WireID(target); ok {
			return id, true
		}
	}
	return b.eventIDFor(target.Name)
}

// typeLiteralID resolves a typeof/type-value position to its
// wire ID (storage projection; V3 typeLiteralID shape).
func (b *builder) typeLiteralID(t ir.TypeRef) uint64 {
	if id, ok := b.storageTypeIDOK(t); ok {
		return id
	}
	if id, ok := b.typeIDOfOK(t); ok {
		return id
	}
	return 0
}

// typeNameOf renders a display name for a type (func-call
// naming and diagnostics only; never identity).
func typeNameOf(t ir.TypeRef) string {
	if t.Class == ir.TypeFunc {
		if fp, ok := t.Payload.(*ir.FuncPayload); ok && fp.Func != nil {
			return funcCallName(t)
		}
	}
	if t.Name != "" {
		return t.Name
	}
	if car := carrierOf(t); car != dialect.BuiltinUnknown {
		if row, ok := dialect.CarrierOf(car); ok {
			return row.Name
		}
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok {
		name := familyName(gp.Family)
		if len(gp.Args) == 0 {
			return name
		}
		parts := make([]string, len(gp.Args))
		for i, a := range gp.Args {
			parts[i] = typeNameOf(a)
		}
		out := name + "<"
		for i, p := range parts {
			if i > 0 {
				out += ","
			}
			out += p
		}
		return out + ">"
	}
	return "object"
}

func familyName(f ir.GenericFamily) string {
	switch f {
	case ir.FamilyList:
		return "List"
	case ir.FamilyMap:
		return "Map"
	case ir.FamilyEntity:
		return "entity"
	}
	return "object"
}

// funcCallName renders the stock indirect-call display name:
// "Func(<param types>)<result>".
func funcCallName(t ir.TypeRef) string {
	fp, ok := t.Payload.(*ir.FuncPayload)
	if !ok || fp.Func == nil {
		return "Func()"
	}
	out := "Func("
	for i, p := range fp.Func.Sig.Params {
		if i > 0 {
			out += ","
		}
		out += typeNameOf(p.Type)
	}
	out += ")"
	if fp.Func.Sig.Result != nil {
		out += typeNameOf(*fp.Func.Sig.Result)
	}
	return out
}

// typePresent reports whether t carries any identity facts
// worth diagnosing over when its ID misses.
func typePresent(t ir.TypeRef) bool {
	return t.Class != ir.TypeUnknown && t.Class != ir.TypeVoid
}
