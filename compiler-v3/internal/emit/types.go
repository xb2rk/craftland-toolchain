package emit

import (
	"path"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/wire"
)

// typeNameOf reduces a TypeRef to its spelling for mirror lookups:
// generic family wins, then the recorded name, then the carrier
// name from the dialect spec table. No literal name switches.
func typeNameOf(t ir.TypeRef) string {
	if t.Family != ast.FamilyNone {
		return t.Family.String()
	}
	if t.Name != "" {
		return t.Name
	}
	return dialect.CarrierOf(t.Carrier).Name
}

// carrierOf returns the typed carrier of t, recovering it from the
// spelling at this emit boundary when the tag is absent.
func carrierOf(t ir.TypeRef) dialect.BuiltinType {
	if t.Carrier != dialect.BuiltinUnknown {
		return t.Carrier
	}
	if bt, ok := dialect.BuiltinByName(t.Name); ok {
		return bt
	}
	return dialect.BuiltinUnknown
}

func typePresent(t ir.TypeRef) bool {
	return t.Name != "" || t.Carrier != dialect.BuiltinUnknown || t.Family != ast.FamilyNone || t.HasSymbol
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
	if b.alloc != nil {
		if id, ok := b.alloc.TypeID(name); ok {
			return id, true
		}
	}
	return 0, false
}

// returnTypeIDOf resolves a ReturnType ID (V1 returnTypeID):
// entity results intern by owner class; enum results carry the
// *declared* enum ID (mirror/editor ID for builtin/editor enums,
// allocated ID for project enums); everything else uses storage.
func (b *builder) returnTypeIDOf(t ir.TypeRef) (uint64, bool) {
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
		return 0, false
	}
	carrier, valid := sema.EnumCarrier(sym.EnumMembers)
	if !valid {
		return 0, false
	}
	var pinName string
	switch carrier {
	case sema.CarrierInt:
		pinName = "int"
	case sema.CarrierString:
		pinName = "string"
	case sema.CarrierBool:
		pinName = "bool"
	case sema.CarrierFloat:
		pinName = "float"
	case sema.CarrierColor:
		pinName = "Color"
	default:
		return 0, false
	}
	return b.mirrorOrEditorTypeID(ir.TypeRef{Name: pinName})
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

func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	id, _ := b.storageTypeIDOK(t)
	return id
}

// storageTypeIDOK is the V1 storageTypeIDFor decision list over IR
// types: nil → RetSub; alias → object (resolved 0); tuple → erased
// List<object>; func-point → FuncPoint; Property carrier → int64;
// List/Map families → erased collection IDs; else named lookup.
func (b *builder) storageTypeIDOK(t ir.TypeRef) (uint64, bool) {
	if t.Name == "nil" {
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
			return b.mirrorTypeID("List<object>")
		}
	}
	if t.Class == sema.ClassFunc || t.Func != nil {
		// Storage positions erase every func type to the FuncPoint
		// carrier (V1 storageTypeIDFor); signature interning applies
		// only to return/typeof positions.
		if id, ok := b.mirrorTypeID("FuncPoint"); ok {
			return id, true
		}
	}
	if carrierOf(t) == dialect.BuiltinProperty {
		if id, ok := b.mirrorTypeID("int64"); ok {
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
	if t.Family == ast.FamilyList || name == "List" {
		return b.mirrorTypeID("List<object>")
	}
	if t.Family == ast.FamilyMap || name == "Map" {
		return b.mirrorTypeID("Map<object, object>")
	}
	return b.typeIDOfOK(t)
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
				if id := b.alloc.InternType("runtime:entity:"+sym.ID.Module+"#"+sym.ID.Name, "entity", nil); id != 0 {
					return id, true
				}
			}
			return 0, false
		}
	}
	if mods := b.graphModules[owner]; len(mods) > 0 && b.alloc != nil {
		// Owner resolves to a graph by name in this compilation
		// (sema arg symbol may be absent for signature types).
		if id := b.alloc.InternType("runtime:entity:"+mods[0]+"#"+owner, "entity", nil); id != 0 {
			return id, true
		}
	}
	if id, ok := b.typeIDOfOK(arg); ok && id != 0 {
		return id, true
	}
	if b.alloc != nil {
		if id := b.alloc.InternType("runtime:entity:Unresolved:"+owner, "entity", nil); id != 0 {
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
	case owner == "Entity":
		key = "runtime:thisEntity"
	case owner == "Global":
		key = "runtime:globalEntity"
	default:
		if cid, ok := b.componentIDByName(owner); ok && cid != 0 {
			key = "runtime:entity:" + formatUint(cid)
		} else if b.ix != nil && arg.HasSymbol {
			if sym, ok := b.ix.Lookup(arg.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindGraph {
				key = "runtime:entity:" + sym.ID.Module + "#" + sym.ID.Name
			} else {
				key = "runtime:entity:Unresolved:" + owner
			}
		} else if mods := b.graphModules[owner]; len(mods) > 0 {
			key = "runtime:entity:" + mods[0] + "#" + owner
		} else {
			key = "runtime:entity:Unresolved:" + owner
		}
	}
	if id := b.alloc.InternType(key, "entity", nil); id != 0 {
		return id, true
	}
	return b.entityStorageID(t)
}

func formatUint(u uint64) string {
	if u == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = byte('0' + u%10)
		u /= 10
	}
	return string(buf[i:])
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

// graphIDFor returns the stock graph operand: the editor
// registration ID for editor graphs, else the generation GraphID.
func (b *builder) graphIDFor(module, graph string) string {
	if b.gen != nil && b.gen.Editor != nil && graph != "" {
		if id, ok := b.gen.Editor.GraphRegistrationID(module, graph); ok {
			return id
		}
	}
	return b.graphID(module)
}

// graphFieldOperand returns the stock field operand for a graph
// field: editor field registration ID when available, else the
// declaration position string.
func (b *builder) graphFieldOperand(ref sema.Ref, field string) string {
	if b.gen != nil && b.gen.Editor != nil {
		if id, ok := b.gen.Editor.GraphFieldID(ref.Module, ref.Graph, field); ok {
			return id
		}
	}
	return posString(ref.Span)
}

// internFuncType interns a func-typed TypeRef by its structural
// signature class (V1 FunctionResultClass): named funcpoint decls
// key by declaration identity, inline signatures by async +
// parameter/result type identities.
func (b *builder) internFuncType(t ir.TypeRef) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	var key string
	if t.HasSymbol && t.Class == sema.ClassFunc {
		key = "runtime:func-declaration:" + t.SymbolID.String()
	} else if t.Func != nil {
		key = "runtime:func:" + funcSigKey(t.Func)
	} else {
		// ClassFunc without payload (bare func class): one shared key.
		key = "runtime:func:"
	}
	id := b.alloc.InternType(key, "func", nil)
	return id, id != 0
}

func funcSigKey(f *ast.FuncTypeRef) string {
	var sb strings.Builder
	if f.Async {
		sb.WriteString("async|")
	}
	sb.WriteString("[")
	for i, p := range f.Sig.Params {
		if i > 0 {
			sb.WriteString(",")
		}
		sb.WriteString(domainTypeKey(p.Type, 0))
	}
	sb.WriteString("]->")
	if f.Sig.Result != nil {
		sb.WriteString(domainTypeKey(*f.Sig.Result, 0))
	} else {
		sb.WriteString("void")
	}
	return sb.String()
}

func domainTypeKey(dt ast.DomainType, depth int) string {
	if depth > 8 {
		return dt.Qualifier + "." + dt.Type.Name
	}
	tr := dt.Type
	var name string
	if tr.Kind == ast.TypeGeneric {
		name = tr.Family.String()
		if name == "" {
			name = tr.Name
		}
		name += "<"
		for i, a := range tr.Args {
			if i > 0 {
				name += ","
			}
			name += domainTypeKey(a, depth+1)
		}
		name += ">"
	} else if tr.Func != nil {
		name = "func:" + funcSigKey(tr.Func)
	} else {
		name = tr.Name
	}
	if dt.Qualifier != "" {
		return dt.Qualifier + "." + name
	}
	return name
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

// apiID resolves a builtin API wire ID by (module, name) from the
// mirror: exact module, basename, then cross-library unique name.
func (b *builder) apiID(module, name string) (uint64, bool) {
	if b.gen == nil || b.gen.Mirror == nil || name == "" {
		return 0, false
	}
	m := b.gen.Mirror
	for _, mod := range []string{module, path.Base(module)} {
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

func (b *builder) allocPropID(comp, member string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	if id, ok := b.alloc.PropID(comp, member); ok {
		return id, true
	}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		return b.alloc.PropID(comp[i+1:], member)
	}
	return 0, false
}

func (b *builder) allocEventID(name string) (uint64, bool) {
	if b.alloc == nil {
		return 0, false
	}
	return b.alloc.EventID("", name)
}

// eventIDFor resolves an event wire ID by name from the editor
// snapshot, then the mirror event tables (unique across files),
// then the allocator. Used for event-rule declarations whose IDs
// sema did not bake into IR.
func (b *builder) eventIDFor(name string) (uint64, bool) {
	if name == "" {
		return 0, false
	}
	if b.gen != nil && b.gen.Editor != nil {
		if id, ok := b.gen.Editor.EventID(name); ok && id != 0 {
			return id, true
		}
	}
	if b.gen != nil && b.gen.Mirror != nil {
		found := map[uint64]bool{}
		for _, file := range contract.SortedKeys(b.gen.Mirror.EventsByFile) {
			if id, ok := b.gen.Mirror.EventsByFile[file][name]; ok && id != 0 {
				found[uint64(id)] = true
			}
		}
		if len(found) == 1 {
			for id := range found {
				return id, true
			}
		}
	}
	return b.allocEventID(name)
}

// propertyID resolves a component property wire ID from editor and
// mirror component tables; the ID must be unique across files.
func (b *builder) propertyID(comp, member string) (uint64, bool) {
	if b.gen == nil || comp == "" {
		return 0, false
	}
	names := []string{comp}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		names = append(names, comp[i+1:])
	}
	found := map[uint64]bool{}
	if snap := b.gen.Editor; snap != nil {
		for _, n := range names {
			if id, ok := snap.PropID(n, member); ok {
				found[id] = true
			}
		}
	}
	if m := b.gen.Mirror; m != nil {
		for _, file := range contract.SortedKeys(m.ComponentsByFile) {
			for _, n := range names {
				c, ok := m.ComponentsByFile[file][n]
				if !ok {
					continue
				}
				for _, p := range c.Props {
					if p.Name == member && p.ID != 0 {
						found[uint64(p.ID)] = true
					}
				}
			}
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

// zeroValue is the carrier zero for a resolved type (V1
// carrier.Table.ZeroWire semantics over the spec row).
func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	return zeroScalar(carrierOf(t))
}
