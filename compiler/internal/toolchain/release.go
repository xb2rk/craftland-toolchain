package toolchain

import (
	"os"
	"path/filepath"
	"strings"
)

// ReleaseDirUnder maps a Craftland Studio install root to its
// stock release directory. Single owner for the install-root
// layout shared by backend loading and the Studio slot wrapper.
func ReleaseDirUnder(studioRoot string) string {
	return filepath.Join(studioRoot, "resources", "LocalData", "Utilities", "UGCLanguage", "release")
}

// StandardReleaseDirs lists the stock release dir under each
// standard Studio install root: per-user (%LOCALAPPDATA%Programs)
// and machine-wide Program Files (both bitnesses), deduplicated
// case-insensitively. Existence is the caller's check; this list
// only names the candidates.
func StandardReleaseDirs() []string {
	dirs := []string{}
	seen := map[string]bool{}
	add := func(d string) {
		key := strings.ToLower(filepath.Clean(d))
		if d != "" && !seen[key] {
			seen[key] = true
			dirs = append(dirs, d)
		}
	}
	if cache, err := os.UserCacheDir(); err == nil {
		add(filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			add(ReleaseDirUnder(filepath.Join(root, "Craftland Studio")))
		}
	}
	return dirs
}
