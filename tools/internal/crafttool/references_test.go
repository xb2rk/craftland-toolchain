package crafttool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckReferencesValidatesPathsAndHashes(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ref")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	blob := []byte("stock-binary")
	sum := sha256.Sum256(blob)
	if err := os.WriteFile(filepath.Join(dir, "stock.exe"), blob, 0o644); err != nil {
		t.Fatal(err)
	}
	pathJSON, err := json.Marshal(dir)
	if err != nil {
		t.Fatal(err)
	}
	index := `{"schemaVersion":1,"references":[{"id":"ref","path":` + string(pathJSON) + `,"files":[{"name":"stock.exe","sha256":"` + hex.EncodeToString(sum[:]) + `"}]}]}`
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "REFERENCE-INDEX.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := checkReferences(root, &out, &errOut); err != nil {
		t.Fatalf("valid index rejected: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stock.exe"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkReferences(root, &out, &errOut); err == nil {
		t.Fatal("hash drift not detected")
	}
	// Optional lazily-created roots must not cause a false-positive doctor failure.
	missingJSON, err := json.Marshal(filepath.Join(dir, "missing-lazily"))
	if err != nil {
		t.Fatal(err)
	}
	// Portable ${PROJECTS_ROOT} token: resolved from the environment, and
	// skipped (not failed) when the environment is unset.
	t.Setenv("CRAFTLAND_PROJECTS_ROOT", root)
	tok := `{"schemaVersion":1,"references":[{"id":"proj","path":"${PROJECTS_ROOT}/ref"}]}`
	if err := os.WriteFile(filepath.Join(root, "docs", "REFERENCE-INDEX.json"), []byte(tok), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkReferences(root, &out, &errOut); err != nil {
		t.Fatalf("token-resolved reference rejected: %v", err)
	}
	t.Setenv("CRAFTLAND_PROJECTS_ROOT", "")
	if err := checkReferences(root, &out, &errOut); err != nil {
		t.Fatalf("unresolved token must skip, not fail: %v", err)
	}
	opt := `{"schemaVersion":1,"references":[{"id":"cache","path":` + string(missingJSON) + `,"optional":true}]}`
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "REFERENCE-INDEX.json"), []byte(opt), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkReferences(root, &out, &errOut); err != nil {
		t.Fatalf("optional missing reference rejected: %v", err)
	}
}

// TestCheckReferencesAlternateOccupantVerifiedBySibling pins
// the installed-slot state: the slot name holds our wrapper
// while the stock bytes live in the backup sibling carrying
// the same pin. That must warn, not fail doctor; when no
// sibling verifies the pin, mismatch is drift again.
func TestCheckReferencesAlternateOccupantVerifiedBySibling(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "ref")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stock := []byte("stock-binary")
	sum := sha256.Sum256(stock)
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("stock.exe", []byte("our-wrapper"))
	write("stock.real.exe", stock)
	hexSum := hex.EncodeToString(sum[:])
	index := `{"schemaVersion":1,"references":[{"id":"ref","path":` + func() string { b, _ := json.Marshal(dir); return string(b) }() +
		`,"files":[{"name":"stock.exe","sha256":"` + hexSum + `"},{"name":"stock.real.exe","sha256":"` + hexSum + `"}]}]}`
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "REFERENCE-INDEX.json"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := checkReferences(root, &out, &errOut); err != nil {
		t.Fatalf("alternate occupant with verified sibling rejected: %v (out=%s)", err, out.String())
	}
	if !bytes.Contains(out.Bytes(), []byte("[warn]")) {
		t.Fatalf("missing alternate-occupant warning: %s", out.String())
	}
	write("stock.real.exe", []byte("tampered-backup"))
	if err := checkReferences(root, &out, &errOut); err == nil {
		t.Fatal("drift not detected when no sibling verifies the pin")
	}
}

// TestReferencePinsConsistentAcrossRegistries keeps the stock
// hash pins that are copied between registries from drifting
// apart: docs/REFERENCE-INDEX.json (doctor), lab/oracle
// catalog pins, lab stock-oracle pins, and the per-row
// stockSha256 in the generated matrix must agree.
func TestReferencePinsConsistentAcrossRegistries(t *testing.T) {
	repoRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	readJSON := func(rel string, v any) {
		data, err := os.ReadFile(filepath.Join(repoRoot, rel))
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
	}
	var idx referenceIndex
	readJSON("docs/REFERENCE-INDEX.json", &idx)
	indexPins := map[string]string{}
	for _, ref := range idx.References {
		if ref.ID != "compiler.release" {
			continue
		}
		for _, f := range ref.Files {
			if f.SHA256 != "" {
				indexPins[f.Name] = strings.ToLower(f.SHA256)
			}
		}
	}
	type pinSet struct {
		StockExe        string `json:"stockExeSha256"`
		BuiltinSymbol   string `json:"builtinSymbolSha256"`
		EditorGenSymbol string `json:"editorGenSymbolSha256"`
		EditorGenLib    string `json:"editorGenLibSha256"`
	}
	var catalog struct {
		Pins pinSet `json:"pins"`
	}
	readJSON("lab/oracle/catalog.json", &catalog)
	var pins pinSet
	readJSON("lab/stock-oracle/expected/pins.json", &pins)
	lower := func(s string) string { return strings.ToLower(s) }
	if got := indexPins["fccompile.real.exe"]; got == "" || got != lower(catalog.Pins.StockExe) || got != lower(pins.StockExe) {
		t.Errorf("stock exe pin mismatch: index(real)=%s catalog=%s pins=%s", got, catalog.Pins.StockExe, pins.StockExe)
	}
	if got := indexPins["BuiltinSymbol.json"]; got == "" || got != lower(catalog.Pins.BuiltinSymbol) || got != lower(pins.BuiltinSymbol) {
		t.Errorf("builtin symbol pin mismatch: index=%s catalog=%s pins=%s", got, catalog.Pins.BuiltinSymbol, pins.BuiltinSymbol)
	}
	if lower(catalog.Pins.EditorGenSymbol) != lower(pins.EditorGenSymbol) {
		t.Errorf("editorGenSymbol pin mismatch: catalog=%s pins=%s", catalog.Pins.EditorGenSymbol, pins.EditorGenSymbol)
	}
	if lower(catalog.Pins.EditorGenLib) != lower(pins.EditorGenLib) {
		t.Errorf("editorGenLib pin mismatch: catalog=%s pins=%s", catalog.Pins.EditorGenLib, pins.EditorGenLib)
	}
	// Every generated matrix row carries the stock pin it was
	// generated with; all rows must agree with pins.json.
	matrixRaw, err := os.ReadFile(filepath.Join(repoRoot, "lab/stock-oracle/expected/matrix.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, line := range strings.Split(strings.TrimSpace(string(matrixRaw)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row struct {
			StockSHA string `json:"stockSha256"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("matrix row parse: %v", err)
		}
		rows++
		if row.StockSHA != "" && lower(row.StockSHA) != lower(pins.StockExe) {
			t.Errorf("matrix row %d stockSha256=%s, want pins %s", rows, row.StockSHA, pins.StockExe)
		}
	}
	if rows == 0 {
		t.Fatal("empty stock-oracle matrix")
	}
}
