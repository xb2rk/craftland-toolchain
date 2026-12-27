package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func sampleIdentity() Identity {
	return Identity{
		Producer:         "compiler-v2",
		ProducerVersion:  "0.1.0",
		SchemaVersion:    "ob56-wire-1",
		ValidatorVersion: "r1",
		DialectID:        "ob56",
		CompilerHash:     strings.Repeat("a", 64),
		LibrariesHash:    strings.Repeat("b", 64),
		MirrorHash:       strings.Repeat("c", 64),
		ProfileHash:      strings.Repeat("d", 64),
		SourcesDigest:    strings.Repeat("e", 64),
		EditorDigest:     strings.Repeat("f", 64),
	}
}

func TestIdentityDeterministicAndDomainSeparated(t *testing.T) {
	a := ComputeIdentity(sampleIdentity())
	b := ComputeIdentity(sampleIdentity())
	if a != b {
		t.Fatalf("identity not deterministic: %s != %s", a.Key, b.Key)
	}
	if err := VerifyIdentity(a); err != nil {
		t.Fatalf("VerifyIdentity failed on computed identity: %v", err)
	}
	// Swapping two equal-shaped digests across distinct fields must change key.
	swapped := sampleIdentity()
	swapped.CompilerHash, swapped.LibrariesHash = swapped.LibrariesHash, swapped.CompilerHash
	if ComputeIdentity(swapped).Key == a.Key {
		t.Fatal("identity fields not domain-separated")
	}
}

func TestIdentityChangesWhenAnyFieldChanges(t *testing.T) {
	base := ComputeIdentity(sampleIdentity()).Key
	mutations := []func(*Identity){
		func(i *Identity) { i.Producer = "other" },
		func(i *Identity) { i.ProducerVersion = "0.1.1" },
		func(i *Identity) { i.SchemaVersion = "ob57-wire-1" },
		func(i *Identity) { i.ValidatorVersion = "r2" },
		func(i *Identity) { i.DialectID = "ob57" },
		func(i *Identity) { i.SourcesDigest = strings.Repeat("1", 64) },
		func(i *Identity) { i.EditorDigest = strings.Repeat("2", 64) },
		func(i *Identity) { i.Flags.Debug = true },
		func(i *Identity) { i.Flags.Optimize = true },
	}
	for idx, mutate := range mutations {
		id := sampleIdentity()
		mutate(&id)
		if got := ComputeIdentity(id).Key; got == base {
			t.Fatalf("mutation %d did not change identity key", idx)
		}
	}
	bad := ComputeIdentity(sampleIdentity())
	bad.Key = strings.Repeat("0", 64)
	if err := VerifyIdentity(bad); err == nil {
		t.Fatal("VerifyIdentity accepted tampered key")
	}
}

func TestVerifyProofCanonicalOrderAndDuplicates(t *testing.T) {
	artifacts := []Artifact{
		{Kind: ArtifactManifest, Path: "ScriptManifest.json", Bytes: []byte("{}")},
		{Kind: ArtifactAssembly, Path: "A.fccb", Bytes: []byte("assembly")},
		{Kind: ArtifactGraph, Path: "B", Bytes: []byte("graph")},
	}
	id := ComputeIdentity(sampleIdentity())
	proof := ProofFor(id, artifacts)
	// A wire/decoder may deliver proof files in any order; canonical verification
	// must accept a permutation but reject duplicate or missing entries.
	permuted := Proof{Identity: proof.Identity, Files: []FileDigest{proof.Files[2], proof.Files[0], proof.Files[1]}}
	if err := VerifyProof(permuted, artifacts); err != nil {
		t.Fatalf("permuted proof rejected: %v", err)
	}
	dup := Proof{Identity: proof.Identity, Files: append(append([]FileDigest(nil), proof.Files...), proof.Files[0])}
	if err := VerifyProof(dup, artifacts); err == nil {
		t.Fatal("duplicate proof entry accepted")
	}
	// Identity domain tag must be present so keys cannot collide with a raw
	// concatenation of the same fields in another format.
	raw := sha256.Sum256([]byte(id.Producer + id.ProducerVersion + id.SourcesDigest))
	if id.Key == hex.EncodeToString(raw[:]) {
		t.Fatal("identity missing domain separation tag")
	}
}

func TestVerifyProofRejectsMutatedArtifact(t *testing.T) {
	artifacts := []Artifact{
		{Kind: ArtifactManifest, Path: "ScriptManifest.json", Bytes: []byte("{}")},
		{Kind: ArtifactAssembly, Path: "A.fccb", Bytes: []byte("assembly")},
	}
	id := ComputeIdentity(sampleIdentity())
	proof := ProofFor(id, artifacts)
	if err := VerifyProof(proof, artifacts); err != nil {
		t.Fatalf("VerifyProof failed: %v", err)
	}
	tampered := []Artifact{artifacts[0], {Kind: ArtifactAssembly, Path: "A.fccb", Bytes: []byte("changed")}}
	if err := VerifyProof(proof, tampered); err == nil {
		t.Fatal("VerifyProof accepted mutated artifact")
	}
}
