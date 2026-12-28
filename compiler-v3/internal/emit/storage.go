package emit

import (
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
)

// Erased wire carrier names and runtime interning key prefixes.
const (
	erasedListType  = "List<object>"
	erasedMapType   = "Map<object, object>"
	funcPointType   = "FuncPoint"
	runtimeKeyThis  = "runtime:thisEntity"
	runtimeKeyGlob  = "runtime:globalEntity"
	runtimeEntPfx   = "runtime:entity:"
	runtimeEntUnres = "runtime:entity:Unresolved:"
	runtimeFuncPfx  = "runtime:func:"
	runtimeFuncDecl = "runtime:func-declaration:"
)

func entityGraphKey(module, name string) string {
	return runtimeEntPfx + module + "#" + name
}

func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	id, _ := b.storageTypeIDOK(t)
	return id
}

// storageTypeIDOK is the V1 storageTypeIDFor decision list over IR
// types, in V1 order (each stage locked by fixtures; do not reorder
// without updating them):
//  1. nil → RetSub;
//  2. alias → object (resolved 0), unless the name is a real
//     mirror/editor carrier (Number → component ID);
//  3. tuple → erased List<object>;
//  4. func type → FuncPoint carrier (signature interning is
//     return/typeof-only);
//  5. Property carrier → int64;
//  6. enum → element/carrier storage ID (enumStorageID);
//  7. entity<T> → entityStorageID (graph owners interned,
//     component owners use the component ID);
//  8. List/Map families → erased collection IDs;
//  9. named lookup (mirror → editor → allocator).
func (b *builder) storageTypeIDOK(t ir.TypeRef) (uint64, bool) {
	if t.Name == dialect.ScalarNil.String() {
		return retSub, true
	}
	if t.Class == sema.ClassAlias {
		// Aliases erase to object (0) UNLESS the name is a real
		// mirror/editor carrier (e.g. Number is both an alias union
		// in Math.fcc scope and a mirror component with ID 7; stock
		// return types use the component ID).
		if id, ok := b.mirrorOrEditorTypeID(t); ok && id != 0 {
			return id, true
		}
		return 0, true
	}
	if b.ix != nil && t.HasSymbol {
		if sym, ok := b.ix.Lookup(t.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindTuple {
			return b.mirrorTypeID(erasedListType)
		}
	}
	if t.Class == sema.ClassFunc || t.Func != nil {
		// Storage positions erase every func type to the FuncPoint
		// carrier (V1 storageTypeIDFor); signature interning applies
		// only to return/typeof positions.
		if id, ok := b.mirrorTypeID(funcPointType); ok {
			return id, true
		}
	}
	if carrierOf(t) == dialect.BuiltinProperty {
		if id, ok := b.mirrorTypeID(dialect.BuiltinInt64.Name()); ok {
			return id, true
		}
	}
	if t.Class == sema.ClassNamed && t.HasSymbol && b.ix != nil {
		if sym, ok := b.ix.Lookup(t.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindEnum {
			if id, ok2 := b.enumStorageID(sym); ok2 {
				return id, true
			}
		}
	}
	if t.Family == ast.FamilyEntity {
		return b.entityStorageID(t)
	}
	name := typeNameOf(t)
	if t.Family == ast.FamilyList || name == dialect.BuiltinList.Name() {
		return b.mirrorTypeID(erasedListType)
	}
	if t.Family == ast.FamilyMap || name == dialect.BuiltinMap.Name() {
		return b.mirrorTypeID(erasedMapType)
	}
	return b.typeIDOfOK(t)
}

func (b *builder) mirrorTypeID(name string) (uint64, bool) {
	if b.gen == nil || b.gen.Mirror == nil {
		return 0, false
	}
	id, ok := b.gen.Mirror.TypeID(name)
	if !ok || id == 0 {
		return 0, false
	}
	return uint64(id), true
}

// typeIDOfOK resolves a named type ID: mirror hit (ID 0 = object
// carrier counts as resolved), editor snapshot, then allocator.
func (b *builder) typeIDOfOK(t ir.TypeRef) (uint64, bool) {
	if id, ok := b.mirrorOrEditorTypeID(t); ok {
		return id, true
	}
	name := typeNameOf(t)
	if name == "" {
		return 0, false
	}
	if b.alloc != nil {
		if t.HasSymbol {
			if id, ok := b.alloc.TypeIDFor(t.SymbolID.String()); ok {
				return id, true
			}
		}
		if id, ok := b.alloc.TypeID(name); ok {
			return id, true
		}
	}
	return 0, false
}

// entitySingletonType builds the entity<owner> type for the
// thisEntity/globalEntity singleton callers.
func entitySingletonType(owner string) ir.TypeRef {
	return ir.TypeRef{Class: sema.ClassGeneric, Family: ast.FamilyEntity, Name: dialect.BuiltinEntity.Name(), Args: []ir.TypeRef{{Name: owner}}}
}

// entityStorageID resolves an entity<T> storage ID (V1 typid.go,
// slots/params/VarDef): graph owners intern a derived runtime ID,
// component owners use the component's own ID, plain entity uses
// the named carrier ID.
func (b *builder) entityStorageID(t ir.TypeRef) (uint64, bool) {
	if len(t.Args) == 0 {
		return b.typeIDOfOK(t)
	}
	arg := t.Args[0]
	owner := typeNameOf(arg)
	// Graph owners intern a derived runtime ID (V1 typid.go);
	// component owners use the component's own ID.
	if b.ix != nil && arg.HasSymbol {
		if sym, ok := b.ix.Lookup(arg.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindGraph {
			if b.alloc != nil {
				if id := b.alloc.InternType(entityGraphKey(sym.ID.Module, sym.ID.Name), "entity", nil); id != 0 {
					return id, true
				}
			}
			return 0, false
		}
	}
	if mods := b.graphModules[owner]; len(mods) > 0 && b.alloc != nil {
		// Owner resolves to a graph by name in this compilation
		// (sema arg symbol may be absent for signature types).
		if id := b.alloc.InternType(entityGraphKey(mods[0], owner), "entity", nil); id != 0 {
			return id, true
		}
	}
	if id, ok := b.typeIDOfOK(arg); ok && id != 0 {
		return id, true
	}
	if b.alloc != nil {
		if id := b.alloc.InternType(runtimeEntUnres+owner, "entity", nil); id != 0 {
			return id, true
		}
	}
	return 0, false
}

// returnEntityID resolves an entity<T> return/typeof ID (V1
// entity_return.go): with an editor snapshot, entity returns carry
// an interned runtime class ID keyed by owner (component decimal
// ID, graph path, this/global singleton, or unresolved). Without
// an editor it degrades to the storage rule.
func (b *builder) returnEntityID(t ir.TypeRef) (uint64, bool) {
	if len(t.Args) == 0 {
		return b.storageTypeIDOK(t)
	}
	if b.gen == nil || b.gen.Editor == nil || b.alloc == nil {
		return b.entityStorageID(t)
	}
	arg := t.Args[0]
	owner := typeNameOf(arg)
	var key string
	switch {
	case owner == dialect.ThisEntityOwner:
		key = runtimeKeyThis
	case owner == dialect.GlobalEntityOwner:
		key = runtimeKeyGlob
	default:
		if cid, ok := b.componentIDByName(owner); ok && cid != 0 {
			key = runtimeEntPfx + strconv.FormatUint(cid, 10)
		} else if b.ix != nil && arg.HasSymbol {
			if sym, ok := b.ix.Lookup(arg.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindGraph {
				key = entityGraphKey(sym.ID.Module, sym.ID.Name)
			} else {
				key = runtimeEntUnres + owner
			}
		} else if mods := b.graphModules[owner]; len(mods) > 0 {
			key = entityGraphKey(mods[0], owner)
		} else {
			key = runtimeEntUnres + owner
		}
	}
	if id := b.alloc.InternType(key, "entity", nil); id != 0 {
		return id, true
	}
	return b.entityStorageID(t)
}

// returnTypeIDOf resolves a ReturnType ID (V1 returnTypeID):
// Property returns carry the Property ID (not its int64 storage
// carrier); entity results intern by owner class; enum results
// carry the *declared* enum ID (mirror/editor ID for builtin/editor
// enums, allocated ID for project enums); func results intern by
// signature class; everything else uses storage.
func (b *builder) returnTypeIDOf(t ir.TypeRef) (uint64, bool) {
	if carrierOf(t) == dialect.BuiltinProperty {
		if id, ok := b.mirrorTypeID(dialect.BuiltinProperty.Name()); ok {
			return id, true
		}
	}
	if t.Family == ast.FamilyEntity {
		return b.returnEntityID(t)
	}
	if t.Class == sema.ClassNamed && t.HasSymbol && b.ix != nil {
		if sym, ok := b.ix.Lookup(t.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindEnum {
			if sym.ID.Tier == sema.TierProject {
				if b.alloc != nil {
					if id, ok2 := b.alloc.TypeID(sym.ID.Name); ok2 && id != 0 {
						return id, true
					}
				}
			} else if id, ok2 := b.mirrorOrEditorTypeID(t); ok2 && id != 0 {
				return id, true
			}
		}
	}
	if t.Class == sema.ClassFunc || t.Func != nil {
		if id, ok := b.internFuncType(t); ok {
			return id, true
		}
	}
	return b.storageTypeIDOK(t)
}

// componentIDByName resolves a component carrier ID from mirror
// component tables, then the editor snapshot.
func (b *builder) componentIDByName(name string) (uint64, bool) {
	if b.gen != nil && b.gen.Mirror != nil {
		for _, file := range contract.SortedKeys(b.gen.Mirror.ComponentsByFile) {
			if c, ok := b.gen.Mirror.ComponentsByFile[file][name]; ok && c.ID != 0 {
				return uint64(c.ID), true
			}
		}
	}
	if b.gen != nil && b.gen.Editor != nil {
		if id, ok := b.gen.Editor.ComponentID(name); ok && id != 0 {
			return id, true
		}
	}
	return 0, false
}

// enumStorageID resolves the storage ID of an enum type (V1
// storageTypeIDFor enum paths): [element T] enums store as T;
// plain enums store as their decoded carrier pin. Returns ok=false
// when neither applies (named-ID fallback upstream).
func (b *builder) enumStorageID(sym *sema.Symbol) (uint64, bool) {
	if sym.ElementType != nil {
		et := ir.TypeRefFromInfo(b.ix.Classify(sym.FileID, *sym.ElementType))
		return b.mirrorOrEditorTypeID(et)
	}
	if len(sym.EnumMembers) == 0 {
		// JSON-only editor enums (no header members): derive the
		// carrier from the snapshot items (V1 EnumStorage fallback).
		if b.gen != nil && b.gen.Editor != nil {
			for site, items := range b.gen.Editor.Enums {
				_, name, _ := strings.Cut(site, "\x00")
				if name != sym.ID.Name {
					continue
				}
				pin := "int"
				for _, v := range items {
					if v.IsString {
						pin = "string"
						break
					}
				}
				return b.mirrorOrEditorTypeID(ir.TypeRef{Name: pin})
			}
		}
		return 0, false
	}
	carrier, valid := sema.EnumCarrier(sym.EnumMembers)
	if !valid {
		return 0, false
	}
	var bt dialect.BuiltinType
	switch carrier {
	case sema.CarrierInt:
		bt = dialect.BuiltinInt
	case sema.CarrierString:
		bt = dialect.BuiltinString
	case sema.CarrierBool:
		bt = dialect.BuiltinBool
	case sema.CarrierFloat:
		bt = dialect.BuiltinFloat
	case sema.CarrierColor:
		bt = dialect.BuiltinColor
	default:
		return 0, false
	}
	return b.mirrorOrEditorTypeID(ir.TypeRef{Name: bt.Name()})
}

// mirrorOrEditorTypeID resolves a type ID from mirror/editor
// tables only (never the allocator).
func (b *builder) mirrorOrEditorTypeID(t ir.TypeRef) (uint64, bool) {
	name := typeNameOf(t)
	if name == "" {
		return 0, false
	}
	if b.gen != nil && b.gen.Mirror != nil {
		if id, ok := b.gen.Mirror.TypeID(name); ok {
			return uint64(id), true
		}
		if id, ok := b.gen.Mirror.EnumID(name); ok && id != 0 {
			return uint64(id), true
		}
	}
	if b.gen != nil && b.gen.Editor != nil {
		if id, ok := b.gen.Editor.ComponentID(name); ok {
			return id, true
		}
		if id, ok := b.gen.Editor.EnumID(name); ok {
			return id, true
		}
	}
	return 0, false
}

// enumElementIsEntity reports whether the enum type's declared
// element type is the entity carrier (V1 isEntity(element) in
// EnumWireValue).
func (b *builder) enumElementIsEntity(t ir.TypeRef) bool {
	if b.ix == nil || !t.HasSymbol {
		return false
	}
	sym, ok := b.ix.Lookup(t.SymbolID)
	if !ok || sym == nil || sym.ElementType == nil {
		return false
	}
	et := ir.TypeRefFromInfo(b.ix.Classify(sym.FileID, *sym.ElementType))
	return carrierOf(et) == dialect.BuiltinEntity || et.Family == ast.FamilyEntity
}

func (b *builder) internFuncType(t ir.TypeRef) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	var key string
	if t.HasSymbol && t.Class == sema.ClassFunc {
		key = runtimeFuncDecl + t.SymbolID.String()
	} else if t.Func != nil {
		key = runtimeFuncPfx + funcCallName(t.Func)
	} else {
		// ClassFunc without payload (bare func class): one shared key.
		key = runtimeFuncPfx
	}
	id := b.alloc.InternType(key, "func", nil)
	return id, id != 0
}

// funcCallName renders the stock signature spelling used both as
// indirect-call caller name and as the func interning key body
// (V1 FunctionResultClass): Func(<param spellings>)<result>, with
// an "async " prefix for async signatures.
func funcCallName(f *ast.FuncTypeRef) string {
	params := make([]string, 0, len(f.Sig.Params))
	for _, p := range f.Sig.Params {
		params = append(params, domainSpelling(p.Type))
	}
	name := "Func(" + strings.Join(params, ",") + ")"
	if f.Sig.Result != nil {
		name += domainSpelling(*f.Sig.Result)
	}
	if f.Async {
		name = "async " + name
	}
	return name
}

// domainSpelling renders a DomainType as written (qualifier.name,
// generic args, nested func signatures). Single renderer for this
// package (caller names + intern keys).
func domainSpelling(dt ast.DomainType) string {
	tr := dt.Type
	base := ""
	switch {
	case tr.Kind == ast.TypeGeneric:
		fam := tr.Family.String()
		if fam == "" {
			fam = tr.Name
		}
		args := make([]string, 0, len(tr.Args))
		for _, a := range tr.Args {
			args = append(args, domainSpelling(a))
		}
		base = fam + "<" + strings.Join(args, ",") + ">"
	case tr.Func != nil:
		base = funcCallName(tr.Func)
	default:
		base = tr.Name
	}
	if dt.Qualifier != "" {
		return dt.Qualifier + "." + base
	}
	return base
}
