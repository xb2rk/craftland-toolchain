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

// expandReferencePath resolves the portable tokens allowed in registry
// paths so the committed index never hardcodes a machine username or a
// per-machine project root:
//
//	${LOCALAPPDATA}   -> os.UserCacheDir()  (%LOCALAPPDATA% on Windows)
//	${APPDATA}        -> os.UserConfigDir() (%APPDATA%, Roaming, on Windows)
//	${USERPROFILE}    -> os.UserHomeDir()
//	${PROJECTS_ROOT}  -> $CRAFTLAND_PROJECTS_ROOT (per-machine project root)
//
// It returns the expanded path and, when a token cannot be resolved, the
// unresolved token name ("" when everything resolved).
func expandReferencePath(p string) (string, string) {
	type token struct {
		name  string
		value string
	}
	home, _ := os.UserHomeDir()
	local, _ := os.UserCacheDir()
	roaming, _ := os.UserConfigDir()
	tokens := []token{
		{"${LOCALAPPDATA}", local},
		{"${APPDATA}", roaming},
		{"${USERPROFILE}", home},
		{"${PROJECTS_ROOT}", os.Getenv("CRAFTLAND_PROJECTS_ROOT")},
	}
	for _, tk := range tokens {
		if !strings.Contains(p, tk.name) {
			continue
		}
		if tk.value == "" {
			return p, tk.name
		}
		p = strings.ReplaceAll(p, tk.name, tk.value)
	}
	return p, ""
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
		resolved, unresolved := expandReferencePath(ref.Path)
		if unresolved != "" {
			// Per-machine roots (projects) are opt-in via the environment;
			// an unset token is a skip, not drift.
			fmt.Fprintf(stdout, "[skip]    ref:%s (%s not resolved; set CRAFTLAND_PROJECTS_ROOT)\n", ref.ID, unresolved)
			continue
		}
		if _, err := os.Stat(resolved); err != nil {
			if ref.Optional && os.IsNotExist(err) {
				fmt.Fprintf(stdout, "[ok]      ref:%s %s (absent, created lazily)\n", ref.ID, resolved)
				continue
			}
			return fmt.Errorf("references: %s missing at %s (%w)", ref.ID, resolved, err)
		}
		fmt.Fprintf(stdout, "[ok]      ref:%s %s\n", ref.ID, resolved)
		for _, f := range ref.Files {
			if f.SHA256 == "" {
				continue
			}
			sum, err := hashFile(filepath.Join(resolved, f.Name))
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
