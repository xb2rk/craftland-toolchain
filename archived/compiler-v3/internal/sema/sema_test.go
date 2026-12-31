package sema

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/testkit"
	"craftland/compiler-v3/internal/toolchain"
)

func testGen(t *testing.T, libs map[string]string) *toolchain.Generation {
	t.Helper()
	m, err := toolchain.ParseMirror([]byte(testkit.MirrorJSON))
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	names := []string{"StdLibrary.fcc"}
	for n := range libs {
		names = append(names, n)
	}
	// Deterministic lib IDs by sorted name for the fixture.
	sorted := append([]string(nil), names...)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j] < sorted[i] {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	var libFiles []source.File
	for i, n := range sorted {
		src := libs[n]
		if n == "StdLibrary.fcc" {
			src = testkit.StdLibSource
		}
		libFiles = append(libFiles, source.File{
			ID: contract.FileID(i + 1), Path: "libs/" + n,
			Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src),
		})
	}
	return toolchain.NewGenerationFromInputs("test", nil, m, libFiles)
}

func srcFile(id int, p, src string) source.File {
	return source.File{ID: contract.FileID(id), Path: p, Digest: contract.SumSHA256([]byte(src)), Bytes: []byte(src)}
}

func TestBuildTiersAndResolve(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "enum Color2 {\n  RedOther = 1\n}\nalias NumberLike = int | float\nfunc Fire(ev EventID, x int)\n",
	})
	project := []source.File{
		srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\nimport \"StdLibrary.fcc\" as StdLibrary\ngraph Main {\n  func Run() {\n  }\n}\n"),
	}
	ix, diags := Build(gen, project)
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, ok := ix.ProjectFileID("main.fcg")
	if !ok {
		t.Fatalf("project file not indexed")
	}
	// Types: reserved scalar resolves without registry.
	if res := ix.ResolveType(fid, "", "int"); !res.Found {
		t.Fatalf("int should resolve (mirror prelude), got %+v", res)
	}
	// Qualified callable through lib import alias.
	res := ix.ResolveCallable(fid, "Game", "Fire")
	if !res.Found || res.Symbol == nil || res.Symbol.Sig == nil {
		t.Fatalf("Game.Fire resolution=%+v", res)
	}
	if !res.Symbol.HasWireID && res.Symbol.WireID != 0 {
		t.Fatalf("unexpected wire id")
	}
	// Mirror-only native API resolves unqualified via prelude.
	if res := ix.ResolveCallable(fid, "", "NativePrint"); !res.Found {
		t.Fatalf("NativePrint should resolve, got %+v", res)
	}
	// Operand roles harvested from lib signature (EventID param).
	roles := ix.Roles(RoleEventID)
	found := false
	for _, id := range roles {
		if id.Name == "Fire" {
			found = true
		}
	}
	if !found {
		t.Fatalf("EventID role must include Game.Fire, roles=%v", roles)
	}
}

func TestBuildDuplicateAndUnresolvedImport(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "define Dup: int\ndefine Dup: string\n",
	})
	project := []source.File{
		srcFile(1, "main.fcg", "import \"Missing.fcc\" as Missing\ngraph Main {\n}\n"),
	}
	_, diags := Build(gen, project)
	var dup, unresolved int
	for _, d := range diags {
		switch d.Rule {
		case contract.RuleSemaDuplicateDecl:
			dup++
		case contract.RuleSemaUnresolvedImport:
			unresolved++
		}
	}
	if dup == 0 {
		t.Fatalf("expected duplicate decl diagnostic, got %+v", diags)
	}
	if unresolved == 0 {
		t.Fatalf("expected unresolved import diagnostic, got %+v", diags)
	}
}

func TestBuildDeterministicDigest(t *testing.T) {
	build := func() *Index {
		gen := testGen(t, map[string]string{"Game.fcc": "func Fire(x int)\n"})
		ix, _ := Build(gen, []source.File{srcFile(1, "main.fcg", "graph Main {\n}\n")})
		return ix
	}
	if build().Digest() != build().Digest() {
		t.Fatalf("index digest must be deterministic")
	}
}

// TestBuildRealIndex builds the registry from the installed release
// (FC_RELEASE_ROOT), optionally EditorGen headers (FC_EDITOR_ROOT)
// and a project Assets tree (FC_PROJECT_ROOT). Skipped when the
// release root is unset.
func TestBuildRealIndex(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	if root == "" {
		t.Skip("FC_RELEASE_ROOT not set")
	}
	fsys := os.DirFS(root)
	mirror, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", testkit.MirrorPin)
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	libs, err := toolchain.LoadLibSources(fsys, ".", nil)
	if err != nil {
		t.Fatalf("libs: %v", err)
	}
	gen := toolchain.NewGenerationFromInputs("real", nil, mirror, libs)
	if editorRoot := os.Getenv("FC_EDITOR_ROOT"); editorRoot != "" {
		efsys := os.DirFS(editorRoot)
		editorLibs, err := toolchain.LoadEditorSources(efsys, ".", nil)
		if err != nil {
			t.Fatalf("editor libs: %v", err)
		}
		editorSnap, stable, _, _, err := toolchain.LoadEditorSnapshot(efsys, "EditorGenSymbol.json", "", toolchain.DefaultEditorContract())
		if err != nil {
			t.Fatalf("editor snapshot: %v", err)
		}
		gen = toolchain.NewGenerationFull("real", nil, mirror, libs, editorLibs, stable, editorSnap)
	}
	var project []source.File
	if projRoot := os.Getenv("FC_PROJECT_ROOT"); projRoot != "" {
		n := 0
		err := filepath.WalkDir(projRoot, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".fcg" && ext != ".fcc" {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(projRoot, p)
			if err != nil {
				return err
			}
			n++
			project = append(project, source.File{
				ID: contract.FileID(n), Path: filepath.ToSlash(rel),
				Digest: contract.SumSHA256(b), Bytes: b,
			})
			return nil
		})
		if err != nil {
			t.Fatalf("walk project: %v", err)
		}
	}
	ix, diags := Build(gen, project)
	for _, d := range diags {
		t.Logf("diag %s %s:%d %s", d.Rule, d.Span.Path, d.Span.StartLine, d.Message)
	}
	t.Logf("real index: %d symbols, %d files, %d diags, digest %s",
		len(ix.Symbols()), len(ix.Files()), len(diags), ix.Digest())
	if len(ix.Symbols()) == 0 {
		t.Fatalf("empty index")
	}
	// Lib header parse failures must never appear: the 48 release
	// headers parse clean (corpus-proven), so any frontend diag
	// scoped to a lib path is a regression.
	for _, d := range diags {
		if d.Rule == contract.RuleFrontendParseError || d.Rule == contract.RuleFrontendLexError {
			if strings.HasSuffix(d.Span.Path, ".fcc") && !strings.Contains(d.Span.Path, "/") {
				t.Fatalf("lib header diag: %+v", d)
			}
		}
	}
}

func TestImportResolutionForms(t *testing.T) {
	// Pins two corpus-discovered rules: lib-form imports may target
	// project files by relative path, and bare part-form targets
	// resolve to lib/editor modules by basename.
	m, _ := toolchain.ParseMirror([]byte(testkit.MirrorJSON))
	editorLib := srcFile(1, "editor/EditorGenLib.fcc", "func GenerateThing(x int)\n")
	gen := toolchain.NewGenerationFull("test", nil, m, nil,
		[]source.File{editorLib}, "stable:test", nil)
	project := []source.File{
		srcFile(1, "main.fcg", "import \"./Other.fcg\" as Other\nimport EditorGenLib from \"EditorGenLib.fcc\"\ngraph Main {\n}\n"),
		srcFile(2, "Other.fcg", "graph Other {\n  func Work() {\n  }\n}\n"),
	}
	ix, diags := Build(gen, project)
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	if res := ix.ResolveCallable(fid, "Other", "Work"); !res.Found {
		t.Fatalf("project lib-form import must resolve, got %+v", res)
	}
	if res := ix.ResolveCallable(fid, "EditorGenLib", "GenerateThing"); !res.Found {
		t.Fatalf("part-form editor import must resolve, got %+v", res)
	}
}

func TestRegistryMoreDeclKinds(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc":  "tuple Point {\n  x int\n  y int = 2\n}\ncomponent Box {\n  w int\n}\ndeclare graph Api {\n  Count int\n  func Run(x int) bool\n}\n",
		"Other.fcc": "define SharedName: int\n",
		"Third.fcc": "define SharedName: string\n",
	})
	project := []source.File{
		srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\nimport \"Other.fcc\" as Other\nimport \"Third.fcc\" as Third\nimport \"StdLibrary.fcc\" as StdLibrary\ngraph Main {\n}\n"),
		srcFile(2, "hdr.fcc", "define Local: int\n"),
	}
	ix, diags := Build(gen, project)
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	// Tuple/component via qualified imports.
	if res := ix.ResolveType(fid, "Game", "Point"); !res.Found || res.Symbol.ID.Kind != KindTuple || len(res.Symbol.Fields) != 2 {
		t.Fatalf("Point resolution=%+v", res)
	}
	if res := ix.ResolveType(fid, "Game", "Box"); !res.Found || res.Symbol.ID.Kind != KindComponent {
		t.Fatalf("Box resolution=%+v", res)
	}
	// Declare-graph members registered under owner.
	if res := ix.ResolveCallable(fid, "Game", "Run"); !res.Found {
		t.Fatalf("declare-graph func Run must resolve via Game, got %+v", res)
	}
	// Mirror API via qualified StdLibrary import (wire-only symbol
	// joined with the header signature in the same module).
	if res := ix.ResolveCallable(fid, "StdLibrary", "NativePrint"); !res.Found {
		t.Fatalf("StdLibrary.NativePrint resolution=%+v", res)
	}
	// Same type name from two imports is ambiguous unqualified.
	res := ix.ResolveType(fid, "", "SharedName")
	if !res.Ambiguous || len(res.Candidates) != 2 {
		t.Fatalf("SharedName resolution=%+v, want ambiguous x2", res)
	}
	// Qualified miss and unknown qualifier do not resolve.
	if res := ix.ResolveType(fid, "Game", "Nope"); res.Found {
		t.Fatalf("Game.Nope must not resolve")
	}
	if res := ix.ResolveType(fid, "NoSuchAlias", "Point"); res.Found {
		t.Fatalf("unknown qualifier must not resolve")
	}
	// Project header decl resolves from its own file.
	hfid, ok := ix.ProjectFileID("hdr.fcc")
	if !ok {
		t.Fatalf("hdr.fcc not indexed")
	}
	if res := ix.ResolveType(hfid, "", "Local"); !res.Found {
		t.Fatalf("Local resolution=%+v", res)
	}
	// Lookup misses.
	if _, ok := ix.Lookup(SymbolID{Tier: TierProject, Module: "nope", Kind: KindType, Name: "X"}); ok {
		t.Fatalf("lookup miss must be false")
	}
	if _, ok := ix.File(contract.FileID(99999)); ok {
		t.Fatalf("file miss must be false")
	}
	if ix.ResolveType(contract.FileID(99999), "", "int").Found {
		t.Fatalf("unknown file must not resolve")
	}
}

func TestClassifyAliasParenIntersection(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "alias Both = (int | float) & string\nenum Tint {\n  A = 1\n}\nenum Sname {\n  A = \"x\"\n}\n",
	})
	ix, diags := Build(gen, []source.File{srcFile(1, "main.fcg",
		"import \"Game.fcc\" as Game\ngraph Main {\n}\n")})
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	dt := func(name string) ast.DomainType {
		return ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: name}}
	}
	info := ix.Classify(fid, dt("Both"))
	if info.Class != ClassAlias || info.AliasOp != ast.AliasAnd {
		t.Fatalf("Both classify=%+v", info)
	}
	if got := ix.Classify(fid, dt("Tint")); got.Scalar != 3 && got.Name != "Tint" {
		t.Fatalf("Tint classify=%+v", got)
	}
	if !ix.IsKnownType(fid, dt("Tint")) || !ix.IsKnownType(fid, dt("Sname")) {
		t.Fatalf("enums must be known types")
	}
	// Func-type classify and zero-value semantics.
	fnInfo := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeFunc, Func: &ast.FuncTypeRef{}}})
	if fnInfo.Class != ClassFunc || !fnInfo.HasZeroValue() {
		t.Fatalf("func classify=%+v", fnInfo)
	}
	if ix.Classify(fid, dt("Tint")).ZeroIsNil() {
		t.Fatalf("enum zero is scalar zero, not nil")
	}
}

func TestRegistryFuncPointEventsAndCycle(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "define Callback: func(x int) bool\nevent ReadySignal(player int)\nalias Loop = Loop\n",
	})
	project := []source.File{
		srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\ngraph Main {\n  title string = \"t\"\n  event Host.Ping(x int) {\n  }\n}\n"),
	}
	ix, diags := Build(gen, project)
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	// Func-point define registers as a func type.
	res := ix.ResolveType(fid, "Game", "Callback")
	if !res.Found || res.Symbol.Sig == nil {
		t.Fatalf("Callback resolution=%+v", res)
	}
	info := ix.Classify(fid, ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: "Callback"}})
	if info.Class != ClassFunc {
		t.Fatalf("Callback classify=%+v, want func", info)
	}
	// Header event resolves as callable-kind event.
	if res := ix.ResolveCallable(fid, "Game", "ReadySignal"); !res.Found {
		t.Fatalf("ReadySignal resolution=%+v", res)
	}
	// Graph field + listener registered under graph owner.
	for _, s := range ix.Symbols() {
		if s.ID.Kind == KindField && s.ID.Name == "title" && s.ID.Owner == "Main" {
			goto fieldOK
		}
	}
	t.Fatalf("graph field title not registered")
fieldOK:
	// Alias cycle classifies unknown without hanging.
	loop := ix.Classify(fid, ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: "Loop"}})
	if loop.Class != ClassUnknown {
		t.Fatalf("cyclic alias classify=%+v, want unknown", loop)
	}
	// String() coverage for tiers/kinds and zero values.
	if TierProject.String() == "" || Tier(99).String() == "" || KindField.String() == "" || Kind(99).String() == "" {
		t.Fatalf("tier/kind String() incomplete")
	}
	if CarrierColor.String() != "Color" || CarrierUnknown.String() == "" {
		t.Fatalf("carrier String() incomplete")
	}
}

func TestEditorMirrorMergeAndNominalBase(t *testing.T) {
	mirrorJSON := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[
		{"ID":0,"Name":"object","Props":null},{"ID":2,"Name":"bool","Props":null},
		{"ID":3,"Name":"int","Props":null},{"ID":4,"Name":"float","Props":null},
		{"ID":5,"Name":"string","Props":null},{"ID":900,"Name":"Token","Props":null}
	],"APIs":[]}}]}`
	m, err := toolchain.ParseMirror([]byte(mirrorJSON))
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	editorMirror, err := toolchain.ParseEditorSnapshot([]byte(`{"NameSpace":{"Name":"AAAA","UIDSeed":100074},"FileSpaces":[{"Path":"EditorGenLib.fcc","Symbol":{
		"Enums":[{"Name":"EResKeySprite","ID":73732,"Items":[{"Name":"BOX","Value":"BOX"}]}],
		"Components":[{"Name":"Widget","ID":41,"Props":[{"Name":"Title","ID":100006}]}]
	}}]}`), toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatalf("editor snapshot: %v", err)
	}
	lib := srcFile(2, "libs/Game.fcc", "define Token: string\n[element Token]\nenum EResUI {\n  OverviewUI\n}\n")
	editorLib := srcFile(3, "editor/EditorGenLib.fcc", "enum EResKeySprite {\n  BOX\n}\n")
	gen := toolchain.NewGenerationFull("test", nil, m,
		[]source.File{lib}, []source.File{editorLib}, "stable:test", editorMirror)
	project := []source.File{
		srcFile(1, "main.fcg", "import \"Game.fcc\" as Game\ngraph Main {\n}\n"),
	}
	ix, diags := Build(gen, project)
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	// Snapshot string value merged into the bare header member:
	// carrier is string, so the member assigns to string.
	res := ix.ResolveType(fid, "", "EResKeySprite")
	if !res.Found || res.Symbol.ID.Kind != KindEnum {
		t.Fatalf("EResKeySprite resolution=%+v", res)
	}
	carrier, ok := EnumCarrier(res.Symbol.EnumMembers)
	if !ok || carrier != CarrierString {
		t.Fatalf("carrier=%v ok=%v want string", carrier, ok)
	}
	info := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Name: "EResKeySprite"}})
	strInfo := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Name: "string"}})
	if !ix.StrictAssignable(info, strInfo) {
		t.Fatalf("string-carrier enum must assign to string")
	}
	// Enum element type: EResUI value assigns to its element Token
	// type via the [element Token] clause, and nominal base makes
	// Token string-compatible through the lib define.
	elemRes := ix.ResolveType(fid, "Game", "EResUI")
	if !elemRes.Found || elemRes.Symbol.ElementType == nil {
		t.Fatalf("EResUI element type resolution=%+v", elemRes)
	}
	eresInfo := ix.Classify(fid, ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: "EResUI"}})
	tokenQualified := ix.Classify(fid, ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: "Token"}})
	if !ix.StrictAssignable(eresInfo, tokenQualified) {
		t.Fatalf("[element Token] enum must assign to its element type")
	}
	tokenInfo := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Name: "Token"}})
	if ix.StrictAssignable(strInfo, tokenInfo) {
		t.Fatalf("string variable must not assign to Token (D-10: reverse nominal is literal-only in V1)")
	}
	if !ix.StrictAssignable(tokenInfo, strInfo) {
		t.Fatalf("Token must assign to string via nominal parents")
	}
}

func TestEnumCarrier(t *testing.T) {
	lit := func(kind ast.LiteralKind, text string) *ast.LiteralExpr {
		return &ast.LiteralExpr{Kind: kind, Text: text}
	}
	cases := []struct {
		name    string
		members []ast.EnumMember
		want    CarrierKind
		ok      bool
	}{
		{"int", []ast.EnumMember{{Value: lit(ast.LitInt, "1")}, {Value: lit(ast.LitInt, "2")}}, CarrierInt, true},
		{"negative", []ast.EnumMember{{Value: &ast.UnaryExpr{Op: ast.OpNeg, Value: lit(ast.LitInt, "1")}}}, CarrierInt, true},
		{"string", []ast.EnumMember{{Value: lit(ast.LitString, "\"a\"")}}, CarrierString, true},
		{"color", []ast.EnumMember{{Value: lit(ast.LitColor, "#FF0000")}}, CarrierColor, true},
		{"mixed", []ast.EnumMember{{Value: lit(ast.LitInt, "1")}, {Value: lit(ast.LitString, "\"a\"")}}, CarrierUnknown, false},
		{"empty", nil, CarrierInt, true},
		{"novalue", []ast.EnumMember{{}}, CarrierInt, true},
		{"bool", []ast.EnumMember{{Value: lit(ast.LitBool, "true")}}, CarrierBool, true},
		{"float", []ast.EnumMember{{Value: lit(ast.LitFloat, "1.5")}}, CarrierFloat, true},
		{"vector", []ast.EnumMember{{Value: &ast.VectorLitExpr{Head: "Vector3"}}}, CarrierVector, true},
		{"vector_mixed_head", []ast.EnumMember{{Value: &ast.VectorLitExpr{Head: "Vector3"}}, {Value: &ast.VectorLitExpr{Head: "Vector2"}}}, CarrierUnknown, false},
		{"bool_mixed_int", []ast.EnumMember{{Value: lit(ast.LitBool, "true")}, {Value: lit(ast.LitInt, "1")}}, CarrierUnknown, false},
	}
	for _, tc := range cases {
		got, ok := EnumCarrier(tc.members)
		if got != tc.want || ok != tc.ok {
			t.Fatalf("%s: carrier=%v ok=%v, want %v/%v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func TestClassifyAndSameType(t *testing.T) {
	gen := testGen(t, map[string]string{
		"Game.fcc": "alias NumberLike = int | float\nenum E {\n  A = 1\n}\n",
	})
	ix, diags := Build(gen, []source.File{srcFile(1, "main.fcg",
		"import \"Game.fcc\" as Game\ngraph Main {\n}\n")})
	if len(diags) != 0 {
		t.Fatalf("diags: %+v", diags)
	}
	fid, _ := ix.ProjectFileID("main.fcg")
	qualified := ast.DomainType{Qualifier: "Game", Type: ast.TypeRef{Name: "NumberLike"}}
	info := ix.Classify(fid, qualified)
	if info.Class != ClassAlias || info.AliasOp != ast.AliasOr || len(info.Alternatives) != 2 {
		t.Fatalf("alias classify=%+v", info)
	}
	if !ix.IsKnownType(fid, ast.DomainType{Type: ast.TypeRef{Name: "int"}}) {
		t.Fatalf("int must be known")
	}
	if ix.IsKnownType(fid, ast.DomainType{Type: ast.TypeRef{Name: "NoSuchType"}}) {
		t.Fatalf("unknown name must not be known")
	}
	gen1 := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List",
		Args: []ast.DomainType{{Type: ast.TypeRef{Name: "int"}}}}})
	gen2 := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List",
		Args: []ast.DomainType{{Type: ast.TypeRef{Name: "int"}}}}})
	if !SameType(gen1, gen2) {
		t.Fatalf("List<int> must equal itself: %+v vs %+v", gen1, gen2)
	}
	if gen1.ZeroIsNil() != true {
		t.Fatalf("List zero must be nil")
	}
	// Spelling is not identity: a named type without a symbol must
	// never compare equal to a resolved one (vector-literal heads
	// attach their symbol via classify at construction instead).
	resolved := ix.Classify(fid, ast.DomainType{Type: ast.TypeRef{Name: "E"}})
	unresolved := TypeInfo{Class: ClassNamed, Name: "E"}
	if resolved.Symbol == nil {
		t.Fatalf("enum E must resolve to a symbol: %+v", resolved)
	}
	if SameType(resolved, unresolved) || SameType(unresolved, resolved) {
		t.Fatalf("unresolved spelling must not equal resolved identity")
	}
}
