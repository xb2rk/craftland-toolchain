package compiler

import (
	"path/filepath"
	"strings"
)

// localImportPath resolves an import target relative to file within
// the project (slash paths, local-only).
func localImportPath(file, target string) string {
	local := strings.TrimPrefix(target, "./Assets/")
	if filepath.IsAbs(target) {
		return ""
	}
	if local == target {
		local = filepath.Join(filepath.Dir(file), target)
	}
	name := filepath.ToSlash(filepath.Clean(local))
	if !filepath.IsLocal(name) || name == "." {
		return ""
	}
	return name
}

// pathBase returns the final element of a slash path. Import-target
// resolution by basename lives in internal/alloc (topoOrder); this
// copy remains for declaration visibility checks.
func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}
