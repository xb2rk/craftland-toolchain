package emit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/emit"
	"craftland/compiler2/internal/parity"
	"craftland/compiler2/internal/testenv"
)

// V4.1 gate: header (.fccb) parity against the stock compiler on
// the declaration-shaped corpus fixtures. Graph blobs are not
// emitted yet (V4.2), so the comparison is restricted to assembly
// files; candidate files are keyed by the stock filename matched
// through each assembly's OriginalScriptPath.
var parityHeaderFixtures = []string{
	"modern_assembly",
	"declarationtypes",
	"declarationaliases",
	"tuplefields",
	"colorenum",
	"dualevents",
}

func TestParityAssemblyHeadersWithStock(t *testing.T) {
	compilerPath := testenv.StockCompiler(t)
	editorGen := testenv.RealEditorGen(t)
	for _, name := range parityHeaderFixtures {
		t.Run(name, func(t *testing.T) {
			assertAssemblyParity(t, name, compilerPath, editorGen)
		})
	}
}

func assertAssemblyParity(t *testing.T, fixture, compilerPath, editorGen string) {
	t.Helper()
	work := testenv.StageWorkspace(t, filepath.Join(testenv.CorpusRoot(t), fixture), editorGen)
	stockDir := testenv.RunStock(t, work, compilerPath)

	gen, files := testenv.LoadProject(t, work, compilerPath)
	res, err := bind.BindProject(gen, files, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		if strings.HasPrefix(d.Code, "assembly-") {
			t.Fatalf("bind assembly diagnostic %s %s: %s", d.Code, d.File, d.Message)
		}
		t.Logf("bind diagnostic (graph-level, V4.2 scope): %s %s: %s", d.Code, d.File, d.Message)
	}
	codec := gen.Codec

	// Stock .fccb files, indexed by script path; a filtered stock
	// dir holding only assemblies feeds the comparator.
	stockByScript := map[string]string{}
	filtered := t.TempDir()
	entries, err := os.ReadDir(stockDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".fccb") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stockDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		msg := codec.Decode(codec.UnwrapBlob(data), "Assembly")
		stockByScript[msg.Str(compwire.AssemblyFieldScriptPath)] = e.Name()
		if err := os.WriteFile(filepath.Join(filtered, e.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cand := map[string][]byte{}
	for _, asm := range res.Assemblies {
		msg, present, err := emit.Assembly(asm)
		if err != nil {
			t.Fatalf("emit assembly %s: %v", asm.Path, err)
		}
		if !present {
			continue
		}
		data, err := codec.Encode(msg)
		if err != nil {
			t.Fatalf("encode assembly %s: %v", asm.Path, err)
		}
		scriptPath := emit.DisplayPath(asm.Path)
		stockName, ok := stockByScript[scriptPath]
		if !ok {
			t.Fatalf("no stock assembly for %s (stock scripts: %v)", scriptPath, keysOf(stockByScript))
		}
		cand[stockName] = codec.WrapBlob(data)
	}

	rep, err := parity.Compare(parity.Request{StockDir: filtered, Candidate: cand, Codec: codec})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Equal() {
		t.Fatalf("assembly parity failed:\n%s\nmissing=%v extra=%v", rep.Summary(), rep.Missing, rep.Extra)
	}
}

func keysOf(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
