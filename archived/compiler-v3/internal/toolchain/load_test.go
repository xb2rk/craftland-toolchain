package toolchain

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"craftland/compiler-v3/internal/testkit"
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
)

const mirrorFixture = `{
  "FileSpaces": [
    {"Path": "StdLibrary.fcc", "Symbol": {
      "Components": [{"ID": 0, "Name": "object", "Props": null}, {"ID": 2, "Name": "bool", "Props": null}, {"ID": 3, "Name": "int", "Props": null}, {"ID": 4, "Name": "float", "Props": null}, {"ID": 5, "Name": "string", "Props": null}, {"ID": 87, "Name": "Color", "Props": [{"Name": "R", "ID": 1}]}],
      "Enums": [{"Name": "Shared", "ID": 10}],
      "APIs": [{"Name": "Foo", "ID": 100}, {"Name": "Bar", "ID": 101}],
      "Events": [{"Name": "Ready", "ID": 55}]
    }},
    {"Path": "Other.fcc", "Symbol": {
      "Components": [{"ID": 999, "Name": "int", "Props": null}],
      "Enums": [{"Name": "Shared", "ID": 20}, {"Name": "Only", "ID": 7}],
      "APIs": [{"Name": "Foo", "ID": 100}, {"Name": "Foo", "ID": 200}],
      "Events": [{"Name": "Ready", "ID": 56}]
    }}
  ]
}`

func TestParseMirrorSemantics(t *testing.T) {
	m, err := ParseMirror([]byte(mirrorFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	// Types: first file wins.
	if id, ok := m.TypeID("int"); !ok || id != 3 {
		t.Fatalf("int id=%d ok=%v", id, ok)
	}
	// Enums: cross-file conflict reads back as ambiguous 0.
	if id, ok := m.EnumID("Shared"); !ok || id != 0 {
		t.Fatalf("Shared id=%d ok=%v, want ambiguous 0", id, ok)
	}
	if id, ok := m.EnumID("Only"); !ok || id != 7 {
		t.Fatalf("Only id=%d ok=%v", id, ok)
	}
	// APIs: same-file conflict dropped; cross-file agreement for Bar.
	if _, dup := m.APIsByFile["Other.fcc"]["Foo"]; dup {
		t.Fatalf("Other.Foo should be dropped as ambiguous")
	}
	if id, ok := m.UniqueAPI("Bar"); !ok || id != 101 {
		t.Fatalf("UniqueAPI(Bar)=%d,%v", id, ok)
	}
	// Events: per-file tables preserved.
	if m.EventsByFile["Other.fcc"]["Ready"] != 56 {
		t.Fatalf("events=%v", m.EventsByFile)
	}
	// Component props carried per file.
	props := m.ComponentsByFile["StdLibrary.fcc"]["Color"].Props
	if len(props) != 1 || props[0].Name != "R" || props[0].ID != 1 {
		t.Fatalf("Color props=%+v", props)
	}
}

func TestParseMirrorEnumItemsNumericValues(t *testing.T) {
	// Regression: numeric enum item values in BuiltinSymbol.json
	// must load as literal text (ItemIDType.USP=3 in the real
	// mirror); a string-typed Value field silently dropped them.
	fixture := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Enums":[{"Name":"ItemIDType","ID":34,"Items":[{"Name":"USP","Value":3},{"Name":"Neg","Value":-19},{"Name":"Word","Value":"hi"}]}]}}]}`
	m, err := ParseMirror([]byte(fixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	items := m.EnumItems["ItemIDType"]
	if items["USP"] != "3" || items["Neg"] != "-19" || items["Word"] != "\"hi\"" {
		t.Fatalf("enum items=%q", items)
	}
	// Malformed items fail loud instead of being silently dropped.
	bad := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Enums":[{"Name":"E","ID":1,"Items":[{"Name":123,"Value":3}]}]}}]}`
	if _, err := ParseMirror([]byte(bad)); err == nil {
		t.Fatalf("malformed enum item must be rejected")
	}
	bad2 := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Enums":[{"Name":"E","ID":1,"Items":[{"Value":3}]}]}}]}`
	if _, err := ParseMirror([]byte(bad2)); err == nil {
		t.Fatalf("unnamed enum item must be rejected")
	}
}

func TestParseMirrorEnumItems_SameNameDifferentLibraries_NoCollision(t *testing.T) {
	fixture := `{"FileSpaces":[
		{"Path":"One.fcc","Symbol":{"Enums":[{"Name":"Shared","ID":11,"Items":[{"Name":"Pick","Value":11}]}]}},
		{"Path":"Two.fcc","Symbol":{"Enums":[{"Name":"Shared","ID":22,"Items":[{"Name":"Pick","Value":22}]}]}}
	]}`
	m, err := ParseMirror([]byte(fixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := m.EnumItemsByFile["One.fcc"]["Shared"]["Pick"]; got != "11" {
		t.Fatalf("One.Shared.Pick=%q want 11", got)
	}
	if got := m.EnumItemsByFile["Two.fcc"]["Shared"]["Pick"]; got != "22" {
		t.Fatalf("Two.Shared.Pick=%q want 22", got)
	}
	// Global ambiguous same-name enum must not keep a colliding merged value.
	if _, ok := m.EnumItems["Shared"]; ok {
		t.Fatalf("global EnumItems[Shared] must be absent for conflicting same-name enums, got %v", m.EnumItems["Shared"])
	}
}

func TestParseMirrorErrors(t *testing.T) {
	dup := `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Components":[{"ID":1,"Name":"X","Props":null},{"ID":2,"Name":"X","Props":null}]}}]}`
	if _, err := ParseMirror([]byte(dup)); err == nil {
		t.Fatalf("duplicate component in one file must error")
	}
	if _, err := ParseMirror([]byte("{not json")); err == nil {
		t.Fatalf("malformed JSON must error")
	}
}

func TestLoadMirrorAndLibs(t *testing.T) {
	fsys := fstest.MapFS{
		"BuiltinSymbol.json": {Data: []byte(mirrorFixture)},
		"libs/B.fcc":         {Data: []byte("component B {\n}\n")},
		"libs/A.fcc":         {Data: []byte("component A {\n}\n")},
		"libs/ignore.txt":    {Data: []byte("x")},
	}
	digest := contract.SumSHA256([]byte(mirrorFixture))
	m, gotDigest, err := LoadMirror(fsys, "BuiltinSymbol.json", digest.String())
	if err != nil {
		t.Fatalf("load mirror: %v", err)
	}
	if gotDigest != digest || m == nil {
		t.Fatalf("digest mismatch")
	}
	if _, _, err := LoadMirror(fsys, "BuiltinSymbol.json", strings.Repeat("0", 64)); err == nil {
		t.Fatalf("pin mismatch must error")
	}
	if _, _, err := LoadMirror(fsys, "missing.json", ""); err == nil {
		t.Fatalf("missing mirror must error")
	}

	libs, err := LoadLibSources(fsys, "libs", map[string]string{
		"A.fcc": contract.SumSHA256([]byte("component A {\n}\n")).String(),
	})
	if err != nil {
		t.Fatalf("load libs: %v", err)
	}
	if len(libs) != 2 || libs[0].Path != "libs/A.fcc" || libs[1].Path != "libs/B.fcc" {
		t.Fatalf("libs=%+v", libs)
	}
	if libs[0].ID != 1 || libs[1].ID != 2 {
		t.Fatalf("lib ids=%d,%d", libs[0].ID, libs[1].ID)
	}
}

// TestLoadRealRelease loads the installed OB56 release directory
// named by FC_RELEASE_ROOT (skipped when unset): mirror pin from
// docs/REFERENCE-INDEX.json must verify and all .fcc libs must load.
func TestLoadRealRelease(t *testing.T) {
	root := os.Getenv("FC_RELEASE_ROOT")
	if root == "" {
		t.Skip("FC_RELEASE_ROOT not set")
	}
	fsys := os.DirFS(root)
	m, _, err := LoadMirror(fsys, "BuiltinSymbol.json", testkit.MirrorPin)
	if err != nil {
		t.Fatalf("load real mirror: %v", err)
	}
	if _, ok := m.TypeID("int"); !ok {
		t.Fatalf("mirror missing builtin int type")
	}
	// Enum item values are authoritative mirror data (not header
	// order): ItemIDType carries explicit values in the mirror.
	if got := m.EnumItems["ItemIDType"]["USP"]; got != "3" {
		t.Fatalf("ItemIDType.USP=%q want 3", got)
	}
	if len(m.EnumItems["ItemIDType"]) < 100 {
		t.Fatalf("ItemIDType items=%d want full table loaded", len(m.EnumItems["ItemIDType"]))
	}
	// DamageType carries no mirror items (header values apply);
	// the table must exist but stay empty rather than misload.
	if items, ok := m.EnumItems["DamageType"]; !ok {
		t.Fatalf("DamageType items table missing")
	} else if len(items) != 0 {
		t.Fatalf("DamageType items=%d want 0 (mirror carries none)", len(items))
	}
	libs, err := LoadLibSources(fsys, ".", nil)
	if err != nil {
		t.Fatalf("load real libs: %v", err)
	}
	t.Logf("real release: %d lib files, %d builtin types, mirror digest %s", len(libs), len(m.TypesByName), m.Digest())
	if len(libs) == 0 {
		t.Fatalf("no lib files loaded")
	}
}

func TestGenerationInputsDigest(t *testing.T) {
	m1, _ := ParseMirror([]byte(mirrorFixture))
	desc := &dialect.Descriptor{Name: "ob56-test"}
	g1 := NewGenerationFromInputs("gen", desc, m1, nil)
	g2 := NewGenerationFromInputs("gen", desc, m1, nil)
	if g1.Digest != g2.Digest || g1.Digest.IsZero() {
		t.Fatalf("digest not deterministic: %s vs %s", g1.Digest, g2.Digest)
	}
	other := strings.Replace(mirrorFixture, `"ID": 3`, `"ID": 4`, 1)
	m2, _ := ParseMirror([]byte(other))
	g3 := NewGenerationFromInputs("gen", desc, m2, nil)
	if g3.Digest == g1.Digest {
		t.Fatalf("mirror ID drift must change generation digest")
	}
}
