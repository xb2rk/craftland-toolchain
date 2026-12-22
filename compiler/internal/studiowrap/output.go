package studiowrap

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/cache"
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
	for _, name := range names {
		path := filepath.Join(stage, name)
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return err
		}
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
