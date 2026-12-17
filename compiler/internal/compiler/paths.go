package compiler

import "strings"

// Relative import/path helpers shared by binding, allocation and emitters.

func resolveImportTarget(fromFile, target string, idx *ProjectIndex) string {
	dir := pathDir(fromFile)
	joined := cleanSlash(dir + "/" + target)
	if _, ok := idx.Files[joined]; ok {
		return joined
	}
	// basename fallback (unique)
	base := pathBase(joined)
	found := ""
	for p := range idx.Files {
		if pathBase(p) == base {
			if found != "" {
				return ""
			}
			found = p
		}
	}
	return found
}

func pathDir(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}
func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}
func cleanSlash(p string) string {
	parts := strings.Split(p, "/")
	var out []string
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, "/")
}
