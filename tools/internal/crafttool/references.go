package crafttool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type referenceIndex struct {
	SchemaVersion int `json:"schemaVersion"`
	References    []struct {
		ID       string `json:"id"`
		Path     string `json:"path"`
		Purpose  string `json:"purpose"`
		Optional bool   `json:"optional"`
		Files    []struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
		} `json:"files"`
	} `json:"references"`
}

// checkReferences verifies every path and pinned file hash declared in
// docs/REFERENCE-INDEX.json so agents never guess or silently accept drift.
func checkReferences(root string, stdout, stderr io.Writer) error {
	path := filepath.Join(root, "docs", "REFERENCE-INDEX.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("references: %w", err)
	}
	var idx referenceIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return fmt.Errorf("references: parse %s: %w", path, err)
	}
	if idx.SchemaVersion != 1 || len(idx.References) == 0 {
		return fmt.Errorf("references: empty or unsupported index")
	}
	for _, ref := range idx.References {
		if strings.TrimSpace(ref.Path) == "" {
			return fmt.Errorf("references: %s has empty path", ref.ID)
		}
		if _, err := os.Stat(ref.Path); err != nil {
			if ref.Optional && os.IsNotExist(err) {
				fmt.Fprintf(stdout, "[ok]      ref:%s %s (absent, created lazily)\n", ref.ID, ref.Path)
				continue
			}
			return fmt.Errorf("references: %s missing at %s (%w)", ref.ID, ref.Path, err)
		}
		fmt.Fprintf(stdout, "[ok]      ref:%s %s\n", ref.ID, ref.Path)
		for _, f := range ref.Files {
			if f.SHA256 == "" {
				continue
			}
			sum, err := hashFile(filepath.Join(ref.Path, f.Name))
			if err != nil {
				return fmt.Errorf("references: %s/%s: %w", ref.ID, f.Name, err)
			}
			if !strings.EqualFold(sum, f.SHA256) {
				return fmt.Errorf("references: %s/%s hash drift: got %s want %s", ref.ID, f.Name, sum, f.SHA256)
			}
			fmt.Fprintf(stdout, "[ok]      ref:%s/%s sha256=%s\n", ref.ID, f.Name, sum)
		}
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
