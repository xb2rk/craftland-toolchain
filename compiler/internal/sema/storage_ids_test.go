package sema

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/toolchain"
)

func pinOf(t *testing.T, c dialect.BuiltinType) dialect.ID {
	t.Helper()
	row, ok := dialect.CarrierOf(c)
	if !ok || !row.HasPin {
		t.Fatalf("carrier %v has no pin", c)
	}
	return dialect.ID(row.Pin)
}

// TestTypeIDsStorageProjections pins the storage/declared/
// return projections of the Inc2 resolver against the old
// emit decision list, especially where rows overlap: enum
// element pin beats the wire join for storage, but the wire
// ID wins for the return projection of a stock enum.
func TestTypeIDsStorageProjections(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	al := alloc.New(dialect.IDFloor, nil)
	reg.AttachAllocator(al)
	reg.AllocateNamedSymbols(al)
	reg.AttachMirror(&toolchain.Mirror{
		TypesByName: map[string]dialect.ID{
			"BuiltinBase":         777,
			"List<object>":        4242,
			"Map<object, object>": 4244,
			"Property":            31337,
		},
		EnumsByName: map[string]dialect.ID{"BuiltinEnum": 888},
	})

	allocated := func(space alloc.Space, sym SymbolID) dialect.ID {
		t.Helper()
		id, ok := al.IDFor(space, sym.String())
		if !ok {
			t.Fatalf("%s has no allocated ID", sym)
		}
		return id
	}
	targetOf := func(h TypeHandle) SymbolID {
		t.Helper()
		p, ok := h.Payload.(*NamedTypePayload)
		if !ok {
			t.Fatalf("handle payload %T is not named", h.Payload)
		}
		return p.Target
	}

	// Scalar: pin everywhere.
	set := reg.TypeIDs(ScalarType(dialect.BuiltinInt))
	if set.Storage != pinOf(t, dialect.BuiltinInt) || set.Declared != set.Storage || set.Return != set.Storage ||
		!set.HasStorage || !set.HasDeclared || !set.HasReturn {
		t.Errorf("int TypeIDs = %+v, want all pin %d", set, pinOf(t, dialect.BuiltinInt))
	}

	// Project named type: allocated ID everywhere.
	animal := byName("Animal")
	wantAnimal := allocated(alloc.SpaceType, targetOf(animal))
	set = reg.TypeIDs(animal)
	if set.Storage != wantAnimal || set.Declared != wantAnimal || set.Return != wantAnimal {
		t.Errorf("Animal TypeIDs = %+v, want allocated %d everywhere", set, wantAnimal)
	}

	// Project enum (element string): storage is the string
	// pin, declared/return are the allocated enum ID.
	mood := byName("Mood")
	wantMood := allocated(alloc.SpaceType, targetOf(mood))
	set = reg.TypeIDs(mood)
	if set.Storage != pinOf(t, dialect.BuiltinString) || set.Declared != wantMood || set.Return != wantMood {
		t.Errorf("Mood TypeIDs = %+v, want storage string pin, declared/return %d", set, wantMood)
	}

	// Stock enum (element int): storage is the int pin even
	// though a wire ID was joined; return takes the wire ID.
	set = reg.TypeIDs(byName("BuiltinEnum"))
	if set.Storage != pinOf(t, dialect.BuiltinInt) || set.Return != 888 {
		t.Errorf("BuiltinEnum TypeIDs = %+v, want storage int pin, return 888", set)
	}
	// Declared falls back to the joined wire ID when no
	// allocation exists (stock probe 2026-12-30: TypeProp.Type
	// for editor/builtin enum fields is the wire ID).
	if !set.HasDeclared || set.Declared != 888 {
		t.Errorf("BuiltinEnum Declared = %d,%v, want wire 888", set.Declared, set.HasDeclared)
	}

	// Stock define over object: wire join beats the scalar
	// carrier fallback (mirror branch precedes it, as in emit).
	set = reg.TypeIDs(byName("BuiltinBase"))
	if set.Storage != 777 || set.Return != 777 {
		t.Errorf("BuiltinBase TypeIDs = %+v, want wire 777 storage/return", set)
	}

	// Tuple: storage erased to the mirror List<object>, declared
	// is the allocated tuple ID.
	pair := byName("Pair")
	wantPair := allocated(alloc.SpaceType, targetOf(pair))
	set = reg.TypeIDs(pair)
	if set.Storage != 4242 || set.Declared != wantPair {
		t.Errorf("Pair TypeIDs = %+v, want erased 4242 storage, declared %d", set, wantPair)
	}

	// List<int>: storage erased; declared is the interned
	// derived ID; return follows storage.
	set = reg.TypeIDs(ListType(ScalarType(dialect.BuiltinInt)))
	derivedID, ok := reg.DerivedTypeID(ListType(ScalarType(dialect.BuiltinInt)))
	if !ok {
		t.Fatal("List<int> has no derived ID")
	}
	if set.Storage != 4242 || set.Declared != derivedID || set.Return != 4242 {
		t.Errorf("List<int> TypeIDs = %+v, want storage/return 4242, declared %d", set, derivedID)
	}

	// Property: storage is the int64 pin, return is the joined
	// Property wire ID.
	set = reg.TypeIDs(ScalarType(dialect.BuiltinProperty))
	if set.Storage != pinOf(t, dialect.BuiltinInt64) || set.Return != 31337 {
		t.Errorf("Property TypeIDs = %+v, want storage int64 pin, return 31337", set)
	}

	// Bare entity: pin everywhere.
	set = reg.TypeIDs(GenericType(dialect.FamilyEntity, nil))
	if set.Storage != pinOf(t, dialect.BuiltinEntity) || set.Declared != set.Storage || set.Return != set.Storage {
		t.Errorf("entity TypeIDs = %+v, want pin %d everywhere", set, pinOf(t, dialect.BuiltinEntity))
	}

	// entity<View>: storage resolves to the component's own ID.
	view := byName("View")
	wantView := allocated(alloc.SpaceType, targetOf(view))
	set = reg.TypeIDs(GenericType(dialect.FamilyEntity, []TypeHandle{view}))
	if set.Storage != wantView {
		t.Errorf("entity<View> storage = %d, want component %d", set.Storage, wantView)
	}

	// Invalid handle: RetSub sentinel, fail-closed.
	set = reg.TypeIDs(TypeHandle{})
	if set.Storage != dialect.RetSub || !set.HasStorage || set.Return != dialect.RetSub || !set.HasReturn {
		t.Errorf("invalid TypeIDs = %+v, want RetSub storage/return", set)
	}
	if set.HasDeclared {
		t.Errorf("invalid Declared = %d, want absent", set.Declared)
	}
}

// TestTypeIDsEntityReturn pins the entity<T> return
// projection (Phase 8 C5, D2 identity join): with an editor
// snapshot, entity<Entity> carries the thisEntity receiver ID
// and entity<ProjectComp> an interned derived ID; without an
// editor the storage projection stands (V1 gates both on its
// editor tier). Fixtures use the matrix registry so builtin
// Entity is mirror-joined exactly as in production (the old
// fabricated-symbol fixture relied on the pre-D2 name switch).
func TestTypeIDsEntityReturn(t *testing.T) {
	regEd, _ := entityMatrixRegistry(t, true)
	al := alloc.New(dialect.IDFloor, nil)
	regEd.AttachAllocator(al)
	regEd.AllocateNamedSymbols(al)
	regEd.InternDerivedTypes(&CheckResult{})
	wantThis, ok := regEd.ReceiverReturnID(false)
	if !ok || wantThis == 0 {
		t.Fatalf("receiver thisEntity unavailable: %d,%v", wantThis, ok)
	}
	set := regEd.TypeIDs(entityOf(targetHandle(t, regEd, "Entity", OriginBuiltin)))
	if set.Return != wantThis {
		t.Errorf("entity<Entity> Return = %d, want receiver %d", set.Return, wantThis)
	}
	set = regEd.TypeIDs(entityOf(targetHandle(t, regEd, "Widget", OriginProject)))
	wantDerived := al.InternType("runtime:entity:project/A.fcc#Widget", alloc.DerivedEntity, nil)
	if set.Return != wantDerived {
		t.Errorf("entity<Widget> Return = %d, want derived %d", set.Return, wantDerived)
	}
	// entity<Graph>: same intern key via the derived path.
	if key, ok := regEd.ReturnClassKey(entityOf(targetHandle(t, regEd, "Lib", OriginProject))); !ok || key != "runtime:entity:project/G.fcg#Lib" {
		t.Errorf("entity<Graph> class = %q,%v, want runtime:entity:project/G.fcg#Lib", key, ok)
	}

	// Without editor: no derived return projection.
	regNo, _ := entityMatrixRegistry(t, false)
	alNo := alloc.New(dialect.IDFloor, nil)
	regNo.AttachAllocator(alNo)
	regNo.AllocateNamedSymbols(alNo)
	set = regNo.TypeIDs(entityOf(targetHandle(t, regNo, "Widget", OriginProject)))
	if set.Return == wantDerived || !set.HasReturn || set.Return != set.Storage {
		t.Errorf("no-editor entity<Widget> Return = %d, want storage fallback %d", set.Return, set.Storage)
	}
}
