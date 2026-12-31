package assembly_test

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/wire"
)

// genericDecl builds one assembly carrying a single generic
// declaration (declare=16) in its TypeTree TypeMap.
func genericDecl(id, family, t0, t1 uint64, hasT1 bool) emit.EmittedAssembly {
	asm := wire.NewMsg(wire.MsgAssembly)
	tree := wire.NewMsg(wire.MsgTypeTree)
	u := wire.NewMsg(wire.MsgUgcType)
	u.Set(wire.UgcType_Declare, wire.VarintValue(dialect.AssemblyGenericDeclare))
	u.Set(wire.UgcType_ID, wire.VarintValue(id))
	u.Set(wire.UgcType_GenericsID, wire.VarintValue(family))
	if t0 != 0 {
		u.Set(wire.UgcType_T0ID, wire.VarintValue(t0))
	}
	if hasT1 {
		u.Set(wire.UgcType_T1ID, wire.VarintValue(t1))
	}
	tree.Add(wire.TypeTree_TypeMap, wire.MessageValue{Msg: u})
	asm.Set(wire.Assembly_CustomTypeMap, wire.MessageValue{Msg: tree})
	return emit.EmittedAssembly{Path: "Assets/Types.fcc", Msg: asm}
}

func bindGenerics(t *testing.T, text map[dialect.ID]string, asms ...emit.EmittedAssembly) (map[dialect.ID]string, bool) {
	t.Helper()
	out, bag := assembly.BindAssemblyGenerics(asms, text)
	return out, bag != nil && bag.HasErrors()
}

// TestBindAssemblyGenericsBinds pins the V1 tuple_assembly_test
// behavior translated to the pure API: a List<int> declaration
// binds to its canonical name; erased families bind always.
func TestBindAssemblyGenericsBinds(t *testing.T) {
	text := map[dialect.ID]string{3: "int", 7: "float"}
	out, failed := bindGenerics(t, text,
		genericDecl(500001, dialect.AssemblyFamilyList, 3, 0, false),
		genericDecl(500002, dialect.AssemblyFamilyMap, 3, 7, true),
		// Nested: List<List<int>> via the first declaration.
		genericDecl(500003, dialect.AssemblyFamilyList, 500001, 0, false),
	)
	if failed {
		t.Fatal("valid generic declarations must bind")
	}
	if out[500001] != "List<int>" {
		t.Errorf("500001 = %q, want List<int>", out[500001])
	}
	if out[500002] != "Map<int,float>" {
		t.Errorf("500002 = %q, want Map<int,float>", out[500002])
	}
	if out[500003] != "List<List<int>>" {
		t.Errorf("500003 = %q, want List<List<int>>", out[500003])
	}
	if out[dialect.ID(dialect.AssemblyFamilyList)] != "List<object>" {
		t.Errorf("erased List = %q, want List<object>", out[dialect.ID(dialect.AssemblyFamilyList)])
	}
	if out[dialect.ID(dialect.AssemblyFamilyMap)] != "Map<object,object>" {
		t.Errorf("erased Map = %q, want Map<object,object>", out[dialect.ID(dialect.AssemblyFamilyMap)])
	}
}

// TestBindAssemblyGenericsAcceptsDuplicatesAndBareErased pins
// the accepting branches V1 leaves implicit: the same
// declaration arriving twice (identical encoding) is one
// declaration, and a bare erased-family row (family tag only,
// no argument fields) is the valid stock shape.
func TestBindAssemblyGenericsAcceptsDuplicatesAndBareErased(t *testing.T) {
	text := map[dialect.ID]string{3: "int"}
	out, failed := bindGenerics(t, text,
		genericDecl(500001, dialect.AssemblyFamilyList, 3, 0, false),
		genericDecl(500001, dialect.AssemblyFamilyList, 3, 0, false),
		genericDecl(dialect.AssemblyFamilyList, dialect.AssemblyFamilyList, 0, 0, false),
		genericDecl(dialect.AssemblyFamilyMap, dialect.AssemblyFamilyMap, 0, 0, false),
	)
	if failed {
		t.Fatal("identical duplicates and bare erased rows must bind")
	}
	if out[500001] != "List<int>" {
		t.Errorf("500001 = %q, want List<int>", out[500001])
	}
}

// TestBindAssemblyGenericsRejects pins every fail-closed branch
// of the V1 binder: conflicting declarations, cycles, invalid
// erased declarations, List with a second arg, unknown family,
// and undeclared generic arguments.
func TestBindAssemblyGenericsRejects(t *testing.T) {
	text := func() map[dialect.ID]string { return map[dialect.ID]string{3: "int"} }
	cases := map[string][]emit.EmittedAssembly{
		"conflicting declaration": {
			genericDecl(500001, dialect.AssemblyFamilyList, 3, 0, false),
			genericDecl(500001, dialect.AssemblyFamilyList, 7, 0, false),
		},
		"cyclic generic": {
			genericDecl(500001, dialect.AssemblyFamilyList, 500002, 0, false),
			genericDecl(500002, dialect.AssemblyFamilyList, 500001, 0, false),
		},
		"self cycle": {
			genericDecl(500001, dialect.AssemblyFamilyList, 500001, 0, false),
		},
		"invalid erased": {
			genericDecl(dialect.AssemblyFamilyList, dialect.AssemblyFamilyList, 3, 0, false),
		},
		"list second arg": {
			genericDecl(500001, dialect.AssemblyFamilyList, 3, 3, true),
		},
		"unknown family": {
			genericDecl(500001, 99, 3, 0, false),
		},
		"undeclared argument": {
			genericDecl(500001, dialect.AssemblyFamilyList, 400001, 0, false),
		},
		"map second arg undeclared": {
			genericDecl(500001, dialect.AssemblyFamilyMap, 3, 400001, true),
		},
	}
	for name, asms := range cases {
		if _, failed := bindGenerics(t, text(), asms...); !failed {
			t.Errorf("%s: must fail closed", name)
		}
	}
}

// TestBindAssemblyGenericsAcceptsFuncDerivedArgument pins
// stock behavior for func-type generic arguments (probe
// 2026-12-30, Map<func(int) int, int>): the func derived ID
// carries no declare-16 entry; it resolves through the
// caller-supplied derived-name table (session merges the
// allocator's func derived keys), so the outer Map binds.
func TestBindAssemblyGenericsAcceptsFuncDerivedArgument(t *testing.T) {
	text := map[dialect.ID]string{
		3:      "int",
		400001: "runtime:func:{...}",
	}
	out, failed := bindGenerics(t, text,
		genericDecl(500001, dialect.AssemblyFamilyMap, 400001, 3, true),
	)
	if failed {
		t.Fatal("Map<func,int> with a named func derived argument must bind")
	}
	if out[500001] == "" {
		t.Error("500001 must bind to a canonical name")
	}
	if _, failed := bindGenerics(t, map[dialect.ID]string{3: "int"},
		genericDecl(500001, dialect.AssemblyFamilyMap, 400001, 3, true)); !failed {
		t.Error("unnamed func derived argument must still fail closed")
	}
}
