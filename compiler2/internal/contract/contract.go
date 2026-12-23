// Package contract defines the data contracts of compiler2: the
// content-addressed bundle identity, proof, diagnostics and the
// verified output bundle. It is a leaf package (stdlib only, no
// imports from other compiler2 packages) so every layer can depend
// on it without cycles.
//
// Identity hashing uses a canonical binary encoding (length-prefixed
// fields in fixed order with domain separation), not JSON: adding a
// field to a struct must never silently change identity semantics
// through field ordering or escaping. The exact field order below is
// part of the format; changing it requires bumping identityVersion.
package contract

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
)

// Producer identity for bundles emitted by compiler2. The namespace
// is deliberately distinct from v1 ("craftland-emitter") so caches
// and tools can never confuse the two emitters.
const (
	ProducerName    = "craftland-compiler2"
	ProducerVersion = "0.1.0"
	ProofVersion    = "compiler2-proof-1"
	identityVersion = "craftland-compiler2/identity/v1"
	identityDomain  = "craftland-compiler2/identity-key/v1"
)

// InvocationKind distinguishes Studio Preview builds from Publish
// builds. Publish stays on the stock compiler (slot-level routing);
// the kind is recorded for telemetry and never alters bundle bytes.
type InvocationKind string

const (
	Preview InvocationKind = "preview"
	Publish InvocationKind = "publish"
)

// Span is a 1-based source position. Line==0 means "no position".
type Span struct {
	Line int
	Col  int
}

// Diagnostic is one structured compiler diagnostic. Code is a stable
// machine-readable identifier (parity comparisons key on it);
// Message is human-facing and may evolve.
type Diagnostic struct {
	Severity string // "error" | "warning"
	File     string // slash-normalized, relative to Assets; empty if none
	Span     Span
	Code     string
	Message  string
}

// SourceFile is one input file with its content digest. Path is
// always project-relative and slash-normalized.
type SourceFile struct {
	Path   string
	SHA256 string
	Size   int64
}

// PreparedInputs is the immutable, identity-relevant snapshot of one
// compile: everything that can affect output bytes, and nothing that
// is machine-local (paths live in config, not here).
type PreparedInputs struct {
	ProjectID string
	Kind      InvocationKind

	DialectID    string
	WireSchema   string
	Compiler     string // toolchain hash: stock compiler binary
	Libraries    string // toolchain hash: .fcc library tree
	Mirror       string // toolchain hash: BuiltinSymbol.json
	MetaTypeMap  string
	ProfileHash  string
	RegistryHash string

	Seed          uint64
	EffectiveSeed uint64
	Debug         bool
	Optimize      bool

	Sources        []SourceFile
	EditorGenFiles []SourceFile
	// EditorSemanticDigest is the digest of the parsed EditorGen
	// snapshot's semantic content. When set it keys identity by
	// meaning, so no-op Studio regenerations do not bust caches.
	EditorSemanticDigest string
}

// BundleIdentity is the complete content-addressed identity of a
// bundle. Key is derived from every other field via identityKey.
type BundleIdentity struct {
	Key             string
	Producer        string
	ProducerVersion string
	WireSchema      string

	DialectID    string
	Compiler     string
	Libraries    string
	Mirror       string
	MetaTypeMap  string
	ProfileHash  string
	RegistryHash string

	Seed          uint64
	EffectiveSeed uint64
	Debug         bool
	Optimize      bool

	SourcesDigest string
	// EditorGenDigest keys identity by *semantic* EditorGen content.
	// The raw file-list digest is deliberately not part of identity:
	// Studio regenerates EditorGen files on every compile, and raw
	// byte churn there (volatile registration IDs) must not bust
	// caches when the parsed meaning is unchanged. The raw list is
	// still carried in PreparedInputs for audit/count purposes.
	EditorGenDigest    string
	SourceCount        int
	EditorGenFileCount int
}

// canonicalWriter appends length-prefixed fields so concatenation is
// unambiguous (no field value can bleed into the next).
type canonicalWriter struct{ buf []byte }

func (w *canonicalWriter) str(s string) {
	w.buf = appendUvarint(w.buf, uint64(len(s)))
	w.buf = append(w.buf, s...)
}

func (w *canonicalWriter) num(v uint64) { w.buf = appendUvarint(w.buf, v) }

func (w *canonicalWriter) boolean(b bool) {
	if b {
		w.buf = append(w.buf, 1)
	} else {
		w.buf = append(w.buf, 0)
	}
}

func appendUvarint(dst []byte, v uint64) []byte {
	var tmp [10]byte
	n := 0
	for v >= 0x80 {
		tmp[n] = byte(v) | 0x80
		v >>= 7
		n++
	}
	tmp[n] = byte(v)
	return append(dst, tmp[:n+1]...)
}

func digestFileList(files []SourceFile) string {
	sorted := append([]SourceFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var w canonicalWriter
	w.str("craftland-compiler2/filelist/v1")
	w.num(uint64(len(sorted)))
	for _, f := range sorted {
		w.str(f.Path)
		w.str(f.SHA256)
		w.num(uint64(f.Size))
	}
	sum := sha256.Sum256(w.buf)
	return hex.EncodeToString(sum[:])
}

// Identity derives the bundle identity for these inputs.
func (p PreparedInputs) Identity() BundleIdentity {
	rawEditor := digestFileList(p.EditorGenFiles)
	editorDigest := p.EditorSemanticDigest
	if editorDigest == "" {
		editorDigest = rawEditor
	}
	id := BundleIdentity{
		Producer:           ProducerName,
		ProducerVersion:    ProducerVersion,
		WireSchema:         p.WireSchema,
		DialectID:          p.DialectID,
		Compiler:           p.Compiler,
		Libraries:          p.Libraries,
		Mirror:             p.Mirror,
		MetaTypeMap:        p.MetaTypeMap,
		ProfileHash:        p.ProfileHash,
		RegistryHash:       p.RegistryHash,
		Seed:               p.Seed,
		EffectiveSeed:      p.EffectiveSeed,
		Debug:              p.Debug,
		Optimize:           p.Optimize,
		SourcesDigest:      digestFileList(p.Sources),
		EditorGenDigest:    editorDigest,
		SourceCount:        len(p.Sources),
		EditorGenFileCount: len(p.EditorGenFiles),
	}
	id.Key = identityKey(id)
	return id
}

// identityKey hashes the canonical encoding of every identity field
// except Key itself. Field order here is the format definition.
func identityKey(id BundleIdentity) string {
	var w canonicalWriter
	w.str(identityDomain)
	w.str(identityVersion)
	w.str(id.Producer)
	w.str(id.ProducerVersion)
	w.str(id.WireSchema)
	w.str(id.DialectID)
	w.str(id.Compiler)
	w.str(id.Libraries)
	w.str(id.Mirror)
	w.str(id.MetaTypeMap)
	w.str(id.ProfileHash)
	w.str(id.RegistryHash)
	w.num(id.Seed)
	w.num(id.EffectiveSeed)
	w.boolean(id.Debug)
	w.boolean(id.Optimize)
	w.str(id.SourcesDigest)
	w.str(id.EditorGenDigest)
	w.num(uint64(id.SourceCount))
	w.num(uint64(id.EditorGenFileCount))
	sum := sha256.Sum256(w.buf)
	return hex.EncodeToString(sum[:])
}

// Verify checks that Key matches the canonical hash of the fields.
func (id BundleIdentity) Verify() error {
	if id.Key == "" {
		return fmt.Errorf("contract: identity key is empty")
	}
	if got := identityKey(id); got != id.Key {
		return fmt.Errorf("contract: identity key mismatch: got %s want %s", id.Key, got)
	}
	return nil
}

// Proof records deterministic evidence about a bundle's exact files.
type Proof struct {
	Version        string
	Identity       BundleIdentity
	Files          map[string]string // name -> sha256 hex
	ManifestDigest string
	TotalBytes     int64
}

// ProofFor builds a proof for identity+files. No timestamps are
// recorded, so proofs are reproducible byte-for-byte.
func ProofFor(id BundleIdentity, files map[string][]byte) Proof {
	p := Proof{Version: ProofVersion, Identity: id, Files: make(map[string]string, len(files))}
	for name, data := range files {
		sum := sha256.Sum256(data)
		p.Files[name] = hex.EncodeToString(sum[:])
		p.TotalBytes += int64(len(data))
		if name == "ScriptManifest.json" {
			p.ManifestDigest = p.Files[name]
		}
	}
	return p
}

// VerifyProof independently recomputes every proof field.
func VerifyProof(proof Proof, files map[string][]byte) error {
	if proof.Version != ProofVersion {
		return fmt.Errorf("contract: unsupported proof version %q", proof.Version)
	}
	if err := proof.Identity.Verify(); err != nil {
		return err
	}
	if len(files) != len(proof.Files) {
		return fmt.Errorf("contract: proof file count mismatch: proof %d files %d", len(proof.Files), len(files))
	}
	var total int64
	for name, data := range files {
		want, ok := proof.Files[name]
		if !ok {
			return fmt.Errorf("contract: unexpected file %q", name)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != want {
			return fmt.Errorf("contract: file %q digest mismatch", name)
		}
		total += int64(len(data))
	}
	if total != proof.TotalBytes {
		return fmt.Errorf("contract: proof total bytes mismatch")
	}
	if md, ok := files["ScriptManifest.json"]; ok {
		sum := sha256.Sum256(md)
		if hex.EncodeToString(sum[:]) != proof.ManifestDigest {
			return fmt.Errorf("contract: manifest digest mismatch")
		}
	} else if proof.ManifestDigest != "" {
		return fmt.Errorf("contract: proof references missing manifest")
	}
	return nil
}

// VerifiedBundle is compiler output: the Studio-visible file tree
// (never StringCollection.json, never proof/internal files) plus
// diagnostics and the independent validator's verdict.
type VerifiedBundle struct {
	Identity         BundleIdentity
	Files            map[string][]byte
	Diagnostics      []Diagnostic
	Valid            bool
	ValidationErrors []string
}
