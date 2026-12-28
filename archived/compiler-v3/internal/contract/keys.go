package contract

import "sort"

// SortedKeys returns the map keys in deterministic sorted order.
// This is the single sorted-keys helper for the whole tree
// (sema/toolchain previously carried identical copies).
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
