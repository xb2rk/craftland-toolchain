package editorgen_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"craftland/compiler/internal/editorgen"
)

type factsDoc struct {
	Version int `json:"version"`
	Source  struct {
		DescriptionSHA256 string `json:"descriptionSha256"`
	} `json:"source"`
	Keywords struct {
		Control     []string `json:"control"`
		Declaration []string `json:"declaration"`
		Operator    []string `json:"operator"`
		StorageType []string `json:"storageType"`
	} `json:"keywords"`
	Operators  []string          `json:"operators"`
	Primitives map[string]string `json:"primitives"`
	WrapNames  []string          `json:"wrapNames"`
	Platforms  map[string]string `json:"platforms"`
	Types      []struct {
		Name       string `json:"name"`
		ScriptName string `json:"scriptName"`
		Kind       string `json:"kind"`
		ModuleLib  string `json:"moduleLib"`
		IntValue   *int64 `json:"intValue,omitempty"`
	} `json:"types"`
	Events []struct {
		Name       string `json:"name"`
		ScriptName string `json:"scriptName"`
	} `json:"events"`
}

func TestGrammarFactsJSONEmbedded(t *testing.T) {
	out, err := editorgen.GrammarFactsJSON("")
	if err != nil {
		t.Fatal(err)
	}
	var doc factsDoc
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if doc.Version != 1 {
		t.Fatalf("version = %d, want 1", doc.Version)
	}
	// Source hash pins the embedded description copy.
	raw, err := os.ReadFile("assets/description.ecad")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != doc.Source.DescriptionSHA256 {
		t.Errorf("descriptionSha256 = %s, want %s", doc.Source.DescriptionSHA256, got)
	}
	if !slices.Contains(doc.Keywords.Declaration, "define") ||
		!slices.Contains(doc.Keywords.Control, "return") ||
		!slices.Contains(doc.Operators, ":=") {
		t.Errorf("keywords/operators incomplete: %+v", doc.Keywords)
	}
	if doc.Primitives["Int"] != "int" || doc.Primitives["ListT"] != "List" {
		t.Errorf("primitives = %v", doc.Primitives)
	}
	if !slices.Contains(doc.WrapNames, "func") || !slices.Contains(doc.WrapNames, "object") {
		t.Errorf("wrapNames missing entries: %v", doc.WrapNames)
	}
	if !slices.IsSorted(doc.WrapNames) {
		t.Errorf("wrapNames not sorted: %v", doc.WrapNames)
	}
	if doc.Platforms["client"] != "platform_client" || doc.Platforms["server"] != "platform_server" {
		t.Errorf("platforms = %v", doc.Platforms)
	}
	// A known description rename: ECA GraphID presents as
	// ScriptID in FC code.
	found := false
	for _, ty := range doc.Types {
		if ty.Name == "GraphID" && ty.ScriptName == "ScriptID" {
			found = true
		}
	}
	if !found {
		t.Error("types missing GraphID->ScriptID")
	}
	// Deterministic across calls.
	out2, err := editorgen.GrammarFactsJSON("")
	if err != nil {
		t.Fatal(err)
	}
	if out != out2 {
		t.Error("GrammarFactsJSON not deterministic")
	}
}
