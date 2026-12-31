package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
)

func buildTestRegistry(t *testing.T) *sema.Registry {
	t.Helper()
	header := sema.Input{Path: "Header.fcc", Bytes: []byte(`
enum Score { Unknown = -1  A = 5  B = "bee" }
component Monster { HP int  [readonly] HostTeam entity<Team> }
`)}
	graph := sema.Input{Path: "Graph.fcg", Bytes: []byte(`
[platform_server]
static graph ServerOnly { Count int = 0 }
`)}
	editorLib := sema.Input{Path: "EditorGenLib.fcc", Bytes: []byte(`
enum EResKeyPrefab { FxAbyssFrostBody = "FX_ABYSS" }
`)}
	editorSym := sema.Input{Path: "EditorGenSymbol.json", Bytes: []byte(
		`{"FileSpaces":[{"Symbol":{"Enums":[{"Name":"EResKeyPrefab","ID":22508,"Items":[{"Name":"FxAbyssFrostBody","Value":"FX_ABYSS"}]}]}}]}`)}
	implicit := map[string]map[string]dialect.ImplicitEnumValue{
		"AIType": {"DrillZombie": {Integer: 12, LocalType: 282}},
	}
	ix, err := sema.BuildRegistry(nil, implicit, nil, []sema.Input{editorLib, editorSym}, []sema.Input{header, graph}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func TestRegistryEnumDecodingTyped(t *testing.T) {
	ix := buildTestRegistry(t)
	a := ix.EnumItems["Score"]["A"]
	if a.Kind != sema.ElementInt || a.Int != 5 {
		t.Fatalf("Score.A = %+v, want ElementInt 5", a)
	}
	neg := ix.EnumItems["Score"]["Unknown"]
	if neg.Kind != sema.ElementInt || neg.Int != -1 {
		t.Fatalf("Score.Unknown = %+v, want ElementInt -1", neg)
	}
	b := ix.EnumItems["Score"]["B"]
	if b.Kind != sema.ElementString || b.Str != "bee" {
		t.Fatalf("Score.B = %+v, want ElementString bee", b)
	}
}

func TestRegistryEditorGenSnapshot(t *testing.T) {
	ix := buildTestRegistry(t)
	if ix.EditorTypes["EResKeyPrefab"] != 22508 {
		t.Fatalf("EditorTypes[EResKeyPrefab] = %d, want 22508", ix.EditorTypes["EResKeyPrefab"])
	}
	str, _, found := ix.EnumWitness("EResKeyPrefab", "FxAbyssFrostBody")
	if !found || str != "FX_ABYSS" {
		t.Fatalf("EnumWitness EResKeyPrefab = %q found=%v", str, found)
	}
}

func TestRegistryImplicitFallback(t *testing.T) {
	ix := buildTestRegistry(t)
	v, ok := ix.ImplicitEnum("AIType", "DrillZombie")
	if !ok || v.Integer != 12 || v.LocalType != 282 {
		t.Fatalf("ImplicitEnum = %+v ok=%v", v, ok)
	}
	if _, _, found := ix.EnumWitness("AIType", "DrillZombie"); !found {
		t.Fatal("EnumWitness must resolve implicit integer members (empty string, found)")
	}
}

func TestRegistryPropertyRefAndPlatform(t *testing.T) {
	ix := buildTestRegistry(t)
	pr, ok := ix.PropertyType("Monster", "HostTeam")
	if !ok || !pr.ReadOnly {
		t.Fatalf("HostTeam PropertyRef = %+v ok=%v, want readonly", pr, ok)
	}
	hp, ok := ix.PropertyType("Monster", "HP")
	if !ok || hp.ReadOnly {
		t.Fatalf("HP PropertyRef = %+v ok=%v, want mutable", hp, ok)
	}
	found := false
	for _, ref := range ix.Decls["ServerOnly"] {
		if ref.Platform == sema.PlatformServer {
			found = true
		}
	}
	if !found {
		t.Fatalf("ServerOnly graph decl missing platform_server restriction: %+v", ix.Decls["ServerOnly"])
	}
}

func TestRegistryVisibleExternal(t *testing.T) {
	ix := buildTestRegistry(t)
	if !ix.Visible("Header.fcc", "Score") {
		t.Fatal("Score should be visible from its own header module")
	}
	if !ix.Visible("Graph.fcg", "EResKeyPrefab") {
		t.Fatal("EditorGen enum should be ambient-visible")
	}
	if ix.Visible("Graph.fcg", "Score") {
		t.Fatal("Score (different module, no import) must not be visible from Graph.fcg")
	}
	if !ix.External(sema.OriginHeader, sema.DeclEnum, "Score") {
		t.Fatal("External(Header, DeclEnum, Score) = false")
	}
	if ix.External(sema.OriginProject, sema.DeclEnum, "Score") {
		t.Fatal("External(Project, DeclEnum, Score) must be false")
	}
}

// Structured generic args from the parser feed ParseTypeRef directly
// (GRAMMAR §9.2), including nesting.
func TestParseTypeRefStructuredGenerics(t *testing.T) {
	src := "define Nested: List<List<int>>\ndefine Pair: Map<string, Vector3>\n"
	f, diags := parser.Parse([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("parse: %+v", diags)
	}
	ix := aliasTestIndex()
	ix.Types["string"] = sema.TypeInfo{Name: "string", Storage: "string"}
	ix.Types["Vector3"] = sema.TypeInfo{Name: "Vector3", Storage: "Vector3"}
	var nested, pair ast.TypeRef
	for _, d := range f.Decls {
		if dd, ok := d.(*ast.DefineDecl); ok {
			switch dd.Name {
			case "Nested":
				nested = dd.Target
			case "Pair":
				pair = dd.Target
			}
		}
	}
	ref := ix.ParseTypeRef(nested, nil)
	if ref.Family != "List" || len(ref.Args) != 1 || ref.Args[0].Family != "List" || len(ref.Args[0].Args) != 1 || ref.Args[0].Args[0].Name != "int" {
		t.Fatalf("nested generic parse = %+v", ref)
	}
	pref := ix.ParseTypeRef(pair, nil)
	if pref.Family != "Map" || len(pref.Args) != 2 || pref.Args[1].Name != "Vector3" {
		t.Fatalf("map generic parse = %+v", pref)
	}
}
