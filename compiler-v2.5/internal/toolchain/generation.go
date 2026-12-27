package toolchain

import (
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
)

// Generation is immutable toolchain data for one compile session.
type Generation struct {
	ID         string
	Descriptor *dialect.Descriptor
	Digest     contract.Digest
}

// NewGeneration builds a deterministic generation from loaded descriptor data.
// Actual file loading/verification is added when pinned formats are wired.
func NewGeneration(id string, desc *dialect.Descriptor) *Generation {
	g := &Generation{ID: id, Descriptor: desc}
	g.Digest = contract.SumParts([]byte(id), descDigest(desc))
	return g
}

func descDigest(desc *dialect.Descriptor) []byte {
	if desc == nil {
		return nil
	}
	d := desc.Digest()
	return d[:]
}
