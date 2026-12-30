package toolchain

import (
	"fmt"
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/source"
)

// Generation is immutable toolchain data for one compile session:
// the builtin mirror, library sources, and the editor tier.
//
// Digest always holds the semantic digest: identity over stable
// content only. RawDigest additionally covers raw EditorGen lib
// bytes (audit; changes on every editor regeneration). This
// split is the V1/V2 lesson of DEBT-009: volatile registration
// IDs must not bust identity. The semantic half uses the
// snapshot's canonical digest (registration suffixes normalized,
// everything else strict — see EditorSnapshot.SemanticDigest);
// the raw half keeps the strict snapshot digest.
//
// There is deliberately no dialect.Descriptor field (V3 carried
// one): the dialect carrier table is global immutable vocabulary,
// not per-generation data. If a future OB line needs multiple
// descriptor generations, that is a recorded redesign, not a
// silent field addition (see the archguard field ratchet).
type Generation struct {
	ID         string
	Mirror     *Mirror
	Libs       []source.File
	EditorLibs []source.File
	// Editor is the parsed EditorGenSymbol.json snapshot
	// (prefix, seed, reserved IDs, editor registrations), nil
	// when not loaded.
	Editor *EditorSnapshot
	// EditorStable is the stable EditorGen fingerprint
	// projection (see EditorFingerprintParts); empty when no
	// editor tier.
	EditorStable string
	// EditorVolatile is the volatile generation token (the
	// second EditorFingerprintParts return): ERes/Res entry IDs
	// after registration normalization. It is NOT part of the
	// semantic digest, but the session L3 key carries it (with
	// the Res suffix) so a bundle compiled under a superseded
	// editor snapshot is never served across sessions — see
	// session cache.go. Empty when no editor tier.
	EditorVolatile string
	Digest         contract.Digest // semantic digest
	RawDigest      contract.Digest
	SemanticDigest contract.Digest
}

// SeedEff is the allocator seed for this generation: the editor
// snapshot UIDSeed raised to the dialect floor, or the floor alone
// without an editor tier. Session passes it to the allocator
// verbatim; no other layer recomputes the seed (Audit-1 D0: the
// seed is generation data, like V1 Context.Symbol.Seed).
func (g *Generation) SeedEff() dialect.ID {
	if g == nil || g.Editor == nil {
		return dialect.IDFloor
	}
	return dialect.ID(g.Editor.EffectiveSeed(uint64(dialect.IDFloor)))
}

// Reserved returns a copy of the editor-reserved ID set (IDs the
// allocator must never mint), or an empty set without an editor
// tier. The copy keeps generation state immutable for callers.
func (g *Generation) Reserved() map[dialect.ID]bool {
	out := map[dialect.ID]bool{}
	if g == nil || g.Editor == nil {
		return out
	}
	for id := range g.Editor.Reserved {
		out[id] = true
	}
	return out
}

// IdentityParts lists, in canonical order, every input that can
// change the compiled output for a request shape: the semantic
// generation digest (mirror + editor stable tier + library
// digests; volatile editor registrations excluded), the project
// sources digest, mode, manifest flag, platform gate and the
// effective seed. This list has exactly one owner:
// session's L3 cache key and backend's BundleIdentity are two
// different hashes (different namespaces/version strings) over
// this same list, so the parts can never drift apart. Callers
// pass primitives because toolchain cannot import session/sema
// (sema imports toolchain).
func (g *Generation) IdentityParts(sourcesDigest string, mode, gateContext int, manifest, gateEnforce bool) []string {
	return []string{
		g.SemanticDigest.String(),
		sourcesDigest,
		strconv.Itoa(mode),
		strconv.FormatBool(manifest),
		strconv.Itoa(gateContext),
		strconv.FormatBool(gateEnforce),
		strconv.FormatInt(int64(g.SeedEff()), 10),
	}
}

// NewGenerationFull additionally records EditorGen lib sources,
// the parsed editor snapshot, and its stable fingerprint.
// RawDigest covers every input byte digest including editor
// libs and the strict snapshot digest; SemanticDigest (also in
// Digest) covers the same stable inputs but replaces editor lib
// digests with the stable fingerprint and the strict snapshot
// digest with its canonical form (registration suffixes
// normalized), so a regeneration that only rerandomizes the Res
// registration suffix keeps the semantic identity while real
// producer-state changes (enum IDs/values, collected items)
// still bust it.
func NewGenerationFull(id string, mirror *Mirror, libs, editorLibs []source.File, editorStable string, editor *EditorSnapshot) *Generation {
	g := &Generation{ID: id, Mirror: mirror, Libs: libs, EditorLibs: editorLibs, EditorStable: editorStable, Editor: editor}
	base := [][]byte{[]byte(id)}
	semBase := [][]byte{[]byte(id)}
	if mirror != nil {
		d := mirror.Digest()
		base = append(base, []byte("mirror"), d[:])
		semBase = append(semBase, []byte("mirror"), d[:])
	} else {
		base = append(base, []byte("mirror:none"))
		semBase = append(semBase, []byte("mirror:none"))
	}
	if editor != nil {
		d := editor.Digest()
		base = append(base, []byte("editor"), d[:])
		sd := editor.SemanticDigest()
		semBase = append(semBase, []byte("editor"), sd[:])
	} else {
		base = append(base, []byte("editor:none"))
		semBase = append(semBase, []byte("editor:none"))
	}
	for _, f := range libs {
		base = append(base, []byte("lib"), []byte(f.Path), f.Digest[:])
		semBase = append(semBase, []byte("lib"), []byte(f.Path), f.Digest[:])
	}
	rawParts := append([][]byte{}, base...)
	for _, f := range editorLibs {
		rawParts = append(rawParts, []byte("editorlib"), []byte(f.Path), f.Digest[:])
	}
	g.RawDigest = contract.SumParts(rawParts...)
	if editor == nil && editorStable == "" && len(editorLibs) == 0 {
		// No editor tier: nothing volatile to abstract away, so
		// the semantic identity is the raw identity.
		g.SemanticDigest = g.RawDigest
	} else {
		semParts := append([][]byte{}, semBase...)
		semParts = append(semParts, []byte("editor-semantic"), []byte(editorStable))
		g.SemanticDigest = contract.SumParts(semParts...)
	}
	g.Digest = g.SemanticDigest
	return g
}

// ValidatePins fails closed when this generation's mirror drifts
// from the dialect pin table. Session must call it at
// generation-construction time; a nil mirror is an error, not a
// silent pass.
func (g *Generation) ValidatePins() error {
	if g == nil || g.Mirror == nil {
		return fmt.Errorf("toolchain: generation without mirror")
	}
	return g.Mirror.ValidatePins()
}
