package bind_test

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/source"
	"craftland/compiler2/internal/toolchain"
)

func manualGeneration(t testing.TB) *toolchain.Generation {
	t.Helper()
	desc, err := dialect.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := desc.All()[0]

	pinNames := make([]string, 0, len(d.CarrierPins))
	for name := range d.CarrierPins {
		pinNames = append(pinNames, name)
	}
	sort.Strings(pinNames)
	components := make([]any, 0, len(pinNames)+1)
	for _, name := range pinNames {
		components = append(components, map[string]any{"ID": d.CarrierPins[name], "Name": name, "Props": nil})
	}
	components = append(components, map[string]any{
		"ID": 97, "Name": "Transform",
		"Props": []any{
			map[string]any{"ID": -97000, "Name": "Position"},
			map[string]any{"ID": -97001, "Name": "Rotation"},
		},
	})
	components = append(components, map[string]any{
		"ID": 500, "Name": "Locked",
		"Props": []any{
			map[string]any{"ID": -500000, "Name": "Code"},
		},
	})
	mirrorDoc := map[string]any{
		"FileSpaces": []any{
			map[string]any{
				"Path": "StdLibrary.fcc",
				"Symbol": map[string]any{
					"Components": components,
					"Enums":      []any{},
					"APIs": []any{
						map[string]any{"ID": 1019, "Name": "DispatchEvent"},
					},
					"Events": []any{map[string]any{"ID": 1, "Name": "OnGameStart"}},
				},
			},
		},
	}
	mirrorBytes, err := json.Marshal(mirrorDoc)
	if err != nil {
		t.Fatal(err)
	}
	mirror, err := toolchain.ParseMirror(mirrorBytes)
	if err != nil {
		t.Fatal(err)
	}
	opcodes, err := toolchain.OpcodesForDescriptor(d)
	if err != nil {
		t.Fatal(err)
	}
	editor := &toolchain.EditorSnapshot{
		Seed:   100741,
		Prefix: []byte{1, 2, 3},
		Reserved: map[uint64]bool{
			100001: true,
		},
		Components: map[toolchain.Site]toolchain.EditorComponent{},
		PropsByID:  map[uint64]toolchain.EditorProperty{},
		Enums:      map[toolchain.Site]toolchain.EditorEnum{},
		Events:     map[toolchain.Site]toolchain.EditorEvent{},
		Graphs: map[toolchain.Site]toolchain.EditorGraph{
			{File: "EditorGenLib.fcc", Name: "Res"}: {
				Site: toolchain.Site{File: "EditorGenLib.fcc", Name: "Res"},
				ID:   "reg-res",
				Props: []toolchain.GraphMember{
					{Name: "UI", ID: "EDITOR_GEN_Resourceui"},
				},
			},
		},
		GraphByID: map[string]toolchain.EditorGraph{},
		Tuples:    map[toolchain.Site]uint64{},
		APIs:      map[toolchain.Site]uint64{},
		Files:     map[string]string{},
		Sources: map[string]*source.File{
			"EditorGenLib.fcc": {
				Path:  "EditorGenLib.fcc",
				Bytes: []byte("component Widget { Order int }\n"),
			},
		},
	}
	editor.GraphByID["reg-res"] = editor.Graphs[toolchain.Site{File: "EditorGenLib.fcc", Name: "Res"}]

	return &toolchain.Generation{
		Descriptor:   d,
		Hashes:       d.Profile.Toolchain,
		ProfileHash:  "profile",
		RegistryHash: mirror.RegistryDigest(),
		Opcodes:      opcodes,
		Mirror:       mirror,
		Libraries: []*toolchain.LibrarySource{
			{
				Path: "StdLibrary.fcc",
				Bytes: []byte(`define EventID : object
func DispatchEvent(evt EventID, target entity, payload List<object>)
func WaitForMillisecond(ms int)
[platform_client]
func ClientOnly()
component Locked {
  [readonly]
  Code int
}
`),
			},
		},
		Editor:        editor,
		Roles:         d.Profile.Roles,
		RolesByAPIID:  map[uint64]dialect.OperandRole{},
		Seed:          100741,
		EffectiveSeed: 100741,
	}
}

func parseFiles(t testing.TB, files map[string]string) []*ast.File {
	t.Helper()
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	out := make([]*ast.File, 0, len(paths))
	for _, p := range paths {
		f, diags := parser.Parse(p, files[p])
		if len(diags) != 0 {
			t.Fatalf("parse %s: %v", p, diags)
		}
		out = append(out, f)
	}
	return out
}

func diagCodes(res *bind.Result) map[string]int {
	out := map[string]int{}
	for _, d := range res.Diagnostics {
		out[d.Code]++
	}
	return out
}

func TestBindProjectBasicGraph(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Probe.fcg": `
import "StdLibrary.fcc" as StdLibrary
static graph Probe {
  Count int = 0
  func Inc(x int) int {
    var y int = x + 1
    Count = y
    return Count
  }
  async func Pause(delay int) {
    wait WaitForMillisecond(delay)
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	if len(res.Graphs) != 1 {
		t.Fatalf("graphs = %d", len(res.Graphs))
	}
	g := res.Graphs[0].Graph
	if g.Name != "Probe" || len(g.Fields) != 1 || g.Fields[0].Name != "Count" || g.Fields[0].Type.Text != "int" {
		t.Fatalf("graph/field wrong: %+v field=%+v", g, g.Fields)
	}
	if len(g.Functions) != 2 {
		t.Fatalf("functions = %+v", g.Functions)
	}
	inc := g.Functions[0]
	if len(inc.Body) != 3 || inc.Body[0].Kind.String() != "local" || inc.Body[2].Kind.String() != "return" {
		t.Fatalf("Inc body wrong: %+v", inc.Body)
	}
	if !g.Functions[1].Async {
		t.Fatal("Pause must be async")
	}
	if !res.Alloc.Frozen() {
		t.Fatal("allocator must be frozen after bind")
	}
}

func TestBindProjectDuplicateIdenticalEventsCollapse(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Types.fcc": `
event Pulse(amount int)
event Pulse(amount int)
`,
		"Main.fcg": `
import "./Types.fcc" as Types
static graph Main {
  func Fire(target entity) {
    var values = List<object>{1}
    DispatchEvent(Pulse, target, values)
  }
  event Pulse(amount int) {
    var copy int = amount
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if codes := diagCodes(res); len(codes) != 0 {
		t.Fatalf("diagnostics: %+v (codes %v)", res.Diagnostics, codes)
	}
	if len(res.Graphs) != 1 || len(res.Graphs[0].Graph.Listeners) != 1 {
		t.Fatalf("graphs=%+v", res.Graphs)
	}
	listenerID := res.Graphs[0].Graph.Listeners[0].EventID
	if listenerID == 0 {
		t.Fatal("listener EventID not resolved")
	}
	// The dispatch argument must carry the same event identity.
	body := res.Graphs[0].Graph.Functions[0].Body
	var dispatchEventID uint64
	for _, s := range body {
		if s.Expr != nil && s.Expr.Kind.String() == "call" && len(s.Expr.Args) > 0 {
			dispatchEventID = s.Expr.Args[0].EventID
		}
	}
	if dispatchEventID == 0 {
		t.Fatalf("dispatch event arg has no EventID: %+v", body)
	}
	if dispatchEventID != listenerID {
		t.Fatalf("duplicate identical events did not collapse: listener=%d dispatch=%d", listenerID, dispatchEventID)
	}
}

// Cross-graph calls and field reads through import aliases —
// including an alias that differs from the graph's own name
// (`Helper` -> graph `Worker`), the pattern real projects use
// everywhere (e.g. `RichText.VisibleCount`).
func TestBindProjectCrossGraphCallAndField(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Worker.fcg": `
static graph Worker {
  Count int = 0
  func Bump(x int) int {
    Count = Count + x
    return Count
  }
}
`,
		"Main.fcg": `
import "./Worker.fcg" as Helper
static graph Main {
  func Run() int {
    var v int = Helper.Bump(2)
    Helper.Count = v
    return Helper.Count
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	var mainGraphFound bool
	for _, gf := range res.Graphs {
		if gf.Graph.Name != "Main" {
			continue
		}
		mainGraphFound = true
		body := gf.Graph.Functions[0].Body
		if len(body) != 3 {
			t.Fatalf("Main.Run body = %+v", body)
		}
		call := body[0].Expr
		if call == nil || call.Kind.String() != "call" || call.Call == nil || call.Call.Site != "Worker.fcg\x00Worker\x00Bump" {
			t.Fatalf("cross-graph call target = %+v", call)
		}
		assign := body[1]
		if assign.Target == nil || assign.Target.Kind.String() != "member" || assign.Target.Name != "Count" || assign.Target.Target == nil || assign.Target.Target.Text == "" {
			t.Fatalf("cross-graph field assign target = %+v", assign.Target)
		}
	}
	if !mainGraphFound {
		t.Fatal("Main graph not bound")
	}
}

// Type-qualified property references (`Transform.Position`) and
// bare graph aliases as values/types (`entity<Helper>`, `Helper`)
// are everyday stock patterns the binder must resolve.
func TestBindProjectTypePropAndGraphAliasValues(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Worker.fcg": `
static graph Worker {
  Count int = 0
  func Bump(x int) int { return x }
}
`,
		"Main.fcg": `
import "./Worker.fcg" as Helper
static graph Main {
  func Run(target entity<Helper>) int {
    var p = Transform.Position
    var g = Helper
    return Helper.Count
  }
  func Check(target entity<Helper>) bool {
    return HasHelper(target, Helper)
  }
  func HasHelper(target entity<Helper>, script entity) bool {
    return true
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	for _, gf := range res.Graphs {
		if gf.Graph.Name == "Main" {
			run := gf.Graph.Functions[0]
			if run.Params[0].Type.Kind.String() != "entity" || len(run.Params[0].Type.Args) != 1 || run.Params[0].Type.Args[0].DeclSite != "Worker.fcg\x00Worker" {
				t.Fatalf("entity<Helper> param type = %+v", run.Params[0].Type)
			}
			pInit := run.Body[0].Expr
			if pInit == nil || pInit.Prop == nil || pInit.Prop.ID != -97000 {
				t.Fatalf("Transform.Position operand = %+v", pInit)
			}
			gInit := run.Body[1].Expr
			if gInit == nil || gInit.Text == "" || gInit.Name != "Worker" {
				t.Fatalf("bare graph alias operand = %+v", gInit)
			}
		}
	}
}

// Named tuple-literal fields are field names, not value
// expressions: binding them must not invent unresolved-name
// diagnostics (the dominant false-positive class on real projects).
func TestBindProjectNamedTupleFields(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Cfg.fcg": `
static graph Cfg {
  func F() int {
    var row = Row{RowID = 1, Amount = 2, Label = "x"}
    return row.Amount
  }
}
tuple Row {
  RowID int
  Amount int
  Label string
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	fn := res.Graphs[0].Graph.Functions[0]
	init := fn.Body[0].Expr
	if init == nil || len(init.Elems) != 3 {
		t.Fatalf("composite = %+v", init)
	}
	for _, e := range init.Elems {
		if e.Key == nil || e.Key.Name == "" {
			t.Fatalf("named entry key not preserved as field name: %+v", e.Key)
		}
	}
}

func TestBindProjectDuplicateDeclarationsDiagnose(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Dup.fcc": `
component Dup { X int }
component Dup { X int }
event Ev(a int)
event Ev(a int, b bool)
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if codes := diagCodes(res); codes["duplicate-declaration"] != 2 {
		t.Fatalf("duplicate diagnostics = %v (%+v)", codes, res.Diagnostics)
	}
}

func TestBindProjectArityReadonlyPlatformDiagnose(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Main.fcg": `
import "StdLibrary.fcc" as StdLibrary
[platform_server]
static graph Main {
  [readonly]
  LockedField int
  func Run(target entity<Locked>) {
    WaitForMillisecond()
    LockedField = 1
    target.Code = 2
    ClientOnly()
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	codes := diagCodes(res)
	if codes["call-arity"] == 0 {
		t.Errorf("missing call-arity diagnostic: %+v", res.Diagnostics)
	}
	if codes["readonly-assignment"] != 2 {
		t.Errorf("readonly diagnostics = %d, want 2 (self field + library prop): %+v", codes["readonly-assignment"], res.Diagnostics)
	}
	if codes["platform-mismatch"] == 0 {
		t.Errorf("missing platform-mismatch diagnostic: %+v", res.Diagnostics)
	}
	// No other diagnostics: everything else resolved.
	for code := range codes {
		if code != "call-arity" && code != "readonly-assignment" && code != "platform-mismatch" {
			t.Errorf("unexpected diagnostic code %s: %+v", code, res.Diagnostics)
		}
	}
}

func TestBindProjectEditorGraphMember(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Main.fcg": `
import Res as AssetGraph from "EditorGenLib.fcc"
static graph Main {
  func UIID() string {
    return AssetGraph.UI
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics: %+v", res.Diagnostics)
	}
	ret := res.Graphs[0].Graph.Functions[0].Body[0].Expr
	if ret == nil || ret.MemberID != "EDITOR_GEN_Resourceui" || ret.Text != "reg-res" {
		t.Fatalf("editor graph member operand = %+v", ret)
	}
}

func TestBindProjectDiagnosticsForUnresolved(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Bad.fcg": `
static graph Bad {
  func F() int {
    var x MissingType = missingName
    return x
  }
}
`,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	codes := diagCodes(res)
	if codes["unresolved-type"] == 0 || codes["unresolved-name"] == 0 {
		t.Fatalf("expected unresolved type+name diagnostics, got %v (%+v)", codes, res.Diagnostics)
	}
	if len(res.Graphs) != 1 {
		t.Fatalf("partial graph must still be produced, got %d", len(res.Graphs))
	}
}

func TestBindProjectDeterministicAcrossWorkers(t *testing.T) {
	src := map[string]string{
		"Probe.fcg": `
import "StdLibrary.fcc" as StdLibrary
static graph Probe {
  Count int = 0
  Items List<Map<string,int>>
  func Inc(x int) int {
    var items = List<Map<string,int>>{}
    if x > 0 {
      Count = x
    }
    return Count
  }
}
`,
	}
	var snapshots []string
	for _, workers := range []int{1, 4} {
		gen := manualGeneration(t)
		res, err := bind.BindProject(gen, parseFiles(t, src), workers)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Diagnostics) != 0 {
			t.Fatalf("workers=%d diagnostics: %+v", workers, res.Diagnostics)
		}
		var sb strings.Builder
		for _, gf := range res.Graphs {
			graphJSON, err := json.Marshal(gf.Graph)
			if err != nil {
				t.Fatal(err)
			}
			factsJSON, err := json.Marshal(gf.Facts)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&sb, "graph:%s\nfacts:%s\n", graphJSON, factsJSON)
		}
		derived := res.Alloc.DerivedTable()
		keys := make([]string, 0, len(derived))
		for k := range derived {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&sb, "derived %s=%d\n", k, derived[k].ID)
		}
		snapshots = append(snapshots, sb.String())
	}
	if snapshots[0] != snapshots[1] {
		t.Fatalf("worker count changed bind output:\n1w:\n%s\n4w:\n%s", snapshots[0], snapshots[1])
	}
}
