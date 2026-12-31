package sema

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// fixture for sema-registry. The
// scenarios pin declarations.go semantics
// against the on-disk corpus layout: project/ + builtin/ +
// editor/ under testdata/corpus_v1/sema-registry. Builtin and
// editor module paths are bare library filenames, matching how
// Generation.Libs/EditorLibs are keyed.

func parseFixture(t *testing.T, paths ...string) []*ast.File {
	t.Helper()
	// package dir: internal/sema -> compiler root is../..
	return parseFixtureAt(t, filepath.Join("..", "..", "testdata", "corpus_v1", "sema-registry"), paths...)
}

func parseFixtureAt(t *testing.T, root string, paths ...string) []*ast.File {
	t.Helper()
	files := make([]*ast.File, 0, len(paths))
	for _, p := range paths {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
		if err != nil {
			t.Fatalf("read fixture %s: %v", p, err)
		}
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{
			ID:    contract.FileID(len(files) + 1),
			Path:  p,
			Bytes: b,
		}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("fixture %s must parse cleanly (file=%v diags=%d)", p, f != nil, len(bag.Items()))
		}
		files = append(files, f)
	}
	return files
}

func buildFixtureRegistry(t *testing.T) *Registry {
	t.Helper()
	project := parseFixture(t,
		"project/Main.fcg",
		"project/Helper.fcg",
		"project/Types.fcc",
		"project/AmbA.fcc",
		"project/AmbB.fcc",
		"project/DupAlias.fcg",
		"project/Escape.fcg",
	)
	builtin := parseFixture(t,
		"builtin/StdLibrary.fcc",
		"builtin/Shared.fcc",
	)
	editor := parseFixture(t, "editor/Shared.fcc")
	// Library modules are keyed by bare filename (how
	// Generation.Libs/EditorLibs paths look), not fixture dirs.
	for _, f := range append(builtin, editor...) {
		f.Path = filepath.Base(f.Path)
	}
	return Build(project, builtin, editor, nil)
}

// Import resolution: project-local paths join the importing
// file's directory; library basenames resolve editor-before-
// builtin;../.. escapes stay unresolved (zero Module).
func TestRegistryImportResolution(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")
	if main != (Module{Origin: OriginProject, Path: "project/Main.fcg"}) {
		t.Fatalf("main module = %+v", main)
	}
	byAlias := map[string]Module{}
	byName := map[string]Module{}
	for _, im := range reg.ImportsOf(main) {
		byAlias[im.Import.Alias] = im.Module
		byName[im.Import.Name] = im.Module
	}
	want := map[string]Module{
		"Core":   {Origin: OriginBuiltin, Path: "StdLibrary.fcc"},
		"Shared": {Origin: OriginEditor, Path: "Shared.fcc"},
		"Types":  {Origin: OriginProject, Path: "project/Types.fcc"},
		"A":      {Origin: OriginProject, Path: "project/AmbA.fcc"},
		"B":      {Origin: OriginProject, Path: "project/AmbB.fcc"},
	}
	for alias, wm := range want {
		if byAlias[alias] != wm {
			t.Errorf("import alias %q module = %+v, want %+v", alias, byAlias[alias], wm)
		}
	}
	if got := byName["Helper"]; got != (Module{Origin: OriginProject, Path: "project/Helper.fcg"}) {
		t.Errorf("part import Helper module = %+v", got)
	}

	esc := reg.SourceModule("project/Escape.fcg")
	imps := reg.ImportsOf(esc)
	if len(imps) != 1 || imps[0].Module.Path != "" {
		t.Fatalf("escape import must stay unresolved (zero Module), got %+v", imps)
	}
}

// Visibility: same module always; unqualified via an import
// whose Ident is empty or equals the name (part-import pin);
// qualified only via the unique alias binding.
func TestRegistryVisibility(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")
	helper := Module{Origin: OriginProject, Path: "project/Helper.fcg"}
	types := Module{Origin: OriginProject, Path: "project/Types.fcc"}

	if !reg.visible(helper, helper, "", "Helper") {
		t.Errorf("same-module must be visible")
	}
	if !reg.visible(main, helper, "", "Helper") {
		t.Errorf("part import Ident=Helper must make Helper visible")
	}
	if reg.visible(main, helper, "", "Other") {
		t.Errorf("part import Ident=Helper must hide other names")
	}
	if !reg.visible(main, types, "", "ScoreRank") {
		t.Errorf("library import (empty Ident) must make any name visible")
	}
	if reg.visible(helper, types, "", "ScoreRank") {
		t.Errorf("unimported module must not be visible")
	}
	if got := reg.qualifiedImport(main, "A", "Widget"); got != (Module{Origin: OriginProject, Path: "project/AmbA.fcc"}) {
		t.Errorf("QualifiedImport A.Widget = %+v", got)
	}
	dup := reg.SourceModule("project/DupAlias.fcg")
	if got := reg.qualifiedImport(dup, "Same", "Widget"); got.Path != "" {
		t.Errorf("duplicated alias must resolve to zero module, got %+v", got)
	}
}

// Resolve: two visible candidates are Ambiguous (never partially
// returned); a qualified name picks its module's declaration.
func TestRegistryResolveAmbiguity(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")

	res := reg.resolve(main, OriginProject, KindComponent, "Widget", false)
	if res.Status != LookupAmbiguous || len(res.Candidates) != 2 {
		t.Fatalf("unqualified Widget = %+v (candidates %d), want Ambiguous/2", res.Status, len(res.Candidates))
	}
	res = reg.resolve(main, OriginProject, KindComponent, "A.Widget", false)
	if res.Status != LookupFound {
		t.Fatalf("qualified A.Widget = %+v, want Found", res.Status)
	}
	if res.Symbol.ID.Module.Path != "project/AmbA.fcc" || res.Symbol.ID.Name != "Widget" ||
		res.Symbol.ID.Kind != KindComponent || res.Symbol.ID.Module.Origin != OriginProject {
		t.Fatalf("qualified symbol identity = %+v", res.Symbol.ID)
	}
}

// Prelude is a per-call fallback, not a
// name table: an unimported builtin enum resolves only when the
// caller allows prelude, and never through a qualifier. From a
// PROJECT module the builtin-enum fallback is gated off
// entirely (stock requires importing the owning module), while
// from a builtin module it still applies.
func TestRegistryPreludeFallback(t *testing.T) {
	reg := buildFixtureRegistry(t)
	types := reg.SourceModule("project/Types.fcc") // does not import StdLibrary

	res := reg.resolve(types, OriginBuiltin, KindEnum, "ScoreKind", true)
	if res.Status != LookupNotFound {
		t.Fatalf("project-module prelude enum = %+v, want NotFound (import required)", res.Status)
	}
	builtin := reg.SourceModule("StdLibrary.fcc")
	res = reg.resolve(builtin, OriginBuiltin, KindEnum, "ScoreKind", true)
	if res.Status != LookupFound {
		t.Fatalf("builtin-origin prelude enum = %+v, want Found", res.Status)
	}
	res = reg.resolve(types, OriginBuiltin, KindEnum, "ScoreKind", false)
	if res.Status != LookupNotFound {
		t.Fatalf("strict enum = %+v, want NotFound", res.Status)
	}
	res = reg.resolve(types, OriginBuiltin, KindEnum, "Core.ScoreKind", true)
	if res.Status != LookupNotFound {
		t.Fatalf("qualified prelude must not fall back, got %+v", res.Status)
	}
}

// Kind mapping + member indexing + source-module precedence
// (Project > Editor > Builtin for a colliding path string).
func TestRegistryKindsAndMembers(t *testing.T) {
	reg := buildFixtureRegistry(t)

	if got := len(reg.Entries(KindEnum, "ScoreRank")); got != 1 {
		t.Errorf("Entries(enum ScoreRank) = %d, want 1", got)
	}
	if got := len(reg.Entries(KindComponent, "SharedComp")); got != 2 {
		t.Errorf("Entries(component SharedComp) = %d, want 2 (builtin+editor)", got)
	}
	if got := len(reg.Entries(KindFuncPoint, "RankFunc")); got != 1 {
		t.Errorf("Entries(funcpoint RankFunc) = %d, want 1", got)
	}
	if got := len(reg.Entries(KindTuple, "ScorePair")); got != 1 {
		t.Errorf("Entries(tuple ScorePair) = %d, want 1", got)
	}
	if got := reg.SourceModule("Shared.fcc"); got.Origin != OriginEditor {
		t.Errorf("SourceModule(Shared.fcc) origin = %v, want Editor over Builtin", got.Origin)
	}

	main := reg.SourceModule("project/Main.fcg")
	res := reg.resolve(main, OriginProject, KindGraph, "Helper", false)
	if res.Status != LookupFound {
		t.Fatalf("Helper graph = %+v, want Found", res.Status)
	}
	members := reg.membersOf(res.Symbol.ID)
	kinds := map[Kind]int{}
	for _, m := range members {
		kinds[m.ID.Kind]++
	}
	if kinds[KindField] != 2 || kinds[KindFunc] != 1 {
		t.Fatalf("Helper members kinds = %v, want 2 fields + 1 func", kinds)
	}
	for _, m := range members {
		if m.ID.Owner != "Helper" {
			t.Errorf("member %+v owner must be Helper", m.ID)
		}
	}
}

// Tuple/component fields register as members of their decl.
func TestRegistryTupleComponentMembers(t *testing.T) {
	reg := buildFixtureRegistry(t)
	main := reg.SourceModule("project/Main.fcg")
	for _, tc := range []struct {
		kind Kind
		name string
		want int
	}{
		{KindTuple, "ScorePair", 2},
		{KindComponent, "ScoreView", 2},
	} {
		res := reg.resolve(main, OriginProject, tc.kind, "Types."+tc.name, false)
		if res.Status != LookupFound {
			t.Fatalf("%s resolve = %+v, want Found", tc.name, res.Status)
		}
		if got := len(reg.membersOf(res.Symbol.ID)); got != tc.want {
			t.Errorf("%s members = %d, want %d", tc.name, got, tc.want)
		}
	}
}

// Enum iota spellings: every declared value has a stable string
// form (SymbolID.String is allocator-identity material).
func TestRegistryStringForms(t *testing.T) {
	origins := map[Origin]string{
		OriginProject: "project", OriginBuiltin: "builtin",
		OriginEditor: "editor", Origin(0): "unknown",
	}
	for o, want := range origins {
		if o.String() != want {
			t.Errorf("Origin(%d).String() = %q, want %q", o, o.String(), want)
		}
	}
	kinds := map[Kind]string{
		KindType: "type", KindEnum: "enum", KindAlias: "alias",
		KindFuncPoint: "funcpoint", KindTuple: "tuple",
		KindComponent: "component", KindGraph: "graph",
		KindFunc: "func", KindEvent: "event",
		KindField: "field",
		Kind(0):   "unknown",
	}
	for k, want := range kinds {
		if k.String() != want {
			t.Errorf("Kind(%d).String() = %q, want %q", k, k.String(), want)
		}
	}
	statuses := map[LookupStatus]string{
		LookupFound: "found", LookupAmbiguous: "ambiguous",
		LookupNotFound: "not_found",
	}
	for s, want := range statuses {
		if s.String() != want {
			t.Errorf("LookupStatus(%d).String() = %q, want %q", s, s.String(), want)
		}
	}
	id := SymbolID{Module: Module{Origin: OriginProject, Path: "project/Types.fcc"}, Kind: KindComponent, Name: "ScoreView"}
	if id.String() != "project/project/Types.fcc/component/ScoreView" {
		t.Errorf("SymbolID.String() = %q", id.String())
	}
	id.Owner = "Outer"
	if id.String() != "project/project/Types.fcc/component/Outer.ScoreView" {
		t.Errorf("owned SymbolID.String() = %q", id.String())
	}
}

// Inline AST scenarios for branches the fixture files cannot
// express: absolute and./Assets/ import targets, unquoted raw
// paths, declare-graph members, nil/unknown decls, unknown
// source-module fallback.
func TestRegistryImportPathEdges(t *testing.T) {
	mk := func(path string, imports ...*ast.ImportDecl) *ast.File {
		return &ast.File{Path: path, Imports: imports}
	}
	main := mk("project/Main.fcg",
		&ast.ImportDecl{Lib: true, Path: `"./Assets/Lib.fcc"`, Alias: "Lib"},
		&ast.ImportDecl{Lib: true, Path: `"/abs/Lib.fcc"`, Alias: "Abs"},
		&ast.ImportDecl{Lib: true, Path: `Sibling.fcc`, Alias: "Sib"}, // unquoted fallback
	)
	reg := Build([]*ast.File{
		main,
		mk("Lib.fcc"),
		mk("project/Sibling.fcc"),
		nil, // skipped
		{Path: "project/Weird.fcc", HeaderDecls: []ast.Decl{&ast.GraphDecl{}}}, // unnamed: skipped
	}, nil, nil, nil)
	mod := reg.SourceModule("project/Main.fcg")
	byAlias := map[string]Module{}
	for _, im := range reg.ImportsOf(mod) {
		byAlias[im.Import.Alias] = im.Module
	}
	if got := byAlias["Lib"]; got.Path != "Lib.fcc" || got.Origin != OriginProject {
		t.Errorf("./Assets/ import = %+v, want project Lib.fcc", got)
	}
	if got := byAlias["Abs"]; got.Path != "" {
		t.Errorf("absolute import must stay unresolved, got %+v", got)
	}
	if got := byAlias["Sib"]; got.Path != "project/Sibling.fcc" {
		t.Errorf("unquoted import = %+v, want project/Sibling.fcc", got)
	}
	if got := reg.SourceModule("nope.fcg"); got != (Module{Origin: OriginProject, Path: "nope.fcg"}) {
		t.Errorf("unknown SourceModule = %+v, want project fallback", got)
	}
}

// Remaining branches: event-listener members, ambiguous
// prelude fallback (two builtin candidates), degenerate
// "./Assets/" target, and absolute importing-file paths.
func TestRegistryMoreBranches(t *testing.T) {
	enumFile := func(path, name string) *ast.File {
		return &ast.File{Path: path, HeaderDecls: []ast.Decl{
			&ast.EnumDecl{Name: ast.DomainType{Type: ast.TypeRef{Name: name}}},
		}}
	}
	g := &ast.File{Path: "project/G.fcg", Graph: &ast.GraphDecl{Name: "G", Body: []ast.Decl{
		&ast.EventListenerDecl{Segments: []string{"Seg", "Tick"}},
	}}}
	reg := Build([]*ast.File{g}, []*ast.File{
		enumFile("B1.fcc", "DupEnum"), enumFile("B2.fcc", "DupEnum"), enumFile("B3.fcc", "OtherEnum"),
	}, nil, nil)
	ents := reg.Entries(KindGraph, "G")
	members := reg.membersOf(ents[0].Symbol.ID)
	if len(members) != 1 || members[0].ID.Kind != KindEvent || members[0].ID.Name != "Seg.Tick" {
		t.Fatalf("listener member = %+v", members)
	}
	res := reg.resolve(reg.SourceModule("project/G.fcg"), OriginBuiltin, KindEnum, "DupEnum", true)
	if res.Status != LookupNotFound {
		t.Fatalf("project-module enum prelude = %+v (%d), want NotFound (import required)", res.Status, len(res.Candidates))
	}
	res = reg.resolve(reg.SourceModule("B3.fcc"), OriginBuiltin, KindEnum, "DupEnum", true)
	if res.Status != LookupAmbiguous || len(res.Candidates) != 2 {
		t.Fatalf("ambiguous prelude fallback = %+v (%d), want Ambiguous/2", res.Status, len(res.Candidates))
	}

	degenerate := Build([]*ast.File{
		{Path: "project/M.fcg", Imports: []*ast.ImportDecl{{Lib: true, Path: `"./Assets/"`, Alias: "Empty"}}},
		{Path: "/abs/Main.fcg", Imports: []*ast.ImportDecl{{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"}}},
		{Path: "/abs/Lib.fcc"},
	}, nil, nil, nil)
	m1 := degenerate.ImportsOf(degenerate.SourceModule("project/M.fcg"))
	if len(m1) != 1 || m1[0].Module.Path != "" {
		t.Errorf("./Assets/ bare target must stay unresolved, got %+v", m1)
	}
	m2 := degenerate.ImportsOf(degenerate.SourceModule("/abs/Main.fcg"))
	if len(m2) != 1 || m2[0].Module.Path != "" {
		t.Errorf("absolute importing path must stay unresolved, got %+v", m2)
	}
}

// TestPartialComponentMerge pins stock split components: one
// abstract declaration plus partial continuations in other
// builtin files are ONE component (e.g. Player x12 files,
// AnimationControllerAttachable abstract in StdLibrary.fcc +
// partial in Animation.fcc). They must index as a single
// canonical symbol with unioned fields, or every
// entity<Comp> type and view member breaks as ambiguous.
func TestPartialComponentMerge(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	base := parse(1, "StdLibrary.fcc", `
abstract component Foo {
    A int
}
`)
	part := parse(2, "Extra.fcc", `
partial component Foo {
    B int
}
`)
	graph := parse(3, "Assets/G.fcg", `
import "StdLibrary.fcc" as StdLibrary
import "Extra.fcc" as Extra
static graph G {
  func Run(e entity<Foo>) int {
    return e<Foo>.A + e<Foo>.B
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{graph}, []*ast.File{base, part}, nil, nil)
	ents := reg.Entries(KindComponent, "Foo")
	if len(ents) != 1 {
		t.Fatalf("component Foo entries = %d, want 1 merged canonical", len(ents))
	}
	members := reg.membersOf(ents[0].Symbol.ID)
	if len(members) != 2 {
		t.Fatalf("Foo members = %d, want unioned A+B", len(members))
	}
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("entity<Foo> view check diags: %v", res.Diags.Items())
	}
}

// Probe: GetChildByName(thisEntity<Entity>)
// must bind against a builtin entity<Entity> signature.
func TestProbeGetChildByName(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	lib := parse(1, "Lib.fcc", `
abstract component Entity {
}
func GetChildByName(parent entity<Entity>, name string) entity<Entity>
`)
	graph := parse(2, "Assets/G.fcg", `
import "Lib.fcc" as Lib

graph G {
  node entity<Entity>

  func Init() {
    node = GetChildByName(thisEntity<Entity>, "model")
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{graph}, []*ast.File{lib}, nil, nil)
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("probe diags: %v", res.Diags.Items())
	}
}

// TestEntityComponentBases pins entityComponentAssignable and
// canAssign rootEntityType: [combine Base] components assign to their base
// entity view transitively, entity<Entity> is the root view
// accepting every component view, and the reverse directions
// reject. Census driver: GetChildByName takes
// entity<Entity> while callers pass entity<UIWidget…>.
func TestEntityComponentBases(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	lib := parse(1, "Lib.fcc", `
component Entity {
    Tags List<string>
}
abstract component UIWidget {
    IsVisible bool
}
[combine UIWidget]
component UIWidgetImage {
    Sprite string
}
[combine UIWidgetImage]
component SpecialWidget {
    Glow bool
}
component Unrelated {
    X int
}
func GetChildByName(parent entity<Entity>, name string) entity<Entity>
func TakeWidget(w entity<UIWidget>)
`)
	graph := parse(2, "Assets/G.fcg", `
import "Lib.fcc" as Lib

graph G {
  node entity<Entity>
  img entity<UIWidgetImage>
  spec entity<SpecialWidget>
  unrel entity<Unrelated>

  func Init() {
    node = GetChildByName(thisEntity<UIWidgetImage>, "model")
    TakeWidget(img)
    TakeWidget(spec)
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{graph}, []*ast.File{lib}, nil, nil)
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("combine/root-entity check diags: %v", res.Diags.Items())
	}
	from := reg.SourceModule("Assets/G.fcg")
	entityOf := func(comp string) TypeHandle {
		return resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{
			Kind: ast.TypeGeneric, Name: "entity", Family: ast.FamilyEntity,
			Args: []ast.DomainType{namedType(comp)},
		}})
	}
	entE, entW, entImg, entSpec, entUnrel := entityOf("Entity"), entityOf("UIWidget"), entityOf("UIWidgetImage"), entityOf("SpecialWidget"), entityOf("Unrelated")
	cases := []struct {
		name       string
		want, got  TypeHandle
		assignable bool
	}{
		{"img->widget (direct combine)", entW, entImg, true},
		{"spec->widget (transitive combine)", entW, entSpec, true},
		{"spec->img (direct combine)", entImg, entSpec, true},
		{"img->root Entity", entE, entImg, true},
		{"unrel->root Entity", entE, entUnrel, true},
		{"widget->img (reverse reject)", entImg, entW, false},
		{"root->widget (reverse reject)", entW, entE, false},
		{"unrel->widget (unrelated reject)", entW, entUnrel, false},
	}
	for _, tc := range cases {
		if got := fitsType(reg, tc.want, tc.got, false); got != tc.assignable {
			t.Errorf("%s: Assignable=%v, want %v", tc.name, got, tc.assignable)
		}
	}
	if !fitsType(reg, entityOf("Entity"), resolveOK(t, reg, from, namedType("entity")), false) {
		t.Errorf("bare entity must assign to entity<Entity> (rootEntityType both sides)")
	}
}

// TestEntityGraphAliasArg pins graphImport in type
// position: entity<Alias> / postfix e<Alias> where Alias is
// an import alias whose graph name differs from the alias
// (census shape: import "../UI/Server_HudManager.fcg" as
// HudManager; player<HudManager>.Ping). The graph resolves
// through the alias to its module, instance tried before
// static.
func TestEntityGraphAliasArg(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	other := parse(1, "Assets/Server_HudManager.fcg", `
graph HudImpl {
  func Ping() int {
    return 1
  }
}
`)
	// Stock probe 2026-12-30: entity<GraphAlias> as a type
	// is TypeUndefined (param included); only the postfix
	// selector p<HudManager>.Ping on a bare entity binds.
	main := parse(2, "Assets/Main.fcg", `
import "./Server_HudManager.fcg" as HudManager

graph Main {
  func Run(p entity) int {
    var a int = p<HudManager>.Ping()
    return a
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	files := []*ast.File{other, main}
	reg := Build(files, nil, nil, nil)
	res := CheckProgram(reg, files, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("entity<graph-alias> check diags: %v", res.Diags.Items())
	}
}

// TestCrossGraphUntypedField pins initializer inference for
// cross-graph field reads (census fish-it shape: static graph
// Config { Bait = Map<int, BaitTuple>{}; } read as
// Config.Bait elsewhere). Own-graph fields already infer in
// checkFieldDecl; other-graph fields must infer on demand
// through the checker regardless of file check order.
func TestCrossGraphUntypedField(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	// Caller sorts before the config file: on-demand inference
	// must not depend on check order.
	caller := parse(1, "Assets/ACaller.fcg", `
import "./ZConfig.fcg" as Config

graph Caller {
  func Total(k int) int {
    var m = Config.Bait
    var n int = Config.Count
    var s string = m[k]
    return n + k + (s as int)
  }
}
`)
	config := parse(2, "Assets/ZConfig.fcg", `
static graph Config {
  Bait = Map<int, string>{}
  Count = 3
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	files := []*ast.File{caller, config}
	reg := Build(files, nil, nil, nil)
	res := CheckProgram(reg, files, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("cross-graph untyped field diags: %v", res.Diags.Items())
	}
}

// TestDeclareGraphFieldType pins declare-graph property
// types (census shape: EditorGenLib `declare static graph
// Res { Sprite Map<...> }` read via part import
// `import Res from "EditorGenLib.fcc"`). The declared type
// lives in the parsed editor source; GraphFieldType must
// read DeclarePropDecl members, not only GraphDecl fields.
func TestDeclareGraphFieldType(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	editor := parse(1, "EditorGenLib.fcc", `
declare static graph Res {
    Sprite Map<string, int>
    Title string
}
`)
	caller := parse(2, "Assets/G.fcg", `
import Res from "EditorGenLib.fcc"

graph G {
  func Total(k string) int {
    var m = Res.Sprite
    var s string = Res.Title
    return m[k] + (s as int)
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{caller}, nil, []*ast.File{editor}, nil)
	res := CheckProgram(reg, []*ast.File{caller}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("declare-graph field diags: %v", res.Diags.Items())
	}
}

// TestCrossOriginComponentMembers pins stock component
// identity across tiers: EditorGenLib's partial Player and
// the builtin Player (with [combine] on its main part) are
// one component — editor-added fields and builtin fields
// both visible on entity<Player>, and the combine base
// assignable (census shapes: player<Player>.UserUID x319,
// anim.PlayAnimation(entity<Player>) in fish-it).
func TestCrossOriginComponentMembers(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	builtin := parse(1, "Lib.fcc", `
abstract component Attachable {
    State string
}
[combine Attachable]
component Player {
    UserUID int
}
func Touch(p entity<Player>)
func TouchBase(p entity<Attachable>)
`)
	editor := parse(2, "EditorGenLib.fcc", `
partial component Player {
    AllDataLoaded bool
}
`)
	graph := parse(3, "Assets/G.fcg", `
import "Lib.fcc" as Lib
import "EditorGenLib.fcc" as EditorLib

graph G {
  func Run(p entity<Player>) int {
    Touch(p)
    TouchBase(p)
    var u int = p<Player>.UserUID
    var ok bool = p<Player>.AllDataLoaded
    if ok {
      return u
    }
    return 0
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{graph}, []*ast.File{builtin}, []*ast.File{editor}, nil)
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("cross-origin component diags: %v", res.Diags.Items())
	}
}

// TestComponentIndexSingleSource pins Pattern A: component
// field/platform/base lookup unions across same-named cross-origin
// parts through one Registry owner (no checker-side union).
func TestComponentIndexSingleSource(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	builtin := parse(1, "Lib.fcc", `
[combine Base]
component Player {
    [platform_server]
    HP int
}
component Base {}
`)
	editor := parse(2, "EditorGenLib.fcc", `
partial component Player {
    Name string
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	reg := Build(nil, []*ast.File{builtin}, []*ast.File{editor}, nil)
	entries := reg.Entries(KindComponent, "Player")
	if len(entries) != 2 {
		t.Fatalf("expected 2 Player parts, got %d", len(entries))
	}
	editorOwner := entries[0].Symbol.ID
	builtinOwner := entries[0].Symbol.ID
	for _, e := range entries {
		if e.Symbol.ID.Module.Origin == OriginEditor {
			editorOwner = e.Symbol.ID
		}
		if e.Symbol.ID.Module.Origin == OriginBuiltin {
			builtinOwner = e.Symbol.ID
		}
	}
	declOwner, fd, ok := reg.fieldDecl(editorOwner, "HP")
	if !ok || fd == nil {
		t.Fatalf("FieldDecl must find builtin HP from editor owner")
	}
	if declOwner.Module.Origin != OriginBuiltin {
		t.Fatalf("HP declaring owner origin = %v, want builtin", declOwner.Module.Origin)
	}
	if p := reg.fieldPlatform(editorOwner, "HP"); p != PlatformServer {
		t.Fatalf("FieldPlatform(HP) = %v, want server", p)
	}
	if _, _, ok := reg.fieldDecl(builtinOwner, "Name"); !ok {
		t.Fatalf("FieldDecl must find editor Name from builtin owner")
	}
	bases := reg.componentBases("Player")
	if len(bases) != 1 {
		t.Fatalf("ComponentBases(Player) = %d, want 1", len(bases))
	}
}

// TestPhase8ClusterBatch pins four census-rooted behaviors:
// event listeners are async contexts (bindFunctionBody
// listener async=true: wait + plain async calls bind), a
// headed tuple literal keeps its head type when the expected
// type is a non-tuple (object param), nil writes to graph
// fields, and nil binds to an object parameter.
func TestRegistryClusterBatch(t *testing.T) {
	bag := &contract.Bag{}
	parse := func(id int, path, src string) *ast.File {
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil {
			t.Fatalf("parse %s failed", path)
		}
		return f
	}
	lib := parse(1, "Lib.fcc", `
async func WaitSome(ms int)
func AppendAny(target List<object>, value object)
event OnTick()
tuple Pair {
    A int = 0
    B int = 0
}
`)
	graph := parse(2, "Assets/G.fcg", `
import "Lib.fcc" as Lib

graph G {
  items List<int>
  single Pair

  event OnTick() {
    wait WaitSome(10)
    WaitSome(20)
  }

  func Run() {
    items = nil
    single = Pair{}
    var xs List<object> = List<object>{}
    AppendAny(xs, Pair{A = 1, B = 2})
    AppendAny(xs, nil)
    AppendAny(xs, single)
  }
}
`)
	if bag.HasErrors() {
		t.Fatalf("parse diags: %v", bag.Items())
	}
	reg := Build([]*ast.File{graph}, []*ast.File{lib}, nil, nil)
	res := CheckProgram(reg, []*ast.File{graph}, PlatformGate{})
	if res.Diags.HasErrors() {
		t.Fatalf("cluster batch diags: %v", res.Diags.Items())
	}
}

func TestRegistryDeclareGraphMembers(t *testing.T) {
	f := &ast.File{Path: "Ext.fcc", HeaderDecls: []ast.Decl{
		&ast.DeclareGraphDecl{Name: "Ext", Body: []ast.DeclareMember{
			&ast.DeclarePropDecl{Name: "Displayed"},
			&ast.DeclareFuncDecl{Name: "Refresh"},
		}},
	}}
	reg := Build([]*ast.File{f}, nil, nil, nil)
	ents := reg.Entries(KindGraph, "Ext")
	if len(ents) != 1 {
		t.Fatalf("Entries(graph Ext) = %d, want 1", len(ents))
	}
	members := reg.membersOf(ents[0].Symbol.ID)
	if len(members) != 2 || members[0].ID.Kind != KindField || members[1].ID.Kind != KindFunc {
		t.Fatalf("declare members = %+v", members)
	}
}
