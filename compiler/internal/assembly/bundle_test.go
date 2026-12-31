package assembly_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// TestMaterializeGuards pins duplicate-name and fail-closed
// behavior of bundle materialization.
func TestMaterializeGuards(t *testing.T) {
	ed := asmEditor()
	graph := emit.EmittedGraph{Path: "Assets/Main.fcg", Msg: wire.NewMsg(wire.MsgGraph)}
	manifest := assembly.NewScriptManifest()

	// Duplicate output names (same path twice) fail closed.
	dup := assembly.BundleInput{
		Graphs:   []emit.EmittedGraph{graph, graph},
		Manifest: manifest,
		Editor:   ed,
	}
	bundle, bag := assembly.Materialize(dup, nil)
	if !bag.HasErrors() || len(bundle.Files) != 0 {
		t.Errorf("duplicate graph must fail closed, got %v files, bag=%v", len(bundle.Files), bag.Items())
	}

	// Unresolved diagnostics fail closed before any naming.
	diagBag := &contract.Bag{}
	diagBag.Errorf(contract.RuleID("test"), contract.PhaseAssembly, contract.Span{}, "boom")
	ok := assembly.BundleInput{Graphs: []emit.EmittedGraph{graph}, Manifest: manifest, Editor: ed}
	bundle, bag = assembly.Materialize(ok, diagBag)
	if !bag.HasErrors() || len(bundle.Files) != 0 {
		t.Errorf("unresolved diags must fail closed, got %v files", len(bundle.Files))
	}

	// Manifest-only inventory (header-only project) is legal;
	// a wholly empty inventory still fails closed.
	bundle, bag = assembly.Materialize(assembly.BundleInput{Manifest: manifest, Editor: ed}, nil)
	if bag.HasErrors() || len(bundle.Files) != 1 {
		t.Errorf("manifest-only bundle must materialize, got %v files, bag=%v", bundle.Names(), bag.Items())
	}
	bundle, bag = assembly.Materialize(assembly.BundleInput{Editor: ed}, nil)
	if !bag.HasErrors() || len(bundle.Files) != 0 {
		t.Errorf("wholly empty inventory must fail closed")
	}

	// Nil editor cannot name blobs: fail closed, never guess.
	bundle, bag = assembly.Materialize(assembly.BundleInput{Graphs: []emit.EmittedGraph{graph}, Manifest: manifest}, nil)
	if !bag.HasErrors() || len(bundle.Files) != 0 {
		t.Errorf("nil editor must fail closed")
	}

	// Happy path: graph blob + manifest, names sorted.
	bundle, bag = assembly.Materialize(ok, nil)
	if bag.HasErrors() {
		t.Fatalf("valid materialize diags: %v", bag.Items())
	}
	if len(bundle.Files) != 2 {
		t.Fatalf("files = %v, want graph + manifest", bundle.Names())
	}
	if _, ok := bundle.Files[assembly.ScriptManifestFileName]; !ok {
		t.Errorf("manifest file missing: %v", bundle.Names())
	}
	// Stock manifests end at "}" with no trailing newline
	// (18/18 stock-oracle outputs).
	if data := bundle.Files[assembly.ScriptManifestFileName]; len(data) == 0 || data[len(data)-1] == '\n' {
		t.Errorf("manifest must not end with newline, tail = %q", data[max(0, len(data)-8):])
	}
	names := bundle.Names()
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Errorf("Names() not sorted: %v", names)
		}
	}
}

// TestMaterializeNilManifestAndNilMsg pins the optional edges:
// a nil Manifest materializes no manifest file, and a nil
// graph Msg encodes empty instead of panicking (producers
// diagnose upstream).
func TestMaterializeNilManifestAndNilMsg(t *testing.T) {
	ed := asmEditor()
	bundle, bag := assembly.Materialize(assembly.BundleInput{
		Graphs: []emit.EmittedGraph{{Path: "Assets/Main.fcg"}},
		Editor: ed,
	}, nil)
	if bag.HasErrors() {
		t.Fatalf("diags: %v", bag.Items())
	}
	if _, ok := bundle.Files[assembly.ScriptManifestFileName]; ok {
		t.Errorf("nil manifest must not materialize a manifest file: %v", bundle.Names())
	}
	id, err := assembly.EditorBlobID(ed, "Assets/Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bundle.Files[id]; !ok {
		t.Errorf("nil-Msg graph blob missing: %v", bundle.Names())
	}
}

// TestBuildManifestHeaderRows: header-only files (no graph)
// still get ScriptDepend rows from their import edges, keyed
// by blob ID but absent from GraphID2Path (stock shape:
// CustomEvent.fcc row in PVZ manifests). Headers without
// imports stay rowless.
func TestBuildManifestHeaderRows(t *testing.T) {
	ed := asmEditor()
	files := []*ir.File{
		{Path: "Assets/Main.fcg", Kind: ir.GraphFileKind, Graph: &ir.Graph{}},
		{Path: "Assets/Types.fcc", Kind: ir.HeaderFileKind},
		{Path: "Assets/Leaf.fcc", Kind: ir.HeaderFileKind},
	}
	graphs := []emit.EmittedGraph{{Path: "Assets/Main.fcg", Msg: wire.NewMsg(wire.MsgGraph)}}
	in := &assembly.ManifestInput{ScriptImports: map[string][]string{
		"Assets/Types.fcc": {"Assets/Main.fcg", "Assets/Leaf.fcc"},
		"Assets/Main.fcg":  {"Assets/Types.fcc"},
	}}
	m, bag := assembly.BuildManifest(files, graphs, nil, nil, ed, in)
	if bag.HasErrors() {
		t.Fatalf("BuildManifest: %v", bag.Items())
	}
	typesID, err := assembly.GraphID(ed, "Assets/Types.fcc")
	if err != nil {
		t.Fatal(err)
	}
	row, ok := m.ScriptDepend[typesID]
	if !ok {
		t.Fatalf("header row missing for Types.fcc; ScriptDepend keys=%v", keysOf(m.ScriptDepend))
	}
	mainID, _ := assembly.GraphID(ed, "Assets/Main.fcg")
	leafID, _ := assembly.GraphID(ed, "Assets/Leaf.fcc")
	want := map[string]bool{mainID: true, leafID: true}
	if len(row.Scripts) != 2 {
		t.Fatalf("header Scripts = %v, want 2 imports", row.Scripts)
	}
	for _, s := range row.Scripts {
		if !want[s] {
			t.Errorf("header Scripts contains unexpected %q", s)
		}
	}
	if _, bad := m.GraphID2Path[typesID]; bad {
		t.Error("header file must not enter GraphID2Path")
	}
	leafRowID, _ := assembly.GraphID(ed, "Assets/Leaf.fcc")
	if _, bad := m.ScriptDepend[leafRowID]; bad {
		t.Error("importless header must not get a row")
	}
}

// TestWriteBundleAtomicSwap pins the atomic write: staged
// temp + swap + unique backup; a second write replaces
// the whole tree (stale files disappear), and hostile names are
// refused before touching disk.
func TestWriteBundleAtomicSwap(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	b1 := assembly.Bundle{Files: map[string][]byte{
		"a.blob": []byte("one"),
		"stale":  []byte("old"),
	}}
	if err := assembly.WriteBundle(out, b1); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(out, "a.blob")); err != nil || string(got) != "one" {
		t.Fatalf("a.blob = %q, %v", got, err)
	}

	b2 := assembly.Bundle{Files: map[string][]byte{"a.blob": []byte("two")}}
	if err := assembly.WriteBundle(out, b2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "stale")); !os.IsNotExist(err) {
		t.Errorf("stale file survived swap (err=%v)", err)
	}
	if got, _ := os.ReadFile(filepath.Join(out, "a.blob")); string(got) != "two" {
		t.Errorf("a.blob after swap = %q, want two", got)
	}
	// No stage/backup litter remains beside the output.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.Name() != "out" {
			t.Errorf("litter beside output: %s", e.Name())
		}
	}

	// A pre-existing fixed ".old" sibling is never touched: the
	// backup name is unique per write (sentinel case).
	sentinelParent := t.TempDir()
	out3 := filepath.Join(sentinelParent, "out")
	sentinel := filepath.Join(sentinelParent, "out.old", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(sentinel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sentinel, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := assembly.WriteBundle(out3, assembly.Bundle{Files: map[string][]byte{"a": []byte("1")}}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "keep" {
		t.Errorf("fixed .old sibling disturbed: %q, %v", got, err)
	}

	// Empty bundle and traversal names refuse before writing.
	if err := assembly.WriteBundle(filepath.Join(dir, "empty"), assembly.Bundle{}); err == nil {
		t.Errorf("empty bundle must refuse")
	}
	evil := assembly.Bundle{Files: map[string][]byte{"../evil": []byte("x")}}
	if err := assembly.WriteBundle(filepath.Join(dir, "evil-out"), evil); err == nil {
		t.Errorf("traversal name must refuse")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
		t.Errorf("evil file escaped (err=%v)", err)
	}
}

// TestBundleEndToEndCase3 drives the whole pipeline chain on
// the checker fixture: check -> lower -> emit graphs+assemblies ->
// generics binding -> dependency index -> manifest rows ->
// materialize -> atomic write. The manifest must carry Main's
// row (View property + Mood enum) keyed by its editor BlobID.
func TestBundleEndToEndCase3(t *testing.T) {
	p := runAssemblyPipeline(t)
	ed := asmEditor()
	p.reg.AttachMirror(asmMirror())
	p.reg.AttachAllocator(p.al)
	deps := emit.Deps{
		IntrinsicAPIs: emit.BuildIntrinsicAPIs(p.reg.APIID), HasEditor: true, TupleAssembly: ed.Contract.TupleAssembly,
		GraphID: assembly.GraphIDFunc(ed), DisplayPath: assembly.DisplayPathFunc(),
	}
	graphRes := emit.EmitGraphs(p.files, deps, 0)
	// Hermetic emit of the checker fixture carries known gaps
	// (anon func in a non-static graph, the undeclared Pulse
	// listener event) — the chain under test is
	// facts/index/manifest/bundle, not graph emit completeness,
	// so graph diags are logged, not gated here.
	if graphRes.Diags.HasErrors() {
		t.Logf("emit graph diags (known hermetic gaps): %v", graphRes.Diags.Items())
	}
	asms, asmBag := emit.EmitAssemblies(p.files, deps, 0)
	if asmBag.HasErrors() {
		t.Fatalf("emit assembly diags: %v", asmBag.Items())
	}
	if len(graphRes.Graphs) == 0 || len(asms) == 0 {
		t.Fatalf("graphs=%d assemblies=%d, want both", len(graphRes.Graphs), len(asms))
	}

	// Generics binding over emitted assemblies (text from the
	// frozen allocator + registry type names + dialect pins,
	// the session-built base table).
	// Erased families are filled by the binder itself.
	tables := assembly.BuildSymbolTables(p.reg, p.al)
	text := assembly.BindingNames(tables.ByNumber)
	for _, pin := range dialect.Pins() {
		text[dialect.ID(pin.ID)] = pin.Name
	}
	if _, bag := assembly.BindAssemblyGenerics(asms, text); bag.HasErrors() {
		t.Fatalf("BindAssemblyGenerics: %v", bag.Items())
	}

	factsByFile, bag := assembly.DeriveFacts(p.files, tables, p.res.Elements, nil)
	if bag.HasErrors() {
		t.Fatalf("DeriveFacts: %v", bag.Items())
	}
	idx, bag := assembly.BuildIndex(asms, ed, tables)
	if bag.HasErrors() {
		t.Fatalf("BuildIndex: %v", bag.Items())
	}
	rows := map[string]assembly.DependencyRow{}
	for _, g := range graphRes.Graphs {
		row, bag := idx.GraphRow(g.Msg, factsByFile[g.Path], nil)
		if bag.HasErrors() {
			t.Fatalf("GraphRow(%s): %v", g.Path, bag.Items())
		}
		rows[g.Path] = row
	}
	manifest, bag := assembly.BuildManifest(p.files, graphRes.Graphs, rows, factsByFile, ed, nil)
	if bag.HasErrors() {
		t.Fatalf("BuildManifest: %v", bag.Items())
	}
	mainID, err := assembly.EditorBlobID(ed, "project/Assets/Main.fcg")
	if err != nil {
		t.Fatal(err)
	}
	row, ok := manifest.ScriptDepend[mainID]
	if !ok {
		t.Fatalf("manifest has no Main row; keys=%v", keysOf(manifest.ScriptDepend))
	}
	if len(row.PartialPropItems) == 0 {
		t.Errorf("Main row has no partial props: %+v", row)
	}
	if len(row.EnumItems) == 0 {
		t.Errorf("Main row has no enum items: %+v", row)
	}
	if got := manifest.GraphID2Path[mainID]; got != "./Assets/project/Assets/Main.fcg" {
		t.Errorf("GraphID2Path[Main] = %q", got)
	}
	if bag := idx.ValidateRows(*manifest); bag.HasErrors() {
		t.Errorf("ValidateRows: %v", bag.Items())
	}

	bundle, bag := assembly.Materialize(assembly.BundleInput{
		Graphs: graphRes.Graphs, Assemblies: asms, Manifest: manifest, Editor: ed,
	}, nil)
	if bag.HasErrors() {
		t.Fatalf("Materialize: %v", bag.Items())
	}
	manifestBytes := bundle.Files[assembly.ScriptManifestFileName]
	if !strings.Contains(string(manifestBytes), "\"ScriptDepend\"") {
		t.Errorf("manifest JSON missing ScriptDepend:\n%s", manifestBytes)
	}
	typesID, _ := assembly.EditorBlobID(ed, "project/Assets/Types.fcc")
	if _, ok := bundle.Files[typesID+".fccb"]; !ok {
		t.Errorf("Types.fccb missing; files=%v", bundle.Names())
	}

	out := filepath.Join(t.TempDir(), "bundle")
	if err := assembly.WriteBundle(out, bundle); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, assembly.ScriptManifestFileName)); err != nil {
		t.Errorf("written manifest missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, mainID)); err != nil {
		t.Errorf("written Main graph missing: %v", err)
	}
}

func keysOf(m map[string]assembly.DependencyRow) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// TestMaterializeMoreGuards pins assembly-name duplicates,
// graph-identity mismatch, and unrepresentable paths.
func TestMaterializeMoreGuards(t *testing.T) {
	ed := asmEditor()
	manifest := assembly.NewScriptManifest()
	graph := emit.EmittedGraph{Path: "Assets/Main.fcg", Msg: wire.NewMsg(wire.MsgGraph)}
	asm := emit.EmittedAssembly{Path: "Assets/Types.fcc", Msg: wire.NewMsg(wire.MsgAssembly)}

	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs: []emit.EmittedGraph{graph}, Assemblies: []emit.EmittedAssembly{asm, asm},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("duplicate assembly name must fail")
	}

	bad := wire.NewMsg(wire.MsgGraph)
	bad.Set(wire.Graph_ID, wire.StringValue("wrong-id"))
	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs:   []emit.EmittedGraph{{Path: "Assets/Main.fcg", Msg: bad}},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("graph identity mismatch must fail")
	}

	if _, bag := assembly.Materialize(assembly.BundleInput{
		Graphs:   []emit.EmittedGraph{{Path: "../escape.fcg", Msg: wire.NewMsg(wire.MsgGraph)}},
		Manifest: manifest, Editor: ed,
	}, nil); !bag.HasErrors() {
		t.Errorf("unrepresentable graph path must fail")
	}
}
