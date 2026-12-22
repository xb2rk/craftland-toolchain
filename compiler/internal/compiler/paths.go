package compiler

import "strings"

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
