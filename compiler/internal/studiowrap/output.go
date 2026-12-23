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
	"sort"
	"strings"
	"sync"

	"craftland/compiler/cache"
	"craftland/compiler/internal/parallel"
)

// writeBundleAtomic writes the output tree into a sibling staging directory
// and swaps it into place, preserving the previous output if any step fails.
func writeBundleAtomic(outDir string, files map[string][]byte) error {
	return writeBundleAtomicFromCache(outDir, files, "", false)
}

// writeBundleAtomicFromCache is writeBundleAtomic with an optional
// hardlink source: when cacheFilesDir is the published L3 entry's
// files/ directory and allowHardlink is set, unchanged files are
// linked from the cache entry (same volume — the stage dir is a
// sibling of the output) instead of copying bytes. Any link failure
// falls back to writing the bytes.
func writeBundleAtomicFromCache(outDir string, files map[string][]byte, cacheFilesDir string, allowHardlink bool) error {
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
	// No whole-directory hash fast path: Studio deletes the compiled
	// output before every compile, so it almost never hits, and it
	// costs a full read+hash of the output tree when it misses.
	// Stage writes are independent per file; run them in parallel.
	// Unchanged files are reused via hardlink where possible (same
	// volume: stage is a sibling of outDir); any link failure falls
	// back to writing the bytes.
	var stageMu sync.Mutex
	var stageErr error
	parallel.ForContext(context.Background(), parallel.DefaultWorkers(), len(names), func(_, j int) {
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
		if allowHardlink && cacheFilesDir != "" {
			if err := os.Link(filepath.Join(cacheFilesDir, name), path); err == nil {
				return
			}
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
