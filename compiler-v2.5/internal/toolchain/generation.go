package toolchain

import (
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/source"
)

// Generation is immutable toolchain data for one compile session.
// Mirror and Libs are set by NewGenerationFromInputs; EditorLibs
// and EditorStable by NewGenerationFull; they are nil for a
// descriptor-only generation built by NewGeneration.
//
// Digest always holds the semantic digest: identity over stable
// content only. RawDigest additionally covers raw EditorGen lib
// bytes (audit; changes on every editor regeneration). This split
// is the V1/V2 lesson of DEBT-009: volatile registration IDs must
// not bust identity.
type Generation struct {
	ID         string
	Descriptor *dialect.Descriptor
	Mirror     *Mirror
	Libs       []source.File
	EditorLibs []source.File
	// EditorMirror is the parsed EditorGenSymbol.json snapshot
	// (editor enums/components/events), nil when not loaded.
	EditorMirror *EditorMirror
	// EditorStable is the stable EditorGen fingerprint projection
	// (see EditorFingerprintParts); empty when no editor tier.
	EditorStable   string
	Digest         contract.Digest // semantic digest
	RawDigest      contract.Digest
	SemanticDigest contract.Digest
}

// NewGeneration builds a deterministic generation from loaded descriptor data.
// Actual file loading/verification is added when pinned formats are wired.
func NewGeneration(id string, desc *dialect.Descriptor) *Generation {
	g := &Generation{ID: id, Descriptor: desc}
	g.Digest = contract.SumParts([]byte(id), descDigest(desc))
	g.RawDigest = g.Digest
	g.SemanticDigest = g.Digest
	return g
}

// NewGenerationFromInputs builds a generation including the builtin
// mirror and library sources. The digest covers the ID, descriptor,
// mirror tables, and each lib digest in order, so any input change
// (including mirror ID drift) produces a different generation.
func NewGenerationFromInputs(id string, desc *dialect.Descriptor, mirror *Mirror, libs []source.File) *Generation {
	return NewGenerationFull(id, desc, mirror, libs, nil, "", nil)
}

// NewGenerationFull additionally records EditorGen lib sources and
// the editor stable fingerprint. RawDigest covers every input byte
// digest including editor libs; SemanticDigest (also in Digest)
// covers the same stable inputs but replaces editor lib digests
// with the stable fingerprint, so a regeneration that only
// rerandomizes volatile IDs keeps the semantic identity.
func NewGenerationFull(id string, desc *dialect.Descriptor, mirror *Mirror, libs, editorLibs []source.File, editorStable string, editorMirror *EditorMirror) *Generation {
	g := &Generation{ID: id, Descriptor: desc, Mirror: mirror, Libs: libs, EditorLibs: editorLibs, EditorStable: editorStable, EditorMirror: editorMirror}
	base := [][]byte{[]byte(id), descDigest(desc)}
	if mirror != nil {
		d := mirror.Digest()
		base = append(base, []byte("mirror"), d[:])
	} else {
		base = append(base, []byte("mirror:none"))
	}
	if editorMirror != nil {
		d := editorMirror.Digest()
		base = append(base, []byte("editormirror"), d[:])
	} else {
		base = append(base, []byte("editormirror:none"))
	}
	for _, f := range libs {
		base = append(base, []byte("lib"), []byte(f.Path), f.Digest[:])
	}
	rawParts := append([][]byte{}, base...)
	for _, f := range editorLibs {
		rawParts = append(rawParts, []byte("editorlib"), []byte(f.Path), f.Digest[:])
	}
	semParts := append([][]byte{}, base...)
	semParts = append(semParts, []byte("editor-semantic"), []byte(editorStable))
	g.RawDigest = contract.SumParts(rawParts...)
	g.SemanticDigest = contract.SumParts(semParts...)
	g.Digest = g.SemanticDigest
	return g
}

func descDigest(desc *dialect.Descriptor) []byte {
	if desc == nil {
		return nil
	}
	d := desc.Digest()
	return d[:]
}
