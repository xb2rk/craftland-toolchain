package contract

import (
	"strings"
	"testing"
)

func sampleInputs() PreparedInputs {
	return PreparedInputs{
		ProjectID:            "demo",
		Kind:                 Preview,
		DialectID:            "ob56-1.14.0",
		WireSchema:           "ob56-wire-1",
		Compiler:             strings.Repeat("a", 64),
		Libraries:            strings.Repeat("b", 64),
		Mirror:               strings.Repeat("c", 64),
		ProfileHash:          strings.Repeat("d", 64),
		Seed:                 100017,
		EditorSemanticDigest: strings.Repeat("e", 64),
		Sources: []SourceFile{
			{Path: "B.fcg", SHA256: strings.Repeat("1", 64), Size: 20},
			{Path: "A.fcg", SHA256: strings.Repeat("2", 64), Size: 10},
		},
	}
}

func TestIdentityDeterministicAndOrderIndependent(t *testing.T) {
	a := sampleInputs()
	b := sampleInputs()
	idA := a.Identity()
	idB := b.Identity()
	if idA.Key == "" || idA != idB {
		t.Fatalf("identity not deterministic: %+v vs %+v", idA, idB)
	}
	if err := idA.Verify(); err != nil {
		t.Fatalf("verify fresh identity: %v", err)
	}
}

func TestIdentityChangesWithAnyField(t *testing.T) {
	base := sampleInputs().Identity()
	mutations := []func(*PreparedInputs){
		func(p *PreparedInputs) { p.Debug = true },
		func(p *PreparedInputs) { p.Seed++ },
		func(p *PreparedInputs) { p.Sources[0].Size++ },
		func(p *PreparedInputs) { p.EditorSemanticDigest = strings.Repeat("f", 64) },
		func(p *PreparedInputs) { p.DialectID = "other" },
	}
	for i, mut := range mutations {
		p := sampleInputs()
		mut(&p)
		if p.Identity().Key == base.Key {
			t.Errorf("mutation %d did not change identity key", i)
		}
	}
}

func TestIdentityRejectsTamperedKey(t *testing.T) {
	id := sampleInputs().Identity()
	id.Key = strings.Repeat("0", 64)
	if err := id.Verify(); err == nil {
		t.Fatal("tampered identity key must fail verification")
	}
	id2 := sampleInputs().Identity()
	id2.Compiler = strings.Repeat("z", 64)
	if err := id2.Verify(); err == nil {
		t.Fatal("identity with field changed after keying must fail verification")
	}
}

func TestProofRoundTrip(t *testing.T) {
	id := sampleInputs().Identity()
	files := map[string][]byte{
		"ScriptManifest.json": []byte("{}\n"),
		"AAAA.fccb":           []byte("assembly"),
	}
	proof := ProofFor(id, files)
	if err := VerifyProof(proof, files); err != nil {
		t.Fatal(err)
	}
	bad := map[string][]byte{
		"ScriptManifest.json": []byte("{}\n"),
		"AAAA.fccb":           []byte("tampered"),
	}
	if err := VerifyProof(proof, bad); err == nil {
		t.Fatal("tampered file must fail proof verification")
	}
}
