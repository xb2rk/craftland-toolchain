package assembly_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

const asmFixtureRoot = "../../testdata/corpus_v1/sema-checker-walker"

func parseAsmFixture(t *testing.T, rels ...string) []*ast.File {
	t.Helper()
	var files []*ast.File
	for i, rel := range rels {
		data, err := os.ReadFile(filepath.Join(asmFixtureRoot, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(i + 1), Path: rel, Bytes: data}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("fixture %s parse: %d diags", rel, len(bag.Items()))
		}
		files = append(files, f)
	}
	return files
}

type asmPipeline struct {
	reg   *sema.Registry
	al    *alloc.Allocator
	res   sema.CheckResult
	files []*ir.File
}

// runAssemblyPipeline mirrors the emit assembly tests: parse the
// checker fixture, check, freeze, lower.
func runAssemblyPipeline(t *testing.T) asmPipeline {
	t.Helper()
	project := parseAsmFixture(t,
		"project/Assets/Types.fcc",
		"project/Assets/Other.fcg",
		"project/Assets/Main.fcg",
	)
	builtin := parseAsmFixture(t, "builtin/Lib.fcc")
	reg := sema.Build(project, builtin, nil)
	res := sema.CheckProgram(reg, project, nil, sema.PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("checker diags: %v", res.Diags.Items())
	}
	al := alloc.New(uint64(dialect.IDFloor), nil)
	reg.AllocateNamedSymbols(al)
	reg.InternDerivedTypes(&res, al)
	al.FreezeTypes()
	irFiles, bag := lower.LowerProject(project, &res, reg, al)
	if bag.HasErrors() {
		t.Fatalf("lower diags: %v", bag.Items())
	}
	return asmPipeline{reg: reg, al: al, res: res, files: irFiles}
}

func asmMirror() *toolchain.Mirror {
	m := &toolchain.Mirror{
		TypesByName: map[string]int64{"List<object>": 4242, "FuncPoint": 4243, "Counter": 6101},
		APIsByFile: map[string]map[string]int64{
			"Lib.fcc":        {"BuiltinAdd": 9001},
			"List.fcc":       {"ListGetElement": 9101, "ListSetElement": 9102},
			"Math.fcc":       {"GetX": 9301, "NewVector3": 9302, "SetX": 9303, "Add": 9401, "Vector2Scale": 9402},
			"StdLibrary.fcc": {"GetReplicationData": 9201, "Connect": 9501, "SetReplicationData": 9202},
			"Map.fcc":        {"MapGetValue": 9601, "SetElement": 9602},
		},
		ComponentsByFile: map[string]map[string]toolchain.MirrorComponent{
			"Lib.fcc": {"Counter": {Name: "Counter", ID: 6101}},
		},
	}
	return m
}

func asmEditor() *toolchain.EditorSnapshot {
	return &toolchain.EditorSnapshot{Prefix: []byte("FC"), Contract: toolchain.DefaultEditorContract()}
}

func symbolNum(t *testing.T, p asmPipeline, kind sema.Kind, name string) uint64 {
	t.Helper()
	entries := p.reg.Entries(kind, name)
	if len(entries) != 1 {
		t.Fatalf("Entries(%v,%q) = %d, want 1", kind, name, len(entries))
	}
	id := entries[0].Symbol.ID
	space, ok := sema.SpaceForKind(kind)
	if !ok {
		t.Fatalf("no alloc space for %v", kind)
	}
	num, ok := p.al.IDFor(space, id.String())
	if !ok {
		t.Fatalf("symbol %s has no allocated ID", id)
	}
	return num
}

// TestDeriveFactsFromIR pins approach A: Main.fcg facts derived
// from IR after lower — View.Title bound property (instance and
// static), View component view, Mood enum; the unused Tick event
// and the undeclared Pulse listener produce no event fact.
func TestDeriveFactsFromIR(t *testing.T) {
	p := runAssemblyPipeline(t)
	factsByFile, bag := assembly.DeriveFacts(p.files, p.reg, p.al, p.res.Elements, nil)
	if bag.HasErrors() {
		t.Fatalf("DeriveFacts diags: %v", bag.Items())
	}
	main := factsByFile["project/Assets/Main.fcg"]
	if main == nil {
		t.Fatal("no facts for Main.fcg")
	}
	viewNum := symbolNum(t, p, sema.KindComponent, "View")
	moodNum := symbolNum(t, p, sema.KindEnum, "Mood")
	tickNum := symbolNum(t, p, sema.KindEvent, "Tick")

	foundProp := false
	for bp := range main.Properties {
		if bp.Owner == viewNum {
			foundProp = true
		}
	}
	if !foundProp {
		t.Errorf("Properties = %v, want a View-owned property", main.Properties)
	}
	if !main.Components[viewNum] {
		t.Errorf("Components = %v, want View (%d)", main.Components, viewNum)
	}
	if !main.Enums[moodNum] {
		t.Errorf("Enums = %v, want Mood (%d)", main.Enums, moodNum)
	}
	if main.Events[tickNum] {
		t.Errorf("unused Tick event must not be recorded: %v", main.Events)
	}
	if len(main.Events) != 0 {
		t.Errorf("Events = %v, want empty (listener's own event is not a value fact)", main.Events)
	}
}

// TestDeriveFactsElementsMerge pins the recorder merge: a
// recorded element-enum request with a resolved value lands in
// every graph file's facts keyed by request key (the recorder
// carries no per-file attribution — recorded drift vs V1).
func TestDeriveFactsElementsMerge(t *testing.T) {
	p := runAssemblyPipeline(t)
	rec := sema.NewElementEnumRecorder()
	rec.Record(sema.ElementEnumRequest{Type: "ELEMENT", Member: "None"})
	resolved := map[string]sema.ElementEnumValue{
		"ELEMENT.None": {Name: "None", Integer: 7},
	}
	factsByFile, bag := assembly.DeriveFacts(p.files, p.reg, p.al, rec, resolved)
	if bag.HasErrors() {
		t.Fatalf("DeriveFacts diags: %v", bag.Items())
	}
	main := factsByFile["project/Assets/Main.fcg"]
	if main == nil {
		t.Fatal("no facts for Main.fcg")
	}
	vals := main.Elements["ELEMENT.None"]
	if len(vals) != 1 || !vals[int64(7)] {
		t.Errorf("Elements[ELEMENT.None] = %v, want {7}", vals)
	}
	// Unresolved request fails closed instead of silently dropping
	// (a non-nil resolved table means resolution was attempted).
	rec2 := sema.NewElementEnumRecorder()
	rec2.Record(sema.ElementEnumRequest{Type: "ELEMENT", Member: "None"})
	empty := map[string]sema.ElementEnumValue{}
	if _, bag2 := assembly.DeriveFacts(p.files, p.reg, p.al, rec2, empty); !bag2.HasErrors() {
		t.Errorf("unresolved element request must fail closed")
	}
}

var _ = emit.EmitGraphs // keep emit import for bundle_test helpers
