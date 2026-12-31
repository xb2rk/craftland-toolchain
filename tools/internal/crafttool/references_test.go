package crafttool

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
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
