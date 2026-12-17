// Package pathutil normalizes filesystem paths shared by the staging tools.
package pathutil

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
)

// FileExists reports whether path exists and is not a directory.
// It is the consolidated form of the fileExists copies formerly
// duplicated in spawn, audit, gen and cli: any os.Stat error
// (missing, dangling symlink, permission) and directories report
// false; any other existing path reports true.
func FileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Resolve canonicalizes the existing prefix of a proposed output path.
// EvalSymlinks alone leaves missing outputs under Windows short names while
// expanding their existing parents, breaking comparisons with filepath.Rel.
func Resolve(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			if dir == abs {
				return resolved
			}
			suffix, err := filepath.Rel(dir, abs)
			if err == nil {
				return filepath.Join(resolved, suffix)
			}
			return abs
		}
		if filepath.Dir(dir) == dir {
			return abs
		}
	}
}

// LockNameForCwd is v1's lock file name: hex of the first 8 bytes of
// sha256(cwd), plus ".lock" (16 hex chars + suffix).
func LockNameForCwd(cwd string) string {
	sum := sha256.Sum256([]byte(cwd))
	return hex.EncodeToString(sum[:8]) + ".lock"
}
