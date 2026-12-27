package assembly_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"craftland/compiler-v2/assembly"
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/builtin"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/wire"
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

func setup(t *testing.T) (*dialect.Lookup, *builtin.Index, string) {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	fx := filepath.Join(home, "AppData", "Local", "Temp", "opencode", "stock-fixtures")
	b, err := os.ReadFile(filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release", "BuiltinSymbol.json"))
	if err != nil {
		t.Skip(err)
	}
	bi, err := builtin.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return lk, bi, filepath.Join(root, "compiler", "testdata", "fixtures", "mini", "Assets") + "|" + fx
}

func TestManifestMatchesStockMini(t *testing.T) {
	lk, _, paths := setup(t)
	parts := strings.Split(paths, "|")
	wantBytes, err := os.ReadFile(filepath.Join(parts[1], "mini.stock.ScriptManifest.json"))
	if err != nil {
		t.Skip(err)
	}
	var want emit.Manifest
	if err := json.Unmarshal(wantBytes, &want); err != nil {
		t.Fatal(err)
	}
	prefix := lk.ABI().GraphIDPrefixHex
	blobID := func(p string) string { return emit.GraphIDFromPath(p, prefix) }
	gotBytes, err := emit.BuildManifestFull(emit.ManifestInput{
		Graphs: []string{"./Assets/Lib.fcg", "./Assets/Main.fcg", "./Assets/Uses.fcg"},
		Rows: map[string]emit.DepRow{
			"./Assets/Main.fcg": {Scripts: []string{blobID("./Assets/Lib.fcg"), blobID("./Assets/Lib.fcg"), blobID("./Assets/Lib.fcg")}},
			"./Assets/Uses.fcg": {Scripts: []string{
				blobID("./Assets/Comp.fcc"), blobID("./Assets/Alias.fcc"),
				blobID("./Assets/Comp.fcc"), blobID("./Assets/Alias.fcc"),
				blobID("./Assets/Comp.fcc"), blobID("./Assets/Alias.fcc"),
			}},
		},
		Modules:   []string{"StdLibrary"},
		PrefixHex: prefix,
	})
	if err != nil {
		t.Fatal(err)
	}
	var got emit.Manifest
	if err := json.Unmarshal(gotBytes, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.GraphID2Path) != 3 || got.GraphID2Path[emit.GraphIDFromPath("./Assets/Lib.fcg", prefix)] != "./Assets/Lib.fcg" {
		t.Fatalf("GraphID2Path mismatch: %+v", got.GraphID2Path)
	}
	if len(got.ModuleDepend) != 1 || got.ModuleDepend[0] != "StdLibrary" {
		t.Fatalf("ModuleDepend mismatch: %+v", got.ModuleDepend)
	}
	for path, sd := range want.ScriptDepend {
		gsd, ok := got.ScriptDepend[path]
		if !ok || len(gsd.Scripts) != len(sd.Scripts) {
			t.Fatalf("ScriptDepend[%s] mismatch", path)
		}
		for i := range sd.Scripts {
			if gsd.Scripts[i] != sd.Scripts[i] {
				t.Fatalf("ScriptDepend[%s].Scripts[%d] = %q want %q", path, i, gsd.Scripts[i], sd.Scripts[i])
			}
		}
	}
}

func TestEmitAssemblyContract(t *testing.T) {
	lk, bi, paths := setup(t)
	assets := strings.Split(paths, "|")[0]
	for _, tc := range []struct {
		name  string
		types int
		props int
		comps int
	}{
		{"Alias.fcc", 1, 0, 0},
		{"Comp.fcc", 1, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(assets, tc.name))
			if err != nil {
				t.Fatal(err)
			}
			f, diags := parser.Parse(src, 1)
			if len(diags) != 0 {
				t.Fatal(diags)
			}
			bf := bindForTest(t, bi, tc.name, src, f)
			display := "./Assets/" + tc.name
			name, blob, diags := assembly.EmitAssembly(f, bf, lk, display)
			if len(diags) != 0 {
				t.Fatal(diags)
			}
			if name != emit.GraphIDFromPath(display, lk.ABI().GraphIDPrefixHex)+".fccb" {
				t.Fatalf("name=%q", name)
			}
			inner, err := wire.UnwrapBlob(blob, lk.ABI().GraphEnvelopeNo)
			if err != nil {
				t.Fatal(err)
			}
			fields, err := wire.Decode(inner)
			if err != nil {
				t.Fatal(err)
			}
			var gotPath string
			var ttFields []wire.RawField
			for _, f := range fields {
				if uint32(f.No) == 5 {
					gotPath = string(f.Bytes)
				}
				if uint32(f.No) == 1 {
					ttFields, _ = wire.Decode(f.Bytes)
				}
			}
			if gotPath != display {
				t.Fatalf("display path = %q want %q", gotPath, display)
			}
			counts := map[uint32]int{}
			for _, f := range ttFields {
				counts[uint32(f.No)]++
			}
			if counts[1] != tc.types || counts[2] != tc.props || counts[3] != tc.comps {
				t.Fatalf("TypeTree counts=%+v want types=%d props=%d comps=%d", counts, tc.types, tc.props, tc.comps)
			}
		})
	}
}
