package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/sema"
)

func aliasTestIndex() *sema.Registry {
	types := map[string]sema.TypeInfo{}
	for _, n := range []string{"int", "float", "string", "bool"} {
		types[n] = sema.TypeInfo{Name: n, Storage: n}
	}
	union := ast.TypeRef{
		Alternatives: []ast.TypeRef{{Name: "int"}, {Name: "float"}},
		AliasOp:      ast.AliasUnion,
	}
	return &sema.Registry{
		Types: types,
		Decls: map[string][]sema.DeclRef{
			"NumberLike": {{Kind: sema.DeclAlias, Name: "NumberLike", Type: union}},
		},
	}
}

// GRAMMAR §4.3: union alias accepts any listed alternative and rejects others.
func TestAliasUnionAssignable(t *testing.T) {
	ts := sema.NewTypeSystem(aliasTestIndex(), nil)
	dst := sema.TypeInfo{Name: "NumberLike"}
	for _, srcName := range []string{"int", "float"} {
		if !ts.Assignable(dst, sema.TypeInfo{Name: srcName, Storage: srcName}, sema.AssignLocal) {
			t.Fatalf("%s should be assignable to NumberLike", srcName)
		}
	}
	if ts.Assignable(dst, sema.TypeInfo{Name: "bool", Storage: "bool"}, sema.AssignLocal) {
		t.Fatal("bool must not be assignable to NumberLike")
	}
}

// Cyclic aliases must fail closed (non-member) and terminate (V1 aliases.go seen-set).
func TestAliasCycleFailsClosed(t *testing.T) {
	ix := aliasTestIndex()
	ix.Decls["A"] = []sema.DeclRef{{Kind: sema.DeclAlias, Name: "A", Type: ast.TypeRef{
		Alternatives: []ast.TypeRef{{Name: "B"}, {Name: "int"}}, AliasOp: ast.AliasUnion,
	}}}
	ix.Decls["B"] = []sema.DeclRef{{Kind: sema.DeclAlias, Name: "B", Type: ast.TypeRef{
		Alternatives: []ast.TypeRef{{Name: "A"}, {Name: "float"}}, AliasOp: ast.AliasUnion,
	}}}
	ts := sema.NewTypeSystem(ix, nil)
	if ts.Assignable(sema.TypeInfo{Name: "A"}, sema.TypeInfo{Name: "bool", Storage: "bool"}, sema.AssignLocal) {
		t.Fatal("bool must not be assignable through cyclic alias")
	}
	if !ts.Assignable(sema.TypeInfo{Name: "A"}, sema.TypeInfo{Name: "float", Storage: "float"}, sema.AssignLocal) {
		t.Fatal("float should be assignable through cyclic alias via B")
	}
	if !ts.Assignable(sema.TypeInfo{Name: "A"}, sema.TypeInfo{Name: "int", Storage: "int"}, sema.AssignLocal) {
		t.Fatal("int should be assignable through cyclic alias directly")
	}
}
