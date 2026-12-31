package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// Identity derives the complete bundle identity for the given producer.
// The identity includes source/EditorGen digests, toolchain/profile/registry
// digests, dialect, flags and versions; it excludes absolute paths, worker
// count, timestamps and log level.
func (p PreparedInputs) Identity(producer, producerVersion, validatorVersion string) BundleIdentity {
	sources := SortSourceFiles(p.Sources)
	editorFiles := SortSourceFiles(p.EditorGenFiles)
	raw := digestFileList(editorFiles)
	semantic := p.EditorGenSemanticDigest
	if semantic == "" {
		semantic = raw
	}
	id := BundleIdentity{
		Producer:           producer,
		ProducerVersion:    producerVersion,
		SchemaVersion:      SchemaVersion,
		ValidatorVersion:   validatorVersion,
		DialectID:          p.DialectID,
		CompilerHash:       p.CompilerHash,
		LibrariesHash:      p.LibrariesHash,
		MirrorHash:         p.MirrorHash,
		ProfileHash:        p.ProfileHash,
		RegistryHash:       p.RegistryHash,
		EditorStable:       p.EditorStable,
		EditorVolatile:     p.EditorVolatile,
		Seed:               p.Seed,
		EffectiveSeed:      p.EffectiveSeed,
		Debug:              p.Debug,
		Optimize:           p.Optimize,
		SourcesDigest:      digestFileList(sources),
		EditorGenDigest:    semantic,
		EditorGenRawDigest: raw,
		SourceCount:        len(sources),
		EditorGenFileCount: len(editorFiles),
	}
	id.Key = identityKey(id)
	return id
}

func digestFileList(files []SourceFile) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\x00%d\n", f.Path, f.SHA256, f.Size)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// identityKey hashes the identity payload with Key zeroed. Field order is
// fixed by the struct, and all collections are already canonicalized into
// scalar digests, so the hash is stable across Go versions and map order.
func identityKey(id BundleIdentity) string {
	id.Key = ""
	b, err := json.Marshal(id)
	if err != nil {
		panic(fmt.Sprintf("contract: marshal identity: %v", err))
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// VerifyIdentity checks that id.Key is the canonical hash of its fields.
func VerifyIdentity(id BundleIdentity) error {
	if id.Key == "" {
		return fmt.Errorf("identity key is empty")
	}
	if got := identityKey(id); got != id.Key {
		return fmt.Errorf("identity key mismatch: got %s, want %s", id.Key, got)
	}
	return nil
}

// ProofFor builds a deterministic proof for the given identity and files.
// No wall-clock timestamp is recorded so proofs are reproducible.
func ProofFor(id BundleIdentity, files map[string][]byte) Proof {
	var total int64
	for _, data := range files {
		total += int64(len(data))
	}
	var manifestDigest string
	if data, ok := files["ScriptManifest.json"]; ok {
		sum := sha256.Sum256(data)
		manifestDigest = hex.EncodeToString(sum[:])
	}
	return Proof{
		Version:        ValidatorVersion,
		Identity:       id,
		Files:          FileDigests(files),
		ManifestDigest: manifestDigest,
		TotalBytes:     total,
	}
}

// VerifyProof independently recomputes every proof field from files and
// rejects any mismatch in identity or file digests.
func VerifyProof(proof Proof, files map[string][]byte) error {
	if proof.Version == "" {
		return fmt.Errorf("proof missing version")
	}
	if err := VerifyIdentity(proof.Identity); err != nil {
		return err
	}
	if err := VerifyFileDigests(files, proof.Files); err != nil {
		return err
	}
	var total int64
	for _, data := range files {
		total += int64(len(data))
	}
	if total != proof.TotalBytes {
		return fmt.Errorf("proof total bytes mismatch: got %d, want %d", total, proof.TotalBytes)
	}
	if data, ok := files["ScriptManifest.json"]; ok {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != proof.ManifestDigest {
			return fmt.Errorf("proof manifest digest mismatch")
		}
	} else if proof.ManifestDigest != "" {
		return fmt.Errorf("proof references missing manifest")
	}
	return nil
}

// BundleDigest hashes the output file set canonically (sorted paths, length
// prefixed contents). It is used as the bundle content digest in proofs.
func BundleDigest(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		data := files[name]
		fmt.Fprintf(h, "%s\x00%d\n", name, len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// FileDigests returns path -> sha256 hex for every file in sorted order.
func FileDigests(files map[string][]byte) map[string]string {
	out := make(map[string]string, len(files))
	for name, data := range files {
		sum := sha256.Sum256(data)
		out[name] = hex.EncodeToString(sum[:])
	}
	return out
}

// VerifyFileDigests checks each file against expected digests and that no
// extra or missing files exist.
func VerifyFileDigests(files map[string][]byte, expected map[string]string) error {
	if len(files) != len(expected) {
		return fmt.Errorf("file count mismatch: got %d, want %d", len(files), len(expected))
	}
	for name, want := range expected {
		data, ok := files[name]
		if !ok {
			return fmt.Errorf("missing file %q", name)
		}
		sum := sha256.Sum256(data)
		if got := hex.EncodeToString(sum[:]); got != want {
			return fmt.Errorf("file %q digest mismatch", name)
		}
	}
	return nil
}
