package sema_test

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/sema"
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
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	al := alloc.New(uint64(dialect.IDFloor), nil)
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

	allocated := func(space alloc.Space, sym sema.SymbolID) dialect.ID {
		t.Helper()
		id, ok := al.IDFor(space, sym.String())
		if !ok {
			t.Fatalf("%s has no allocated ID", sym)
		}
		return id
	}
	targetOf := func(h sema.TypeHandle) sema.SymbolID {
		t.Helper()
		p, ok := h.Payload.(*sema.NamedTypePayload)
		if !ok {
			t.Fatalf("handle payload %T is not named", h.Payload)
		}
		return p.Target
	}

	// Scalar: pin everywhere.
	set := reg.TypeIDs(sema.ScalarType(dialect.BuiltinInt), al)
	if set.Storage != pinOf(t, dialect.BuiltinInt) || set.Declared != set.Storage || set.Return != set.Storage ||
		!set.HasStorage || !set.HasDeclared || !set.HasReturn {
		t.Errorf("int TypeIDs = %+v, want all pin %d", set, pinOf(t, dialect.BuiltinInt))
	}

	// Project named type: allocated ID everywhere.
	animal := byName("Animal")
	wantAnimal := allocated(alloc.SpaceType, targetOf(animal))
	set = reg.TypeIDs(animal, al)
	if set.Storage != wantAnimal || set.Declared != wantAnimal || set.Return != wantAnimal {
		t.Errorf("Animal TypeIDs = %+v, want allocated %d everywhere", set, wantAnimal)
	}

	// Project enum (element string): storage is the string
	// pin, declared/return are the allocated enum ID.
	mood := byName("Mood")
	wantMood := allocated(alloc.SpaceType, targetOf(mood))
	set = reg.TypeIDs(mood, al)
	if set.Storage != pinOf(t, dialect.BuiltinString) || set.Declared != wantMood || set.Return != wantMood {
		t.Errorf("Mood TypeIDs = %+v, want storage string pin, declared/return %d", set, wantMood)
	}

	// Stock enum (element int): storage is the int pin even
	// though a wire ID was joined; return takes the wire ID.
	set = reg.TypeIDs(byName("BuiltinEnum"), al)
	if set.Storage != pinOf(t, dialect.BuiltinInt) || set.Return != 888 {
		t.Errorf("BuiltinEnum TypeIDs = %+v, want storage int pin, return 888", set)
	}
	if set.HasDeclared {
		t.Errorf("BuiltinEnum Declared = %d, want absent (no allocation)", set.Declared)
	}

	// Stock define over object: wire join beats the scalar
	// carrier fallback (mirror branch precedes it, as in emit).
	set = reg.TypeIDs(byName("BuiltinBase"), al)
	if set.Storage != 777 || set.Return != 777 {
		t.Errorf("BuiltinBase TypeIDs = %+v, want wire 777 storage/return", set)
	}

	// Tuple: storage erased to the mirror List<object>, declared
	// is the allocated tuple ID.
	pair := byName("Pair")
	wantPair := allocated(alloc.SpaceType, targetOf(pair))
	set = reg.TypeIDs(pair, al)
	if set.Storage != 4242 || set.Declared != wantPair {
		t.Errorf("Pair TypeIDs = %+v, want erased 4242 storage, declared %d", set, wantPair)
	}

	// List<int>: storage erased; declared is the interned
	// derived ID; return follows storage.
	set = reg.TypeIDs(sema.ListType(sema.ScalarType(dialect.BuiltinInt)), al)
	derivedID, ok := reg.DerivedTypeID(sema.ListType(sema.ScalarType(dialect.BuiltinInt)), al)
	if !ok {
		t.Fatal("List<int> has no derived ID")
	}
	if set.Storage != 4242 || set.Declared != derivedID || set.Return != 4242 {
		t.Errorf("List<int> TypeIDs = %+v, want storage/return 4242, declared %d", set, derivedID)
	}

	// Property: storage is the int64 pin, return is the joined
	// Property wire ID.
	set = reg.TypeIDs(sema.ScalarType(dialect.BuiltinProperty), al)
	if set.Storage != pinOf(t, dialect.BuiltinInt64) || set.Return != 31337 {
		t.Errorf("Property TypeIDs = %+v, want storage int64 pin, return 31337", set)
	}

	// Bare entity: pin everywhere.
	set = reg.TypeIDs(sema.GenericType(dialect.FamilyEntity, nil), al)
	if set.Storage != pinOf(t, dialect.BuiltinEntity) || set.Declared != set.Storage || set.Return != set.Storage {
		t.Errorf("entity TypeIDs = %+v, want pin %d everywhere", set, pinOf(t, dialect.BuiltinEntity))
	}

	// entity<View>: storage resolves to the component's own ID.
	view := byName("View")
	wantView := allocated(alloc.SpaceType, targetOf(view))
	set = reg.TypeIDs(sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{view}), al)
	if set.Storage != wantView {
		t.Errorf("entity<View> storage = %d, want component %d", set.Storage, wantView)
	}

	// Invalid handle: RetSub sentinel, fail-closed.
	set = reg.TypeIDs(sema.TypeHandle{}, al)
	if set.Storage != dialect.RetSub || !set.HasStorage || set.Return != dialect.RetSub || !set.HasReturn {
		t.Errorf("invalid TypeIDs = %+v, want RetSub storage/return", set)
	}
	if set.HasDeclared {
		t.Errorf("invalid Declared = %d, want absent", set.Declared)
	}
}

// TestTypeIDsEntityReturn pins the entity<T> return
// projection (Phase 8 C5): with an editor snapshot,
// entity<Entity> carries the thisEntity receiver ID and
// entity<ProjectComp> an interned derived ID; without an
// editor the storage projection stands (V1 gates both on
// its editor tier).
func TestTypeIDsEntityReturn(t *testing.T) {
	comp := func(origin sema.Origin, mod, name string) sema.TypeHandle {
		return sema.TypeHandle{Class: sema.TypeNamed, Payload: &sema.NamedTypePayload{
			Target: sema.SymbolID{Origin: origin, Module: mod, Kind: sema.KindComponent, Name: name},
		}}
	}

	regEd := sema.Build(nil, nil, nil, &toolchain.EditorSnapshot{})
	al := alloc.New(uint64(dialect.IDFloor), nil)
	regEd.InternDerivedTypes(&sema.CheckResult{}, al)
	wantThis, ok := regEd.ReceiverReturnID(false, al)
	if !ok || wantThis == 0 {
		t.Fatalf("receiver thisEntity unavailable: %d,%v", wantThis, ok)
	}
	set := regEd.TypeIDs(sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{
		comp(sema.OriginBuiltin, "Builtin.fcc", "Entity"),
	}), al)
	if set.Return != wantThis {
		t.Errorf("entity<Entity> Return = %d, want receiver %d", set.Return, wantThis)
	}
	set = regEd.TypeIDs(sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{
		comp(sema.OriginProject, "project/Player.fcg", "Player"),
	}), al)
	wantDerived := al.InternType("runtime:entity:project/Player.fcg#Player", alloc.DerivedEntity, nil)
	if set.Return != wantDerived {
		t.Errorf("entity<Player> Return = %d, want derived %d", set.Return, wantDerived)
	}
	// entity<Graph>: same intern key via the derived path.
	graphH := sema.TypeHandle{Class: sema.TypeNamed, Payload: &sema.NamedTypePayload{
		Target: sema.SymbolID{Origin: sema.OriginProject, Module: "project/Lib.fcg", Kind: sema.KindGraph, Name: "Lib"},
	}}
	if key, ok := regEd.ReturnClassKey(sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{graphH})); !ok || key != "runtime:entity:project/Lib.fcg#Lib" {
		t.Errorf("entity<Graph> class = %q,%v, want runtime:entity:project/Lib.fcg#Lib", key, ok)
	}

	// Without editor: no derived return projection.
	regNo := sema.Build(nil, nil, nil, nil)
	alNo := alloc.New(uint64(dialect.IDFloor), nil)
	set = regNo.TypeIDs(sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{
		comp(sema.OriginProject, "project/Player.fcg", "Player"),
	}), alNo)
	if set.Return == wantDerived {
		t.Errorf("no-editor entity<Player> Return = %d, want storage fallback", set.Return)
	}
}
