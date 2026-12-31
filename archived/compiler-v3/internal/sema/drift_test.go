package sema

import (
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/testkit"
	"craftland/compiler-v3/internal/toolchain"
)

// Drift fixtures for INVENTORY-V1-V25 §4 rows D-1..D-13 (V1 evidence in
// each case comment). Accept cases must produce zero diagnostics;
// reject cases must produce the named rule at least once.

func TestDriftAccepts(t *testing.T) {
	cases := map[string]struct{ lib, src string }{
		// D-1: shadowing an outer out-var inside a nested block is legal
		// (V1 validCallOutputs checks only the current scope Values).
		"d1_out_shadow_inner_block": {"", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var ok bool = Game.TryGet(out var isSuccess)\n    if ok {\n      var ok2 bool = Game.TryGet(out var isSuccess)\n    }\n  }\n}\n"},
		// D-2: wait inside async func on async callee.
		"d2_wait_in_async": {"", "graph Main {\n  async func Slow() {\n  }\n  async func F() {\n    wait Slow()\n  }\n}\n"},
		// D-2: start on async callee from sync context.
		"d2_start_async": {"", "graph Main {\n  async func Slow() {\n  }\n  func F() {\n    start Slow()\n  }\n}\n"},
		// D-2: plain async call inside async context.
		"d2_plain_async_in_async": {"", "graph Main {\n  async func Slow() {\n  }\n  async func F() {\n    Slow()\n  }\n}\n"},
		// D-2: event listeners bind async=true (V1 graphfile.go:402).
		"d2_wait_in_event": {"", "graph Main {\n  async func Slow() {\n  }\n  event OnAwake() {\n    wait Slow()\n  }\n}\n"},
		// D-3: unary minus on float/int is legal.
		"d3_minus_float": {"", "graph Main {\n  func F() {\n    var a float = 1.5\n    var b float = -a\n    var c int = -3\n  }\n}\n"},
		// D-4: implicit step with literal bounds.
		"d4_for_literal_bounds": {"", "graph Main {\n  func F() {\n    for i = 0, 10 {\n    }\n  }\n}\n"},
		// D-5: cast from object to tuple is legal.
		"d5_tuple_cast_object": {"tuple Pair {\n  a int\n}\n", "import \"Game.fcc\" as Game\ngraph Main {\n  func F(o object) {\n    var p Pair = o as Pair\n  }\n}\n"},
		// D-10 literal-only reverse nominal: string literal into a
		// define:string type retypes (V1 bindLiteralCast).
		"d10_literal_to_define": {"define Token: string\n", "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var t Token = \"x\"\n  }\n}\n"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			lib := tc.lib
			if lib == "" {
				lib = checkLib
			}
			diags := checkProject(t, lib, tc.src)
			if len(diags) != 0 {
				t.Fatalf("diags: %+v", diags)
			}
		})
	}
}

func TestDriftRejects(t *testing.T) {
	cases := []struct {
		name string
		lib  string // empty = checkLib
		src  string
		want contract.RuleID
	}{
		{"d1_dup_out_same_call", "func TwoOut(out var a int, out var b int) bool\n",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var ok bool = Game.TwoOut(out var v, out var v)\n  }\n}\n", contract.RuleSemaOutArg},
		{"d1_out_redeclare_same_scope", "",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var v int = 0\n    var ok bool = Game.TryGet(out var v)\n  }\n}\n", contract.RuleSemaOutArg},
		{"d2_start_sync", "",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    start Game.TakesInt(1)\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d2_wait_sync_in_async", "",
			"import \"Game.fcc\" as Game\ngraph Main {\n  async func F() {\n    wait Game.TakesInt(1)\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d2_wait_in_sync_context", "",
			"graph Main {\n  async func Slow() {\n  }\n  func F() {\n    wait Slow()\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d2_expr_async", "",
			"graph Main {\n  async func Slow() int {\n    return 1\n  }\n  func F() {\n    var x int = Slow()\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d2_expr_void", "func VoidFn()\n",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var x int = Game.VoidFn()\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d3_minus_int64", "",
			"graph Main {\n  func F() {\n    var a int64 = 1\n    var b int64 = -a\n  }\n}\n", contract.RuleSemaBadOperand},
		{"d4_for_nonliteral_no_step", "",
			"graph Main {\n  func F(n int) {\n    for i = 0, n {\n    }\n  }\n}\n", contract.RuleSemaControlFlow},
		{"d5_tuple_cast_int", "tuple Pair {\n  a int\n}\n",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var p Pair = 1 as Pair\n  }\n}\n", contract.RuleSemaTypeMismatch},
		{"d5_tuple_cast_list_int", "tuple Pair {\n  a int\n}\n",
			"import \"Game.fcc\" as Game\ngraph Main {\n  func F(xs List<int>) {\n    var p Pair = xs as Pair\n  }\n}\n", contract.RuleSemaTypeMismatch},
		{"d12_bare_fallback_blocked", "",
			"import \"Sub/Game.fcc\" as Game\ngraph Main {\n}\n", contract.RuleSemaUnresolvedImport},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			lib := tc.lib
			if lib == "" {
				lib = checkLib
			}
			diags := checkProject(t, lib, tc.src)
			if rules(diags)[tc.want] == 0 {
				t.Fatalf("want rule %s, got %+v", tc.want, diags)
			}
		})
	}
}

func TestDriftGenericFamilyBeforeBareEmpty(t *testing.T) {
	gen := testGen(t, nil)
	ix, _ := Build(gen, []source.File{srcFile(1, "main.fcg", "graph Main {\n}\n")})
	fid, _ := ix.ProjectFileID("main.fcg")
	bareList := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List", Family: ast.FamilyList}})
	mapType := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "Map", Family: ast.FamilyMap, Args: []ast.DomainType{
		{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "string"}},
		{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: "int"}},
	}}})
	if ix.StrictAssignable(bareList, mapType) {
		t.Fatal("bare List must not assign to Map (family checked before bare-empty shortcut)")
	}
	if !ix.StrictAssignable(bareList, bareList) {
		t.Fatal("bare List must assign to itself")
	}
}

func TestDriftListNewProvenance(t *testing.T) {
	gen := testGen(t, map[string]string{
		"List.fcc": "func New(length int, capacity int) List<object>\n",
	})
	accept := []source.File{srcFile(1, "main.fcg", "import \"List.fcc\" as List\ngraph Main {\n  func F() {\n    var xs List<int> = List.New(0, 0)\n  }\n}\n")}
	if diags := mustCheck(t, gen, accept); len(diags) != 0 {
		t.Fatalf("List.New must fit List<int>: %+v", diags)
	}
	reject := []source.File{srcFile(1, "main.fcg", "import \"List.fcc\" as List\ngraph Main {\n  func F(ys List<object>) {\n    var xs List<int> = ys\n  }\n}\n")}
	if diags := mustCheck(t, gen, reject); rules(diags)[contract.RuleSemaTypeMismatch] == 0 {
		t.Fatalf("plain List<object> variable must not assign to List<int>: %+v", diags)
	}
}

func mustCheck(t *testing.T, gen *toolchain.Generation, files []source.File) []contract.Diagnostic {
	t.Helper()
	_, diags := Check(gen, files)
	return diags
}

func TestDriftModuleTierEditorPriority(t *testing.T) {
	m, err := toolchain.ParseMirror([]byte(testkit.MirrorJSON))
	if err != nil {
		t.Fatal(err)
	}
	libSrc := "func A()\n"
	editorSrc := "func B()\n"
	libFile := source.File{ID: 1, Path: "libs/Game.fcc", Digest: contract.SumSHA256([]byte(libSrc)), Bytes: []byte(libSrc)}
	editorFile := source.File{ID: 2, Path: "editor/Game.fcc", Digest: contract.SumSHA256([]byte(editorSrc)), Bytes: []byte(editorSrc)}
	gen := toolchain.NewGenerationFromInputs("test", nil, m, []source.File{libFile})
	gen.EditorLibs = []source.File{editorFile}
	ix, _ := Build(gen, []source.File{srcFile(1, "main.fcg", "graph Main {\n}\n")})
	if tier, ok := ix.moduleTier("Game.fcc"); !ok || tier != TierEditor {
		t.Fatalf("moduleTier(Game.fcc)=%v,%v want TierEditor", tier, ok)
	}
}

func TestRefRecording(t *testing.T) {
	gen := testGen(t, map[string]string{"Game.fcc": checkLib})
	files := []source.File{srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\ngraph Main {\n  n int = 1\n  func F(x int) int {\n    var y int = x + n + Game.E.A\n    return Game.TakesInt(y)\n  }\n}\n")}
	res := CheckWithResult(gen, files)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	kinds := map[RefKind]bool{}
	for _, r := range res.Refs {
		kinds[r.Kind] = true
	}
	for _, want := range []RefKind{RefLocalSlot, RefSelfField, RefEnumValue, RefCall} {
		if !kinds[want] {
			t.Fatalf("missing ref kind %s in %v", want, kinds)
		}
	}
	if len(res.RefMissing) != 0 {
		t.Fatalf("unexpected missing refs: %v", res.RefMissing)
	}
}

// TestIndexSymbolsReturnsCopy locks Index immutability: mutating a
// returned Symbols slice must not corrupt the cached registry order.
func TestIndexSymbolsReturnsCopy(t *testing.T) {
	gen := testGen(t, nil)
	ix, _ := Build(gen, []source.File{srcFile(1, "main.fcg", "graph Main {\n}\n")})
	syms := ix.Symbols()
	if len(syms) == 0 {
		t.Fatal("expected symbols")
	}
	first := syms[0]
	syms[0] = nil
	if again := ix.Symbols(); len(again) == 0 || again[0] != first {
		t.Fatalf("Symbols() shares its backing slice with the index: again[0]=%v want %v", again, first)
	}
}

func TestCallReceiverChainTypesRecorded(t *testing.T) {
	// Regression (emit inc6): generic-graph calls on an indexed
	// receiver (ents[i]<G>.M()) must record ExprTypes for the whole
	// receiver chain, or lower/emit cannot type the index object.
	gen := testGen(t, map[string]string{
		"Game.fcc": "declare graph EnemyCore {\n  func Collapse()\n}\n",
	})
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  func F() {\n    var ents List<entity<Entity>> = List<entity<Entity>>{}\n    for i = 0, 3, 1 {\n      ents[i]<Game.EnemyCore>.Collapse()\n    }\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	foundIndex := false
	for e, ti := range res.ExprTypes {
		if _, ok := e.(*ast.IndexExpr); ok {
			foundIndex = true
			if ti.Family != ast.FamilyEntity {
				t.Fatalf("index expr type=%+v want entity element", ti)
			}
		}
	}
	if !foundIndex {
		t.Fatal("index receiver expr type not recorded")
	}
}

func TestEnumNegativeMemberText(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "enum Dmg {\n  A = -19\n  B\n}\n",
	})
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  func F() int {\n    return Game.Dmg.A + Game.Dmg.B\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	texts := map[string]bool{}
	for _, r := range res.Refs {
		if r.Kind == RefEnumValue {
			texts[r.EnumText] = true
		}
	}
	if !texts["-19"] || !texts["-18"] {
		t.Fatalf("enum texts=%v want -19 and -18 (auto-increment after negative)", texts)
	}
}

func TestAliasFieldWinsOverSameNamedType(t *testing.T) {
	// Stage lock (checkMemberAlias stage 3): Res.Tooltip is both a
	// component type and a field of the aliased Res graph; in value
	// position the field wins (stock parity evidence: StealAPet
	// Res.Tooltip[...] indexing).
	gen := testGen(t, map[string]string{
		"Game.fcc": "component Tooltip {\n  w int\n}\ndeclare graph Res {\n  Tooltip Map<string, int>\n}\n",
	})
	src := "import \"Game.fcc\" as Res\ngraph Main {\n  func F() int {\n    return Res.Tooltip[\"k\"]\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	found := false
	for node, r := range res.Refs {
		if mem, ok := node.(*ast.MemberExpr); ok && mem.Name == "Tooltip" {
			found = true
			if r.Kind != RefGraphField {
				t.Fatalf("Res.Tooltip ref kind=%s want graph_field", r.Kind)
			}
		}
	}
	if !found {
		t.Fatal("no ref recorded for Res.Tooltip")
	}
}

func TestEntityArgDeclaredWinsOverAliasGraph(t *testing.T) {
	// Locks resolveEntityArgMember precedence (declared symbol ->
	// alias graph -> prop ID): `e<Arg>.F` where Arg is both a
	// declared component (field F int) and an import alias for a
	// graph (field F string) must resolve as the component property.
	gen := testGen(t, map[string]string{
		"Lib.fcc": "component Arg {\n  F int\n}\n",
		"Bag.fcc": "declare graph RealGraph {\n  F string\n}\n",
	})
	src := "import \"Lib.fcc\" as Lib\nimport \"Bag.fcc\" as Arg\ngraph Main {\n  func F(e entity) int {\n    return e<Arg>.F\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	found := false
	for node, r := range res.Refs {
		if mem, ok := node.(*ast.MemberExpr); ok && mem.Name == "F" {
			found = true
			if r.Kind != RefPropertyRead {
				t.Fatalf("e<Arg>.F ref kind=%s want property_read (declared component wins)", r.Kind)
			}
		}
	}
	if !found {
		t.Fatal("no ref recorded for e<Arg>.F")
	}
}

func TestRangeListKeyTypeInt(t *testing.T) {
	// Regression (D-2): the key variable of a List range-for is an
	// int index; expressions over it must type as int, not Unknown.
	gen := testGen(t, map[string]string{
		"Game.fcc": "func TakesInt(x int) int\n",
	})
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  xs List<int> = List<int>{}\n  func F() int {\n    var total int = 0\n    for k, v in xs {\n      var idx int = k + 2\n      total = Game.TakesInt(idx + v)\n    }\n    return total\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	for e, ti := range res.ExprTypes {
		if be, ok := e.(*ast.BinaryExpr); ok && be.Op == ast.OpAdd {
			if ti.Name != "int" && ti.Builtin != 3 {
				t.Fatalf("binary type=%+v want int", ti)
			}
		}
	}
}

func TestAllocateEventAndTypeIdentity(t *testing.T) {
	gen := testGen(t, map[string]string{
		"A.fcc": "component Box {\n  w int\n}\nevent Ping()\n",
		"B.fcc": "component Box {\n  w int\n}\n",
	})
	files := []source.File{
		srcFile(1, "main.fcg", "import \"A.fcc\" as A\nimport \"B.fcc\" as B\ngraph Main {\n  event Ping() {\n  }\n  func F() {\n    var a int = A.Ping\n  }\n}\n"),
	}
	ix, diags := Build(gen, files)
	if len(diags) != 0 {
		t.Fatalf("build diags: %+v", diags)
	}
	a := Allocate(ix, gen)
	// Same-named types in different modules get distinct IDs.
	idA, okA := a.TypeIDFor("lib/A.fcc/component/Box")
	idB, okB := a.TypeIDFor("lib/B.fcc/component/Box")
	if !okA || !okB || idA == 0 || idB == 0 || idA == idB {
		t.Fatalf("Box ids A=%d,%v B=%d,%v want distinct nonzero", idA, okA, idB, okB)
	}
	// Header event identity: graph listener site maps to the
	// declared (header) event ID.
	hdrID, ok1 := a.EventIDFor("A.fcc", "Ping")
	lisID, ok2 := a.EventIDFor("main.fcg", "Ping")
	if !ok1 || !ok2 || hdrID == 0 || hdrID != lisID {
		t.Fatalf("Ping header=%d,%v listener=%d,%v want same nonzero", hdrID, ok1, lisID, ok2)
	}
}

func TestAllocateDeterministic(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "component Box {\n  w int\n}\nfunc Fire()\n",
	})
	ix, diags := Build(gen, []source.File{srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\ngraph Main {\n}\n")})
	if len(diags) != 0 {
		t.Fatalf("build diags: %+v", diags)
	}
	a1 := Allocate(ix, gen)
	a2 := Allocate(ix, gen)
	id1, ok1 := a1.TypeID("Box")
	id2, ok2 := a2.TypeID("Box")
	if !ok1 || !ok2 || id1 == 0 || id1 != id2 {
		t.Fatalf("Box type IDs %d,%v / %d,%v want equal nonzero", id1, ok1, id2, ok2)
	}
	if id1 <= gen.Floor() {
		t.Fatalf("allocated ID %d must exceed floor %d", id1, gen.Floor())
	}
	if pid, ok := a1.PropID("Box", "w"); !ok || pid == 0 || pid == id1 {
		t.Fatalf("Box.w prop=%d,%v want distinct nonzero", pid, ok)
	}
}

// TestRefPayloads locks the Ref payloads that used to travel only in
// MemberFact/CallFact (characterization for deleting those channels):
// enum decode, graph field, tuple slot, and call target/result must
// survive migration to Refs-only.
func TestRefPayloads(t *testing.T) {
	lib := "enum E {\n  A = 1\n  B\n}\ntuple Point {\n  x int\n  y int\n}\ndeclare graph Api {\n  Count int\n}\nfunc TakesInt(x int) int\n"
	gen := testGen(t, map[string]string{"Game.fcc": lib})
	src := "import \"Game.fcc\" as Game\ngraph Main {\n  func F(p Game.Point) int {\n    var a int = Game.E.B\n    var c int = Game.Api.Count\n    return Game.TakesInt(a + c + p.y)\n  }\n}\n"
	res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	var enumRef, graphRef, tupleRef, callRef *Ref
	for _, r := range res.Refs {
		r := r
		switch r.Kind {
		case RefEnumValue:
			if enumRef == nil {
				enumRef = &r
			}
		case RefGraphField:
			graphRef = &r
		case RefTupleField:
			tupleRef = &r
		case RefCall:
			callRef = &r
		}
	}
	if enumRef == nil || enumRef.EnumType != "E" || enumRef.EnumText != "2" {
		t.Fatalf("enum ref=%+v want E.B decoded text 2", enumRef)
	}
	if graphRef == nil || graphRef.Graph != "Api" {
		t.Fatalf("graph field ref=%+v want graph Api", graphRef)
	}
	if tupleRef == nil || tupleRef.Slot != 1 {
		t.Fatalf("tuple ref=%+v want slot 1 (Point.y)", tupleRef)
	}
	if callRef == nil || !callRef.HasTarget || callRef.Sig == nil || !callRef.HasResult {
		t.Fatalf("call ref=%+v want target+sig+result", callRef)
	}
	if len(res.RefMissing) != 0 {
		t.Fatalf("unexpected missing refs: %v", res.RefMissing)
	}
}

// TestVectorAxisRef locks per-carrier axis validity (V1
// VectorExpressions): Vector3.Z resolves to a typed axis ref;
// Vector2.Z and Quaternion.X have no axis ABI and must not.
func TestVectorAxisRef(t *testing.T) {
	gen := testGen(t, nil)
	accept := []source.File{srcFile(1, "main.fcg", "graph Main {\n  func F() float {\n    var v = Vector3{1, 2, 3}\n    return v.Z\n  }\n}\n")}
	res := CheckWithResult(gen, accept)
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	found := false
	for _, r := range res.Refs {
		if r.Kind == RefVectorAxis {
			found = true
			if r.VectorHead != dialect.BuiltinVector3 || r.Axis != dialect.VectorAxisZ {
				t.Fatalf("axis ref=%+v want head Vector3 axis Z", r)
			}
		}
	}
	if !found {
		t.Fatalf("expected RefVectorAxis for Vector3.Z, refs=%v missing=%v", res.Refs, res.RefMissing)
	}
	rejects := map[string]string{
		"vector2_z":    "graph Main {\n  func F() {\n    var v = Vector2{1, 2}\n    var f float = v.Z\n  }\n}\n",
		"quaternion_x": "graph Main {\n  func F() {\n    var q = Quaternion{0, 0, 0, 1}\n    var f float = q.X\n  }\n}\n",
	}
	for name, src := range rejects {
		t.Run(name, func(t *testing.T) {
			res := CheckWithResult(gen, []source.File{srcFile(1, "main.fcg", src)})
			for _, r := range res.Refs {
				if r.Kind == RefVectorAxis {
					t.Fatalf("axis ref recorded for invalid axis: %+v", r)
				}
			}
			if len(res.RefMissing) == 0 {
				t.Fatalf("expected unresolved member in RefMissing, refs=%v diags=%v", res.Refs, res.Diagnostics)
			}
		})
	}
}
