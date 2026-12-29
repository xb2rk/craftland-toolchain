package backend

import (
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

func testInputs() PreparedInputs {
	gen := toolchain.NewGenerationFull("test", nil,
		[]source.File{{Path: "Lib.fcc", Bytes: []byte("func F()")}}, nil, "stable:x", nil)
	files := []source.File{
		{Path: "Assets/Main.fcg", Bytes: []byte("static graph Main {}")},
		{Path: "Assets/Types.fcc", Bytes: []byte("component C {}")},
	}
	return PreparedInputs{
		ProjectID:     "test",
		Generation:    gen,
		Files:         files,
		SourcesDigest: source.DigestFiles(files),
		SourceCount:   len(files),
	}
}

var testParams = identityParams{mode: 0, manifest: true, gateContext: 0, gateEnforce: true}

// Identity must be a pure function of the prepared inputs and
// request shape: same inputs, same key, on every call and every
// machine (no paths, no timestamps, no map order).
func TestIdentityDeterministicAndSensitive(t *testing.T) {
	in := testInputs()
	a := in.Identity(testParams)
	b := testInputs().Identity(testParams)
	if a.Key == "" || a.Key != b.Key {
		t.Fatalf("identity key not deterministic: %q vs %q", a.Key, b.Key)
	}
	if err := VerifyIdentity(a); err != nil {
		t.Fatalf("VerifyIdentity: %v", err)
	}
	a.SourcesDigest = "tampered"
	if err := VerifyIdentity(a); err == nil {
		t.Fatal("VerifyIdentity accepted tampered identity")
	}
	changed := testInputs()
	changed.SourcesDigest = source.DigestFiles([]source.File{{Path: "Assets/Main.fcg", Bytes: []byte("x")}})
	if got := changed.Identity(testParams); got.Key == b.Key {
		t.Fatal("identity key insensitive to sources digest change")
	}
	params2 := testParams
	params2.manifest = false
	if got := in.Identity(params2); got.Key == b.Key {
		t.Fatal("identity key insensitive to manifest flag change")
	}
}

// Proof must verify against the exact files it was built from
// and reject any tampering (content, missing file, extra file).
func TestProofRoundTripAndTamper(t *testing.T) {
	id := testInputs().Identity(testParams)
	files := map[string][]byte{
		"blob1":                         {1, 2, 3},
		assembly.ScriptManifestFileName: []byte(`{"GraphID2Path":{}}`),
	}
	proof := ProofFor(id, files)
	if err := VerifyProof(proof, files); err != nil {
		t.Fatalf("VerifyProof round-trip: %v", err)
	}
	tampered := map[string][]byte{
		"blob1":                         {1, 2, 4},
		assembly.ScriptManifestFileName: files[assembly.ScriptManifestFileName],
	}
	if err := VerifyProof(proof, tampered); err == nil {
		t.Fatal("VerifyProof accepted tampered file contents")
	}
	extra := map[string][]byte{
		"blob1":                         {1, 2, 3},
		"extra":                         {9},
		assembly.ScriptManifestFileName: files[assembly.ScriptManifestFileName],
	}
	if err := VerifyProof(proof, extra); err == nil {
		t.Fatal("VerifyProof accepted extra file")
	}
	if got := BundleDigest(files); got == "" || got != BundleDigest(map[string][]byte{
		assembly.ScriptManifestFileName: files[assembly.ScriptManifestFileName],
		"blob1":                         {1, 2, 3},
	}) {
		t.Fatalf("BundleDigest not order-independent: %s", got)
	}
	// Digests pin exact bytes.
	sum := FileDigests(map[string][]byte{"a": []byte("abc")})["a"]
	if want := "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; sum != want {
		t.Fatalf("FileDigests(abc) = %s, want sha256 %s", sum, want)
	}
}
