package contract

import (
	"crypto/sha256"
	"fmt"
	"sort"
)

// ProofFor computes the canonical digest set of artifacts for id.
func ProofFor(id Identity, artifacts []Artifact) Proof {
	files := make([]FileDigest, len(artifacts))
	for i, a := range artifacts {
		files[i] = FileDigest{Path: a.Path, Digest: sha256.Sum256(a.Bytes)}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return Proof{Identity: id, Files: files}
}

// VerifyProof checks that the proof belongs to id and matches the exact
// artifact file set and contents, independent of emission order.
func VerifyProof(proof Proof, artifacts []Artifact) error {
	if err := VerifyIdentity(proof.Identity); err != nil {
		return fmt.Errorf("contract: proof identity: %w", err)
	}
	want := ProofFor(proof.Identity, artifacts)
	if len(proof.Files) != len(want.Files) {
		return fmt.Errorf("contract: proof file count %d != %d", len(proof.Files), len(want.Files))
	}
	for i := range want.Files {
		if proof.Files[i] != want.Files[i] {
			return fmt.Errorf("contract: proof mismatch at %q", want.Files[i].Path)
		}
	}
	return nil
}
