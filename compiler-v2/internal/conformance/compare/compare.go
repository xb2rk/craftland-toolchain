package compare

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// FileInfo is a deterministic fingerprint of one output file.
type FileInfo struct {
	Rel    string `json:"rel"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// DirReport summarizes an output directory.
type DirReport struct {
	Root  string     `json:"root"`
	Files []FileInfo `json:"files"`
}

// Diff is a simple structural difference between two dirs.
// It detects mismatch; it does not explain mechanism.
type Diff struct {
	OnlyA   []string `json:"onlyA,omitempty"`
	OnlyB   []string `json:"onlyB,omitempty"`
	Differ  []string `json:"differ,omitempty"`
	Equal   bool     `json:"equal"`
}

func ScanDir(root string) (DirReport, error) {
	rep := DirReport{Root: root}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		rep.Files = append(rep.Files, FileInfo{
			Rel:    filepath.ToSlash(rel),
			Size:   int64(len(b)),
			SHA256: hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return DirReport{}, err
	}
	sort.Slice(rep.Files, func(i, j int) bool { return rep.Files[i].Rel < rep.Files[j].Rel })
	return rep, nil
}

func CompareDirs(a, b DirReport) Diff {
	am := map[string]FileInfo{}
	bm := map[string]FileInfo{}
	for _, f := range a.Files {
		am[f.Rel] = f
	}
	for _, f := range b.Files {
		bm[f.Rel] = f
	}

	var d Diff
	for k := range am {
		if _, ok := bm[k]; !ok {
			d.OnlyA = append(d.OnlyA, k)
		}
	}
	for k := range bm {
		if _, ok := am[k]; !ok {
			d.OnlyB = append(d.OnlyB, k)
		}
	}
	for k, av := range am {
		bv, ok := bm[k]
		if !ok {
			continue
		}
		if av.SHA256 != bv.SHA256 || av.Size != bv.Size {
			d.Differ = append(d.Differ, k)
		}
	}
	sort.Strings(d.OnlyA)
	sort.Strings(d.OnlyB)
	sort.Strings(d.Differ)
	d.Equal = len(d.OnlyA) == 0 && len(d.OnlyB) == 0 && len(d.Differ) == 0
	return d
}
