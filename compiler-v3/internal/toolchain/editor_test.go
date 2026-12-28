package toolchain

import (
	"encoding/base64"
	"strings"
	"testing"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/source"
)

const editorFixture = `{
  "NameSpace": {"Name": "EditorGen", "ID": 42},
  "FileSpaces": [
    {"Path": "EditorGenLib.fcc", "Symbol": {
      "Components": [{"Name": "Player", "ID": 1001, "Props": [{"Name": "HP", "ID": 7}]}],
      "Enums": [{"Name": "EResKeyFoo", "ID": 555, "Items": [{"Name": "A", "Value": "a"}, {"Name": "B", "Value": "b"}]}]
    }}
  ]
}`

func TestEditorFingerprintStableVsVolatile(t *testing.T) {
	stable1, gen1, err := EditorFingerprintParts([]byte(editorFixture))
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	// Rerandomized volatile ID (EResKeyFoo) + registration suffix noise
	// must not change the stable half, but must change the token.
	mutated := strings.Replace(editorFixture, `"ID": 555`, `"ID": 999`, 1)
	stable2, gen2, err := EditorFingerprintParts([]byte(mutated))
	if err != nil {
		t.Fatalf("fingerprint mutated: %v", err)
	}
	if stable1 != stable2 {
		t.Fatalf("stable half changed on volatile-only edit:\n%s\n%s", stable1, stable2)
	}
	if gen1 == gen2 {
		t.Fatalf("generation token must change when volatile IDs change")
	}
	// Semantic change (member value) must change the stable half.
	mutated2 := strings.Replace(editorFixture, `"Value": "a"`, `"Value": "z"`, 1)
	stable3, _, err := EditorFingerprintParts([]byte(mutated2))
	if err != nil {
		t.Fatalf("fingerprint mutated2: %v", err)
	}
	if stable3 == stable1 {
		t.Fatalf("stable half must change when an ERes value changes")
	}
}

// Golden hashes pin the fingerprint projection byte-for-byte: the
// typed decode must not change stable/generation output.
func TestEditorFingerprintGoldenFixture(t *testing.T) {
	stable, gen, err := EditorFingerprintParts([]byte(editorFixture))
	if err != nil {
		t.Fatal(err)
	}
	if stable != "stable:415ba4b2419858871ed8ff4d5cdaaec364b827918ac510be9319ae1de91569df" {
		t.Fatalf("stable=%s", stable)
	}
	if gen != "generation:7139bc68ea8912fa1147e40837db443a7d14f6ddcbe4e128532a3a93167152ff" {
		t.Fatalf("gen=%s", gen)
	}
}

const editorSnapshotFixture = `{
  "NameSpace": {"Name": "AAAA", "UIDSeed": 100074},
  "FileSpaces": [
    {"Path": "EditorGenLib.fcc", "Symbol": {
      "Components": [{"Name": "Widget", "ID": 41, "Props": [{"Name": "Title", "ID": 100006}]}],
      "Enums": [
        {"Name": "EResKeySprite", "ID": 73732, "Items": [{"Name": "BOX", "Value": "BOX"}]},
        {"Name": "LocalKind", "ID": -5, "Items": [{"Name": "A", "Value": 3}, {"Name": "B", "Value": "str"}]}
      ],
      "Events": [{"Name": "OnTapped", "ID": 100007}],
      "APIs": [{"Name": "SomeAPI", "ID": 100009}]
    }}
  ]
}`

func TestParseEditorSnapshot(t *testing.T) {
	snap, err := ParseEditorSnapshot([]byte(editorSnapshotFixture), DefaultEditorContract())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if snap.UIDSeed != 100074 || len(snap.Prefix) != 3 {
		t.Fatalf("seed=%d prefix=%v", snap.UIDSeed, snap.Prefix)
	}
	if id, ok := snap.ComponentID("Widget"); !ok || id != 41 {
		t.Fatalf("component id=%d ok=%v", id, ok)
	}
	if id, ok := snap.PropID("Widget", "Title"); !ok || id != 100006 {
		t.Fatalf("prop id=%d ok=%v", id, ok)
	}
	if id, ok := snap.EnumID("EResKeySprite"); !ok || id != 73732 {
		t.Fatalf("enum id=%d ok=%v", id, ok)
	}
	if v, ok := snap.EnumMemberValue("LocalKind", "A"); !ok || v.IsString || v.Integer != 3 {
		t.Fatalf("local enum A=%+v ok=%v", v, ok)
	}
	if v, ok := snap.EnumMemberValue("LocalKind", "B"); !ok || !v.IsString || v.Str != "str" {
		t.Fatalf("local enum B=%+v ok=%v", v, ok)
	}
	if id, ok := snap.EventID("OnTapped"); !ok || id != 100007 {
		t.Fatalf("event id=%d ok=%v", id, ok)
	}
	for _, reserved := range []uint64{100006, 100007, 100009} {
		if !snap.Reserved[reserved] {
			t.Fatalf("id %d must be reserved", reserved)
		}
	}
	// BlobID = base64(prefix || displayPath(file)).
	want := base64.StdEncoding.EncodeToString(append([]byte{0, 0, 0}, []byte("./Assets/Script/Foo.fcg")...))
	got, err := snap.BlobID("Script/Foo.fcg")
	if err != nil || got != want {
		t.Fatalf("BlobID=%q err=%v, want %q", got, err, want)
	}
	d1 := snap.Digest()
	snap2, _ := ParseEditorSnapshot([]byte(editorSnapshotFixture), DefaultEditorContract())
	if snap2.Digest() != d1 {
		t.Fatalf("editor snapshot digest not deterministic")
	}
	bad := `{"NameSpace":{"Name":"AAAA","UIDSeed":1},"FileSpaces":[{"Path":"A.fcc","Symbol":{"Enums":[{"Name":"","ID":1,"Items":[]}]}}]}`
	if _, err := ParseEditorSnapshot([]byte(bad), DefaultEditorContract()); err == nil {
		t.Fatalf("unnamed editor enum must be rejected")
	}
	badNS := `{"NameSpace":{"Name":"!!","UIDSeed":1},"FileSpaces":[]}`
	if _, err := ParseEditorSnapshot([]byte(badNS), DefaultEditorContract()); err == nil {
		t.Fatalf("invalid namespace prefix must be rejected")
	}
}

func TestEditorGraphFieldIDs(t *testing.T) {
	fixture := `{
	  "NameSpace": {"Name": "AAAA", "UIDSeed": 100074},
	  "FileSpaces": [
	    {"Path": "EditorGenLib.fcc", "Symbol": {
	      "Graphs": [{"Name": "Res", "ID": "REGRES1", "Props": [{"Name": "Sprite", "ID": "REGSprite"}, {"Name": "Tooltip", "ID": "REGTooltip"}]}]
	    }}
	  ]
	}`
	snap, err := ParseEditorSnapshot([]byte(fixture), DefaultEditorContract())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if id, ok := snap.GraphRegistrationID("EditorGenLib.fcc", "Res"); !ok || id != "REGRES1" {
		t.Fatalf("graph reg id=%q ok=%v", id, ok)
	}
	if id, ok := snap.GraphFieldID("EditorGenLib.fcc", "Res", "Tooltip"); !ok || id != "REGTooltip" {
		t.Fatalf("field id=%q ok=%v", id, ok)
	}
	if _, ok := snap.GraphFieldID("EditorGenLib.fcc", "Res", "Nope"); ok {
		t.Fatal("unknown field must miss")
	}
	if _, ok := snap.GraphRegistrationID("Other.fcc", "Res"); ok {
		t.Fatal("wrong library must miss")
	}
}

func TestValidateScalars(t *testing.T) {
	m, err := ParseMirror([]byte(mirrorFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if err := m.ValidateScalars(); err != nil {
		t.Fatalf("fixture scalars should validate: %v", err)
	}
	m.TypesByName["int"] = 999
	if err := m.ValidateScalars(); err == nil {
		t.Fatalf("drifted int ID must fail validation")
	}
}

func TestParseMirrorUnnamedRejected(t *testing.T) {
	doc := `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Components":[{"ID":1,"Name":"","Props":null}]}}]}`
	if _, err := ParseMirror([]byte(doc)); err == nil {
		t.Fatalf("unnamed component must be rejected")
	}
}

func TestGenerationSemanticDigestIgnoresEditorVolatility(t *testing.T) {
	desc := &dialect.Descriptor{Name: "ob56-test"}
	mirror, _ := ParseMirror([]byte(mirrorFixture))
	stable, _, _ := EditorFingerprintParts([]byte(editorFixture))
	libA := source.File{ID: 1, Path: "libs/A.fcc", Digest: contract.SumSHA256([]byte("a"))}
	editorV1 := []source.File{{ID: 1, Path: "EditorGenLib.fcc", Digest: contract.SumSHA256([]byte("v1"))}}
	editorV2 := []source.File{{ID: 1, Path: "EditorGenLib.fcc", Digest: contract.SumSHA256([]byte("v2-rerandomized"))}}
	g1 := NewGenerationFull("gen", desc, mirror, []source.File{libA}, editorV1, stable, nil)
	g2 := NewGenerationFull("gen", desc, mirror, []source.File{libA}, editorV2, stable, nil)
	if g1.SemanticDigest != g2.SemanticDigest {
		t.Fatalf("semantic digest must ignore editor byte volatility")
	}
	if g1.RawDigest == g2.RawDigest {
		t.Fatalf("raw digest must differ when editor bytes differ")
	}
	if g1.Digest != g1.SemanticDigest {
		t.Fatalf("Digest field must hold the semantic digest")
	}
}
