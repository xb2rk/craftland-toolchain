package toolchain

import (
	"strings"
	"testing"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/source"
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

const editorMirrorFixture = `{
  "FileSpaces": [
    {"Path": "EditorGenLib.fcc", "Symbol": {
      "Components": [{"Name": "Widget", "ID": 41, "Props": [{"Name": "Title", "ID": 100006}]}],
      "Enums": [{"Name": "EResKeySprite", "ID": 73732, "Items": [{"Name": "BOX", "Value": "BOX"}, {"Name": "CONE", "Value": "CONE"}]}],
      "Events": [{"Name": "OnTapped", "ID": 100007}]
    }}
  ]
}`

func TestParseEditorMirror(t *testing.T) {
	m, err := ParseEditorMirror([]byte(editorMirrorFixture))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	comp := m.ComponentsByFile["EditorGenLib.fcc"]["Widget"]
	if comp.ID != 41 || len(comp.Props) != 1 || comp.Props[0].Name != "Title" {
		t.Fatalf("component=%+v", comp)
	}
	ee := m.EnumsByFile["EditorGenLib.fcc"]["EResKeySprite"]
	if ee.ID != 73732 || len(ee.Items) != 2 || string(ee.Items[0].Value) != `"BOX"` {
		t.Fatalf("enum=%+v items=%v", ee, ee.Items)
	}
	if m.EventsByFile["EditorGenLib.fcc"]["OnTapped"] != 100007 {
		t.Fatalf("events=%v", m.EventsByFile)
	}
	d1 := m.Digest()
	m2, _ := ParseEditorMirror([]byte(editorMirrorFixture))
	if m2.Digest() != d1 {
		t.Fatalf("editor mirror digest not deterministic")
	}
	bad := `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Enums":[{"Name":"","ID":1,"Items":[]}]}}]}`
	if _, err := ParseEditorMirror([]byte(bad)); err == nil {
		t.Fatalf("unnamed editor enum must be rejected")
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
