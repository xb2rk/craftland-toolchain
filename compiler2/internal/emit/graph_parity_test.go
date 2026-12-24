package emit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/emit"
	"craftland/compiler2/internal/parity"
	"craftland/compiler2/internal/testenv"
	"craftland/compiler2/internal/toolchain"
)

// Graph parity gate against the stock compiler. V4.2: mini
// (cross-graph calls/fields) + collections (index, compound,
// postfix). V4.3 adds control (if/while/for/start/wait, property
// writes, events) + outargs. Redo-R2 adds links/instances/
// editorresources (graph-field addressing; manifest still
// excluded until R3). bodyir remains excluded until R4.
var graphParityFixtures = []struct {
	name string
	root func(t *testing.T) string
}{
	{"mini", func(t *testing.T) string { return testenv.FixtureRoot(t, "mini") }},
	{"collections", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "collections") }},
	{"control", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "control") }},
	{"outargs", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "outargs") }},
	{"links", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "links") }},
	{"instances", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "instances") }},
	{"editorresources", func(t *testing.T) string { return filepath.Join(testenv.CorpusRoot(t), "editorresources") }},
}

func TestParityGraphsWithStock(t *testing.T) {
	compilerPath := testenv.StockCompiler(t)
	editorGen := testenv.RealEditorGen(t)
	for _, fx := range graphParityFixtures {
		t.Run(fx.name, func(t *testing.T) {
			assertBundleParity(t, fx.name, fx.root(t), compilerPath, editorGen)
		})
	}
}

func emitInput(gen *toolchain.Generation, a *alloc.Allocator) emit.Input {
	derived := map[string]uint64{}
	if a != nil {
		for key, dt := range a.DerivedTable() {
			derived[key] = dt.ID
		}
	}
	return emit.Input{
		Opcodes:      gen.Descriptor.Opcodes,
		BinaryOps:    binaryOpsFrom(gen),
		Intrinsics:   gen.Descriptor.Intrinsics,
		CarrierPins:  gen.Descriptor.CarrierPins,
		GenericsTags: gen.Descriptor.GenericsTags,
		LibraryAPIs:  gen.Mirror.APIsByFile,
		DerivedIDs:   derived,
	}
}

func assertBundleParity(t *testing.T, fixture, root, compilerPath, editorGen string) {
	t.Helper()
	work := testenv.StageWorkspace(t, root, editorGen)
	stockDir := testenv.RunStock(t, work, compilerPath)

	gen, files := testenv.LoadProject(t, work, compilerPath)
	res, err := bind.BindProject(gen, files, 4)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		t.Logf("bind diagnostic: %s %s: %s", d.Code, d.File, d.Message)
	}
	codec := gen.Codec
	in := emitInput(gen, res.Alloc)

	// Index stock outputs: assemblies by script path, graphs by
	// graph name.
	entries, err := os.ReadDir(stockDir)
	if err != nil {
		t.Fatal(err)
	}
	stockAsmByScript := map[string]string{}
	stockGraphByName := map[string]string{}
	for _, en := range entries {
		if en.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stockDir, en.Name()))
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasSuffix(en.Name(), ".fccb"):
			msg := codec.Decode(codec.UnwrapBlob(data), "Assembly")
			stockAsmByScript[msg.Str(compwire.AssemblyFieldScriptPath)] = en.Name()
		case en.Name() != "ScriptManifest.json":
			msg := codec.Decode(codec.UnwrapBlob(data), "Graph")
			stockGraphByName[msg.Str(compwire.GraphFieldName)] = en.Name()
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
		stockName, ok := stockAsmByScript[emit.DisplayPath(asm.Path)]
		if !ok {
			t.Fatalf("no stock assembly for %s", asm.Path)
		}
		cand[stockName] = codec.WrapBlob(data)
	}
	for _, gf := range res.Graphs {
		msg, err := emit.Graph(in, gf)
		if err != nil {
			t.Fatalf("emit graph %s: %v", gf.Path, err)
		}
		data, err := codec.Encode(msg)
		if err != nil {
			t.Fatalf("encode graph %s: %v", gf.Path, err)
		}
		stockName, ok := stockGraphByName[gf.Graph.Name]
		if !ok {
			t.Fatalf("no stock graph named %s", gf.Graph.Name)
		}
		cand[stockName] = codec.WrapBlob(data)
	}

	// Manifest rows are V4.4; see gate note above.

	// Filtered stock dir without the manifest (V4.4 owns it).
	filtered := t.TempDir()
	for _, en := range entries {
		if en.IsDir() || en.Name() == "ScriptManifest.json" {
			continue
		}
		data, err := os.ReadFile(filepath.Join(stockDir, en.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filtered, en.Name()), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := parity.Compare(parity.Request{StockDir: filtered, Candidate: cand, Codec: codec})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Equal() {
		t.Fatalf("bundle parity failed for %s:\n%s\nmissing=%v extra=%v\ndiffs:\n%s",
			fixture, rep.Summary(), rep.Missing, rep.Extra, strings.Join(rep.Diffs, "\n"))
	}
}
