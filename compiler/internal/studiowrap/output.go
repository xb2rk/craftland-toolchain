package studiowrap

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"craftland/compiler/cache"
	"craftland/compiler/internal/parallel"
)

// writeBundleAtomic writes the output tree into a sibling staging directory
// and swaps it into place, preserving the previous output if any step fails.
func writeBundleAtomic(outDir string, files map[string][]byte) error {
	if strings.TrimSpace(outDir) == "" {
		return errEmptyOutput
	}
	if len(files) == 0 {
		return fmt.Errorf("refusing to write empty bundle")
	}
	outDir = filepath.Clean(outDir)
	parent := filepath.Dir(outDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	if info, err := os.Stat(outDir); err == nil && !info.IsDir() {
		return fmt.Errorf("output path is not a directory: %s", outDir)
	}
	stage, err := os.MkdirTemp(parent, "."+filepath.Base(outDir)+".stage-")
	if err != nil {
		return err
	}
	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(stage)
		}
	}()
	names := make([]string, 0, len(files))
	for name := range files {
		if err := cache.ValidateFileName(name); err != nil {
			return err
		}
		names = append(names, name)
	}
	sort.Strings(names)
	// Fast path: the destination already holds exactly this bundle
	// (same file set, same bytes). Repeated Preview builds with an
	// unchanged identity hit this and skip staging entirely; any
	// mismatch (including extra entries) falls through to the full
	// atomic stage+swap below.
	if dirMatchesBundle(outDir, files, names) {
		os.RemoveAll(stage)
		return nil
	}
	// Stage writes are independent per file; run them in parallel.
	// Unchanged files are reused via hardlink where possible (same
	// volume: stage is a sibling of outDir); any link failure falls
	// back to writing the bytes.
	var stageMu sync.Mutex
	var stageErr error
	parallel.ForContext(context.Background(), runtime.NumCPU(), len(names), func(_, j int) {
		name := names[j]
		path := filepath.Join(stage, name)
		fail := func(err error) {
			stageMu.Lock()
			if stageErr == nil {
				stageErr = err
			}
			stageMu.Unlock()
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fail(err)
			return
		}
		if existing := filepath.Join(outDir, name); fileContentHashEqual(existing, files[name]) {
			if err := os.Link(existing, path); err == nil {
				return
			}
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			fail(err)
		}
	})
	if stageErr != nil {
		return stageErr
	}
	backup := ""
	if _, err := os.Stat(outDir); err == nil {
		backup, err = uniqueSibling(parent, filepath.Base(outDir)+".old-")
		if err != nil {
			return err
		}
		if err := os.Rename(outDir, backup); err != nil {
			return err
		}
	}
	if err := os.Rename(stage, outDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, outDir)
		}
		return err
	}
	keepStage = true
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}

// dirMatchesBundle reports whether outDir already contains exactly
// the bundle file set with identical bytes (and nothing else).
func dirMatchesBundle(outDir string, files map[string][]byte, names []string) bool {
	info, err := os.Stat(outDir)
	if err != nil || !info.IsDir() {
		return false
	}
	expected := map[string]bool{}
	for _, name := range names {
		expected[name] = true
		for d := filepath.Dir(name); d != "." && d != ""; d = filepath.Dir(d) {
			expected[filepath.ToSlash(d)] = true
		}
	}
	seen := map[string]bool{}
	err = filepath.WalkDir(outDir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == outDir {
			return err
		}
		rel, err := filepath.Rel(outDir, p)
		if err != nil {
			return err
		}
		seen[filepath.ToSlash(rel)] = true
		return nil
	})
	if err != nil || len(seen) != len(expected) {
		return false
	}
	for rel := range seen {
		if !expected[rel] {
			return false
		}
	}
	for _, name := range names {
		if !fileContentHashEqual(filepath.Join(outDir, name), files[name]) {
			return false
		}
	}
	return true
}

func fileContentHashEqual(path string, content []byte) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() != int64(len(content)) {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	want := sha256.Sum256(content)
	return hex.EncodeToString(h.Sum(nil)) == hex.EncodeToString(want[:])
}

func uniqueSibling(parent, prefix string) (string, error) {
	for attempt := 0; attempt < 16; attempt++ {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		candidate := filepath.Join(parent, "."+prefix+hex.EncodeToString(b[:]))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("unable to allocate unique staging path")
}
