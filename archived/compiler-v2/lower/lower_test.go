package lower

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/ir"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
)

// bindForTest binds one parsed fixture through the sema pipeline (seed 100017).
func bindForTest(t testing.TB, bi *builtin.Index, name string, src []byte, f *ast.File) *sema.BoundFile {
	t.Helper()
	inputs := []sema.Input{{Path: name, Bytes: src}}
	ix, err := sema.BuildRegistry(bi, nil, nil, nil, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	bound, diags := sema.BindProject(ix, nil, inputs, []*ast.File{f}, 100017, nil)
	if len(diags) != 0 {
		t.Fatalf("bind: %+v", diags)
	}
	return bound[0]
}

func pinnedIndex(t *testing.T) *builtin.Index {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	p := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release", "BuiltinSymbol.json")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skip(err)
	}
	ix, err := builtin.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func TestLowerDeterministicSlotsSpanAndEnumWitness(t *testing.T) {
	bi := pinnedIndex(t)
	src := []byte(`graph G {
  Count int = 0
  func Run(flag bool) int {
    var x = Count + 1
    var s string = VFXType.Sphere
    var z bool = 1 as bool
    if flag {
      return x
    }
    return 0
  }
}
`)
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "G.fcg", src, f)
	var progs []*ir.Program
	for i := 0; i < 4; i++ { // determinism across repeated executions (1/2/4)
		p, ldiags := Lower(f, bf, "G.fcg", src)
		if len(ldiags) != 0 {
			t.Fatalf("lower: %+v", ldiags)
		}
		progs = append(progs, p)
		if len(p.Graphs) != 1 || len(p.Graphs[0].Funcs) != 1 {
			t.Fatalf("unexpected program shape: %+v", p)
		}
	}
	for i := 1; i < len(progs); i++ {
		a, b := progs[0].Graphs[0], progs[i].Graphs[0]
		if a.ID != b.ID || len(a.Fields) != len(b.Fields) || len(a.Funcs[0].Body) != len(b.Funcs[0].Body) ||
			a.Funcs[0].Params[0].Slot != b.Funcs[0].Params[0].Slot {
			t.Fatal("lowering is not deterministic")
		}
	}
	g := progs[0].Graphs[0]
	if !startsWith(g.Fields[0].Span, "./Assets/G.fcg:2:2") {
		t.Fatalf("span = %q", g.Fields[0].Span)
	}
	if g.Funcs[0].Params[0].Slot != 0 {
		t.Fatalf("param slot = %d want 0", g.Funcs[0].Params[0].Slot)
	}
	foundEnum, foundZero := false, false
	for _, ins := range g.Funcs[0].Body {
		ld, ok := ins.(*ir.LocalDeclInstr)
		if !ok || ld.Init == nil {
			continue
		}
		if ld.Name == "s" && ld.Init.Kind == ir.ValueEnum && ld.Init.Enum != nil && ld.Init.Enum.Value.Str == "UGC_T_34_LY_WS_VFX1" {
			foundEnum = true
		}
		if ld.Name == "z" && ld.Init.Kind == ir.ValueBool && !ld.Init.Bool {
			foundZero = true // E-021: literal cast to different carrier -> zero
		}
	}
	if !foundEnum || !foundZero {
		t.Fatalf("enum witness=%v cast-zero=%v", foundEnum, foundZero)
	}
}

// G5.2: hex literals decode fail-closed, compound assignment keeps its
// operator, and indexed reads use the typed CollectionRead payload.
func TestLowerLiteralsCompoundAndIndexed(t *testing.T) {
	bi := pinnedIndex(t)
	src := []byte(`graph G {
  func Run(xs List<int>) int {
    var h = 0xFF
    var b = 0b101
    var o = 0o17
    xs[0] += 7
    return h + b + o + xs[0]
  }
}
`)
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "G.fcg", src, f)
	prog, ldiags := Lower(f, bf, "G.fcg", src)
	if len(ldiags) != 0 {
		t.Fatalf("lower: %+v", ldiags)
	}
	body := prog.Graphs[0].Funcs[0].Body
	wantInts := map[string]int64{"h": 255, "b": 5, "o": 15}
	seen := map[string]int64{}
	indexed, compound := false, false
	for _, ins := range body {
		switch v := ins.(type) {
		case *ir.LocalDeclInstr:
			if v.Init != nil && v.Init.Kind == ir.ValueInt {
				seen[v.Name] = v.Init.Int
			}
		case *ir.IndexedAssignInstr:
			indexed = true
			compound = v.Op == ir.BinAdd
		}
	}
	for name, want := range wantInts {
		if seen[name] != want {
			t.Fatalf("literal %s = %d, want %d (all %v)", name, seen[name], want, seen)
		}
	}
	if !indexed || !compound {
		t.Fatalf("indexed compound lowered incorrectly: indexed=%v compound=%v", indexed, compound)
	}
}

func startsWith(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
