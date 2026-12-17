package contract

import (
	"bytes"
	"testing"
)

func sampleInputs() PreparedInputs {
	return PreparedInputs{
		ProjectID:     "demo",
		Kind:          InvocationPreview,
		Root:          `C:\local\project`,
		AssetsDir:     `C:\local\project\Assets`,
		DialectID:     "ob56-1.14.0",
		CompilerHash:  "3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c",
		LibrariesHash: "d2074b18045071e9351b67b92c21eb2bf6c32c2cd9f8f520d8db0d2886bbd0c2",
		MirrorHash:    "655e0099ad23ad1131ec72f846e4d4797bc2848196a2f93fb40a0acd8e1898ba",
		ProfileHash:   "profile", RegistryHash: "registry",
		EditorStable: "stable", EditorVolatile: "volatile",
		Seed: 100017, EffectiveSeed: 100017,
		Sources: []SourceFile{
			{Path: "B.fcg", SHA256: "bb", Size: 2},
			{Path: "A.fcg", SHA256: "aa", Size: 1},
		},
		EditorGenFiles: []SourceFile{{Path: "EditorGenSymbol.json", SHA256: "cc", Size: 3}},
	}
}

func idFor(in PreparedInputs) BundleIdentity {
	return in.Identity(GeneratorName, GeneratorVersion, ValidatorVersion)
}

func TestIdentityCanonicalAndOrderIndependent(t *testing.T) {
	in := sampleInputs()
	a := idFor(in)
	in2 := sampleInputs()
	in2.Sources[0], in2.Sources[1] = in2.Sources[1], in2.Sources[0]
	b := idFor(in2)
	if a != b {
		t.Fatalf("source slice order changed identity:\n%+v\n%+v", a, b)
	}
	if err := VerifyIdentity(a); err != nil {
		t.Fatalf("VerifyIdentity: %v", err)
	}
	if got := idFor(sampleInputs()); got.Key != a.Key {
		t.Fatalf("identity not deterministic: %s vs %s", got.Key, a.Key)
	}
}

func TestIdentityExcludesLocalPathsAndWorkers(t *testing.T) {
	a := idFor(sampleInputs())
	in := sampleInputs()
	in.Root = `D:\other-machines\project`
	in.AssetsDir = `D:\other-machines\project\Assets`
	in.EditorGenDir = `D:\tmp\editorGen`
	in.CompilerPath = `D:\tools\fccompile.exe`
	in.ToolchainDir = `D:\tools`
	if b := idFor(in); a != b {
		t.Fatalf("local paths leaked into identity:\n%+v\n%+v", a, b)
	}
}

func TestIdentitySensitiveToOutputFields(t *testing.T) {
	base := idFor(sampleInputs())
	changes := []struct {
		name string
		edit func(*PreparedInputs)
	}{
		{"source digest", func(in *PreparedInputs) { in.Sources[0].SHA256 = "changed" }},
		{"source path", func(in *PreparedInputs) { in.Sources[0].Path = "C.fcg" }},
		{"extra source", func(in *PreparedInputs) { in.Sources = append(in.Sources, SourceFile{Path: "C.fcg"}) }},
		{"editor digest", func(in *PreparedInputs) { in.EditorGenFiles[0].SHA256 = "changed" }},
		{"editor stable", func(in *PreparedInputs) { in.EditorStable = "stable2" }},
		{"editor volatile", func(in *PreparedInputs) { in.EditorVolatile = "volatile2" }},
		{"dialect", func(in *PreparedInputs) { in.DialectID = "other" }},
		{"compiler", func(in *PreparedInputs) { in.CompilerHash = "other" }},
		{"libraries", func(in *PreparedInputs) { in.LibrariesHash = "other" }},
		{"mirror", func(in *PreparedInputs) { in.MirrorHash = "other" }},
		{"profile", func(in *PreparedInputs) { in.ProfileHash = "other" }},
		{"registry", func(in *PreparedInputs) { in.RegistryHash = "other" }},
		{"seed", func(in *PreparedInputs) { in.Seed++ }},
		{"effective seed", func(in *PreparedInputs) { in.EffectiveSeed++ }},
		{"debug", func(in *PreparedInputs) { in.Debug = true }},
		{"optimize", func(in *PreparedInputs) { in.Optimize = true }},
	}
	for _, tc := range changes {
		in := sampleInputs()
		tc.edit(&in)
		if got := idFor(in); got.Key == base.Key {
			t.Errorf("%s: identity did not change", tc.name)
		}
	}
	// Producer and validator versions are part of the identity namespace.
	if got := sampleInputs().Identity("other-producer", GeneratorVersion, ValidatorVersion); got.Key == base.Key {
		t.Error("producer name did not affect identity")
	}
	if got := sampleInputs().Identity(GeneratorName, "0.0.0", ValidatorVersion); got.Key == base.Key {
		t.Error("producer version did not affect identity")
	}
}

func TestVerifyIdentityDetectsTamper(t *testing.T) {
	id := idFor(sampleInputs())
	id.Debug = true
	if err := VerifyIdentity(id); err == nil {
		t.Fatal("tampered identity accepted")
	}
}

func TestProofDeterministicAndVerifiesFiles(t *testing.T) {
	id := idFor(sampleInputs())
	files := map[string][]byte{
		"ScriptManifest.json": []byte("{\"GraphID2Path\":{}}\n"),
		"blob":                []byte("graph"),
	}
	proof := ProofFor(id, files)
	if proof.Version != ValidatorVersion {
		t.Fatal("proof version mismatch")
	}
	if proof.GeneratedAtUnix != 0 {
		t.Fatal("deterministic proof must not carry wall-clock timestamp")
	}
	if err := VerifyProof(proof, files); err != nil {
		t.Fatalf("valid proof rejected: %v", err)
	}
	// File content change.
	bad := map[string][]byte{
		"ScriptManifest.json": files["ScriptManifest.json"],
		"blob":                []byte("different"),
	}
	if err := VerifyProof(proof, bad); err == nil {
		t.Fatal("content tamper accepted")
	}
	// Extra/missing file.
	extra := map[string][]byte{"ScriptManifest.json": files["ScriptManifest.json"], "blob": files["blob"], "extra": []byte("x")}
	if err := VerifyProof(proof, extra); err == nil {
		t.Fatal("extra file accepted")
	}
	missing := map[string][]byte{"ScriptManifest.json": files["ScriptManifest.json"]}
	if err := VerifyProof(proof, missing); err == nil {
		t.Fatal("missing file accepted")
	}
	// Tampered digest map.
	badProof := proof
	badProof.Files = cloneStrings(proof.Files)
	badProof.Files["blob"] = "deadbeef"
	if err := VerifyProof(badProof, files); err == nil {
		t.Fatal("tampered proof digest accepted")
	}
	// Tampered total bytes.
	badProof = proof
	badProof.TotalBytes++
	if err := VerifyProof(badProof, files); err == nil {
		t.Fatal("tampered total bytes accepted")
	}
	// Tampered manifest digest.
	badProof = proof
	badProof.ManifestDigest = "deadbeef"
	if err := VerifyProof(badProof, files); err == nil {
		t.Fatal("tampered manifest digest accepted")
	}
	if !bytes.Equal([]byte(FileDigests(files)["blob"]), []byte(ProofFor(id, files).Files["blob"])) {
		t.Fatal("file digest nondeterministic")
	}
}

func cloneStrings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
