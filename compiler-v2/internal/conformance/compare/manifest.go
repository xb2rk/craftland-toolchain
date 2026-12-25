package compare

import (
	"encoding/json"
	"os"
	"sort"

	"craftland/compiler-v2/internal/model"
)

type ManifestDiff struct {
	Equal            bool     `json:"equal"`
	MissingGraphPath []string `json:"missingGraphPath,omitempty"`
	ExtraGraphPath   []string `json:"extraGraphPath,omitempty"`
	ModuleDependA    []string `json:"moduleDependA,omitempty"`
	ModuleDependB    []string `json:"moduleDependB,omitempty"`
	Notes            []string `json:"notes,omitempty"`
}

func LoadManifest(path string) (model.Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return model.Manifest{}, err
	}
	var m model.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return model.Manifest{}, err
	}
	return m, nil
}

// CompareManifest compares the stable, semantically meaningful parts of two
// manifests. It ignores non-deterministic IDs by comparing GraphID2Path values
// (display paths), not keys.
func CompareManifest(a, b model.Manifest) ManifestDiff {
	var d ManifestDiff

	aPaths := values(a.GraphID2Path)
	bPaths := values(b.GraphID2Path)
	d.MissingGraphPath = diffStrings(bPaths, aPaths) // in b but not a
	d.ExtraGraphPath = diffStrings(aPaths, bPaths)   // in a but not b

	if !equalStrings(sortedCopy(a.ModuleDepend), sortedCopy(b.ModuleDepend)) {
		d.ModuleDependA = sortedCopy(a.ModuleDepend)
		d.ModuleDependB = sortedCopy(b.ModuleDepend)
		d.Notes = append(d.Notes, "ModuleDepend differs")
	}

	d.Equal = len(d.MissingGraphPath) == 0 && len(d.ExtraGraphPath) == 0 && len(d.Notes) == 0
	return d
}

func values(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

func sortedCopy(in []string) []string {
	out := append([]string{}, in...)
	sort.Strings(out)
	return out
}

func diffStrings(a, b []string) []string {
	// returns items in a not in b
	m := map[string]struct{}{}
	for _, v := range b {
		m[v] = struct{}{}
	}
	var out []string
	for _, v := range a {
		if _, ok := m[v]; !ok {
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
