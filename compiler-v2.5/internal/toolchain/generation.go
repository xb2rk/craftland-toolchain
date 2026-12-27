package toolchain

import (
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/source"
)

// Generation is immutable toolchain data for one compile session.
// Mirror and Libs are set by NewGenerationFromInputs; they are nil
// for a descriptor-only generation built by NewGeneration.
type Generation struct {
	ID         string
	Descriptor *dialect.Descriptor
	Mirror     *Mirror
	Libs       []source.File
	Digest     contract.Digest
}

// NewGeneration builds a deterministic generation from loaded descriptor data.
// Actual file loading/verification is added when pinned formats are wired.
func NewGeneration(id string, desc *dialect.Descriptor) *Generation {
	g := &Generation{ID: id, Descriptor: desc}
	g.Digest = contract.SumParts([]byte(id), descDigest(desc))
	return g
}

// NewGenerationFromInputs builds a generation including the builtin
// mirror and library sources. The digest covers the ID, descriptor,
// mirror tables, and each lib digest in order, so any input change
// (including mirror ID drift) produces a different generation.
func NewGenerationFromInputs(id string, desc *dialect.Descriptor, mirror *Mirror, libs []source.File) *Generation {
	g := &Generation{ID: id, Descriptor: desc, Mirror: mirror, Libs: libs}
	parts := [][]byte{[]byte(id), descDigest(desc)}
	if mirror != nil {
		d := mirror.Digest()
		parts = append(parts, []byte("mirror"), d[:])
	} else {
		parts = append(parts, []byte("mirror:none"))
	}
	for _, f := range libs {
		parts = append(parts, []byte("lib"), []byte(f.Path), f.Digest[:])
	}
	g.Digest = contract.SumParts(parts...)
	return g
}

func descDigest(desc *dialect.Descriptor) []byte {
	if desc == nil {
		return nil
	}
	d := desc.Digest()
	return d[:]
}
