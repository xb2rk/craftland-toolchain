package emit_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/ir"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/wire"
)

func fixtureRoot(t testing.TB) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// TestStockParityMiniLib gates byte identity against the captured stock output
// for mini/Assets/Lib.fcg (F-M4B-002, seed 100017 from EditorGen UIDSeed).
func TestStockParityMiniLib(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	want, err := os.ReadFile(filepath.Join(home, "AppData", "Local", "Temp", "opencode", "stock-fixtures", "mini.stock.Lib.fcg.bin"))
	if err != nil {
		t.Skipf("captured stock fixture unavailable: %v", err)
	}
	lk, bi := testSetup(t)
	root := fixtureRoot(t)
	src, err := os.ReadFile(filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets", "Lib.fcg"))
	if err != nil {
		t.Fatal(err)
	}
	f, diags := parser.Parse(src, 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	bf := bindForTest(t, bi, "Lib.fcg", src, f)
	prog, diags := lower.Lower(f, bf, "Lib.fcg", src)
	if len(diags) != 0 {
		t.Fatalf("lower: %+v", diags)
	}
	got, diags := emit.Emit(prog, lk)
	if len(diags) != 0 {
		t.Fatalf("emit: %+v", diags)
	}
	if !bytes.Equal(got, want) {
		_ = os.WriteFile(filepath.Join(home, "AppData", "Local", "Temp", "opencode", "phase33-got.bin"), got, 0o644)
		wantInner, _ := wire.UnwrapBlob(want, lk.ABI().GraphEnvelopeNo)
		gotInner, _ := wire.UnwrapBlob(got, lk.ABI().GraphEnvelopeNo)
		wf, _ := wire.Decode(wantInner)
		gf, _ := wire.Decode(gotInner)
		t.Fatalf("byte parity mismatch: want=%d got=%d\nwant=%s\ngot=%s\nwant fields=%d got fields=%d",
			len(want), len(got), fmtFields(wf), fmtFields(gf), len(wf), len(gf))
	}
}

// TestStockParityMiniAll gates byte identity on all three stock graphs from the
// mini fixture (Lib, Main, Uses) — F-M4B-002/003/006. Cross-graph call targets
// and header aliases are supplied from the same pinned snapshot.
func TestStockParityMiniAll(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	lk, bi := testSetup(t)
	root := fixtureRoot(t)
	dir := filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets")
	fxDir := filepath.Join(home, "AppData", "Local", "Temp", "opencode", "stock-fixtures")
	callIndex := lower.CallIndex{"Lib": {
		GraphID:     emit.GraphIDFromPath("./Assets/Lib.fcg", lk.ABI().GraphIDPrefixHex),
		FuncSpans:   map[string]string{"GetCount": "./Assets/Lib.fcg:6:7", "SetCount": "./Assets/Lib.fcg:10:7"},
		ReturnTypes: map[string]ir.TypeID{"GetCount": ir.TypeID(bi.TypesByName["int"])},
	}}
	for _, name := range []string{"Lib", "Main", "Uses"} {
		t.Run(name, func(t *testing.T) {
			want, err := os.ReadFile(filepath.Join(fxDir, "mini.stock."+name+".fcg.bin"))
			if err != nil {
				t.Skip(err)
			}
			src, err := os.ReadFile(filepath.Join(dir, name+".fcg"))
			if err != nil {
				t.Fatal(err)
			}
			f, diags := parser.Parse(src, 1)
			if len(diags) != 0 {
				t.Fatalf("parse: %+v", diags)
			}
			var bf *sema.BoundFile
			if name == "Uses" {
				aliasSrc, err := os.ReadFile(filepath.Join(dir, "Alias.fcc"))
				if err != nil {
					t.Fatal(err)
				}
				af, diags := parser.Parse(aliasSrc, 1)
				if len(diags) != 0 {
					t.Fatal(diags)
				}
				compSrc, err := os.ReadFile(filepath.Join(dir, "Comp.fcc"))
				if err != nil {
					t.Fatal(err)
				}
				cf, diags := parser.Parse(compSrc, 1)
				if len(diags) != 0 {
					t.Fatal(diags)
				}
				inputs := []sema.Input{
					{Path: "Alias.fcc", Bytes: aliasSrc},
					{Path: "Comp.fcc", Bytes: compSrc},
					{Path: "Uses.fcg", Bytes: src},
				}
				fixed := map[string]uint64{"Widget": 100531}
				ix, err := sema.BuildRegistry(bi, nil, nil, nil, inputs, fixed)
				if err != nil {
					t.Fatal(err)
				}
				bound, diags := sema.BindProject(ix, nil, inputs, []*ast.File{af, cf, f}, 100017, fixed)
				if len(diags) != 0 {
					t.Fatalf("bind: %+v", diags)
				}
				bf = bound[2]
			} else {
				bf = bindForTest(t, bi, name+".fcg", src, f)
			}
			prog, diags := lower.LowerWithIndex(f, bf, name+".fcg", src, callIndex, lk, false)
			if len(diags) != 0 {
				t.Fatalf("lower: %+v", diags)
			}
			got, diags := emit.Emit(prog, lk)
			if len(diags) != 0 {
				t.Fatalf("emit: %+v", diags)
			}
			if !bytes.Equal(want, got) {
				_ = os.WriteFile(filepath.Join(fxDir, "got-"+name+".bin"), got, 0o644)
				wi, _ := wire.UnwrapBlob(want, lk.ABI().GraphEnvelopeNo)
				gi, _ := wire.UnwrapBlob(got, lk.ABI().GraphEnvelopeNo)
				wf, _ := wire.Decode(wi)
				gf, _ := wire.Decode(gi)
				t.Fatalf("byte parity mismatch %s: want=%d got=%d\nwant=%s\ngot=%s", name, len(want), len(got), fmtFields(wf), fmtFields(gf))
			}
		})
	}
}

func fmtFields(fs []wire.RawField) string {
	var b bytes.Buffer
	for _, f := range fs {
		s := string(f.Bytes)
		if len(s) > 90 {
			s = s[:90] + "..."
		}
		fmt.Fprintf(&b, " [%d:%d %q]", f.No, f.Wire, s)
	}
	return b.String()
}
