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
		return 0, true
	}
	if b.ix != nil && t.HasSymbol {
		if sym, ok := b.ix.Lookup(t.SymbolID); ok && sym != nil && sym.ID.Kind == sema.KindTuple {
			return b.mirrorTypeID("List<object>")
		}
	}
	if t.Class == sema.ClassFunc || t.Func != nil {
		if id, ok := b.mirrorTypeID("FuncPoint"); ok {
			return id, true
		}
	}
	if carrierOf(t) == dialect.BuiltinProperty {
		if id, ok := b.mirrorTypeID("int64"); ok {
			return id, true
		}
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
