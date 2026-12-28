package parity_test

import (
	"strings"
	"testing"

	"craftland/compiler-v3/internal/parity"
	"craftland/compiler-v3/internal/wire"
)

func varDef(name string, typeID uint64) *wire.Msg {
	return wire.NewMsg(map[int][]any{
		wire.VarDefFieldID:     wire.S1("pos/" + name),
		wire.VarDefFieldName:   wire.S1(name),
		wire.VarDefFieldTypeID: wire.V64(typeID),
	})
}

func graph(name string, vars []*wire.Msg) *wire.Msg {
	return wire.NewMsg(map[int][]any{
		wire.GraphFieldID:        wire.S1("id/" + name),
		wire.GraphFieldName:      wire.S1(name),
		wire.GraphFieldVariables: wire.MsgsToAny(vars),
	})
}

func TestEqualIdenticalAndScalarDiff(t *testing.T) {
	a := graph("G", []*wire.Msg{varDef("x", 3)})
	b := graph("G", []*wire.Msg{varDef("x", 3)})
	if !parity.Equal(a, b, "Graph") {
		t.Fatal("identical graphs must be equal")
	}
	c := graph("Other", []*wire.Msg{varDef("x", 3)})
	if parity.Equal(a, c, "Graph") {
		t.Fatal("different graph name must differ")
	}
	if d := parity.Diff(a, c, "Graph"); d == "" {
		t.Fatal("diff must describe the mismatch")
	}
	if d := parity.Diff(a, b, "Graph"); d != "" {
		t.Fatalf("equal graphs must have empty diff, got %q", d)
	}
}

func TestListPermutationEqual(t *testing.T) {
	a := graph("G", []*wire.Msg{varDef("x", 3), varDef("y", 4)})
	b := graph("G", []*wire.Msg{varDef("y", 4), varDef("x", 3)})
	if !parity.Equal(a, b, "Graph") {
		t.Fatal("variable order permutation must be equal (unordered collection)")
	}
}

func caller(name string, retType uint64) *wire.Msg {
	return wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName:       wire.S1(name),
		wire.FuncCallerFieldType:       wire.V64(1011),
		wire.FuncCallerFieldReturnType: wire.V64(retType),
	})
}

func TestAlphaRenamingIDs(t *testing.T) {
	// Same topology, different concrete type IDs: alpha-equivalent.
	a := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 111), caller("G", 111)}),
	})
	b := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 999), caller("G", 999)}),
	})
	if !parity.Equal(a, b, "Graph") {
		t.Fatal("consistent ID renaming must be equal")
	}
	// Different topology: second caller has a distinct type.
	c := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 999), caller("G", 888)}),
	})
	if parity.Equal(a, c, "Graph") {
		t.Fatal("different ID topology must differ")
	}
}

func TestPackedIDs(t *testing.T) {
	mk := func(bases []uint64) *wire.Msg {
		return wire.NewMsg(map[int][]any{
			wire.UgcTypeFieldDeclare:     wire.V64(1),
			wire.UgcTypeFieldBaseTypeIDs: {bases},
			wire.UgcTypeFieldID:          wire.V64(555),
			wire.UgcTypeFieldName:        wire.S1("T"),
		})
	}
	if !parity.Equal(mk([]uint64{111, 222}), mk([]uint64{999, 888}), "UgcType") {
		t.Fatal("packed ID renaming must be equal")
	}
	if parity.Equal(mk([]uint64{111, 111}), mk([]uint64{999, 888}), "UgcType") {
		t.Fatal("packed topology difference must differ")
	}
}

func TestUnknownFieldDiffers(t *testing.T) {
	a := graph("G", nil)
	a.U = []wire.RawField{{Num: 99, Wire: 0, Var: 7}}
	b := graph("G", nil)
	b.U = []wire.RawField{{Num: 99, Wire: 0, Var: 8}}
	if parity.Equal(a, b, "Graph") {
		t.Fatal("unknown field difference must differ")
	}
}

func TestDiffPath(t *testing.T) {
	a := graph("G", []*wire.Msg{varDef("x", 3)})
	b := graph("G", []*wire.Msg{varDef("x", 3)})
	if p := parity.DiffPath(a, b, "Graph"); p != "" {
		t.Fatalf("equal graphs diff path=%q, want empty", p)
	}
	c := graph("G", []*wire.Msg{varDef("x", 3)})
	c.V[wire.GraphFieldName] = wire.S1("Other")
	if p := parity.DiffPath(a, c, "Graph"); p == "" || !strings.Contains(p, "Name") {
		t.Fatalf("name diff path=%q, want containing Name", p)
	}
	ga := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 111)}),
	})
	gb := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 222)}),
	})
	// Distinct concrete IDs but same topology: labels both become #0.
	if p := parity.DiffPath(ga, gb, "Graph"); p != "" {
		t.Fatalf("alpha-equivalent callers diff path=%q, want empty", p)
	}
	gc := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 111), caller("G", 222)}),
	})
	gd := wire.NewMsg(map[int][]any{
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{caller("F", 111), caller("G", 111)}),
	})
	p := parity.DiffPath(gc, gd, "Graph")
	if p == "" || !strings.Contains(p, "ReturnType") {
		t.Fatalf("topology diff path=%q, want containing ReturnType", p)
	}
}

func TestCompareBlobs(t *testing.T) {
	a := wire.WrapBlob(wire.EncodeMsg(graph("G", []*wire.Msg{varDef("x", 3)}), "Graph"))
	b := wire.WrapBlob(wire.EncodeMsg(graph("G", []*wire.Msg{varDef("x", 3)}), "Graph"))
	eq, diff := parity.CompareBlobs(a, b, "Graph")
	if !eq || diff != "" {
		t.Fatalf("identical blobs: eq=%v diff=%q", eq, diff)
	}
	c := wire.WrapBlob(wire.EncodeMsg(graph("H", nil), "Graph"))
	eq, diff = parity.CompareBlobs(a, c, "Graph")
	if eq || diff == "" {
		t.Fatalf("different blobs: eq=%v diff=%q", eq, diff)
	}
}
