package syntax

// ProjectIndex is the indexed declaration surface of a whole project:
// its files and deterministic source order. Pipeline state (bundle
// profiling) and the declaration registry live outside it (see
// internal/bind), so later zones depend only on this data shape.
type ProjectIndex struct {
	Files map[string]*FileIndex `json:"files"`
	Order []string              `json:"order"`
}
