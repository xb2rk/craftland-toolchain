package contract

import "slices"

// SortedKeys returns the map keys in deterministic sorted order.
// This is the single sorted-keys helper for the tree: every
// map iteration whose order can reach observable output goes
// through here (registry building in V3 used it ~20 times).
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
