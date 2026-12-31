package bind

// AllObjectTypes reports whether every part ID is the object carrier
// (0) and at least one part exists.
func AllObjectTypes(parts []uint64) bool {
	for _, id := range parts {
		if id != 0 {
			return false
		}
	}
	return len(parts) > 0
}
