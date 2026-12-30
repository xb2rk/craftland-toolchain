// Package backend is the stable entry point to the compiler for
// wrappers (cmd, future daemon/studiowrap): it owns input loading
// (LoadInputs), the compile+verify+publish flow, and the bundle
// identity/proof vocabulary, so callers never reach into session
// or toolchain internals. The type and hashing shape ports the
// V1 contract/backend core (internal-only here: all consumers
// live in this module); V1-only fields with no pipeline analogue
// (Optimize/dialect profiles) are deliberately absent —
// the dialect is fixed OB56 vocabulary, not per-request data.
// Debug (-d) is carried: it gates log-call stripping in emit.
package backend

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// Producer and schema identification recorded in every bundle
// identity. Producer namespaces are part of the identity so a
// cache can never serve bytes across producers. MUST bump
// ProducerVersion on ANY change that alters emitted bytes
// (emit/lower/sema semantics): session's L3 key namespaces
// by it (Request.CacheNamespace, stamped in Compile), so a
// bump makes every pre-change cache entry unreachable.
const (
	ProducerName = "craftland-toolchain/fccompile"
	// v2: -d log-strip gate restored, collection zero
	// values, tuple declared defaults, vector unary fold.
	// v3: stock string escape set (no \b\f\r\\ decoding).
	// v4: out-param declPos anchor = out keyword.
	// v5: manifest header rows + PartialPropItems {} +
	// assembly generic interleave order.
	// v6: facts registration sites per stock probe matrix,
	// VarDef omits Value for enum/tuple/List/Map fields.
	// v7: field-decl enum exception narrowed to the direct
	// initializer operand (nested uses register both).
	// v8: builtin element-enum operands emit reviewed implicit
	// values (was sequential member index).
	// v9: define-typed zero slots emit empty VarValue (was
	// carrier zero); manifest element-enum keys join forward
	// (numeric ID collision fix).
	// v10: bool/float/vector-carried enums resolve and emit
	// (was unresolved); recursive tuple defaults rejected in
	// sema (was stack overflow).
	// v11: graph platform context defaults to server and
	// both-decorated graphs carry declare 28 (was any/20).
	// v12: entity<Graph> type rejected (was globalEntity
	// receiver); graph-field string += compiles via Connect;
	// self-postfix writes use SetSelfGraphProperty.
	// v13: project enum declarations decode-gated; editor/
	// builtin enum declared IDs join wire IDs; Type/EventID/
	// Property enum operands box int64; cast zero-slots read
	// carrier zero (define defaults stay empty).
	// v14: qualified enum refs register Enums only (was both);
	// typeof registers only through entity views (was bare
	// named types too).
	// v15: generic declarations emit post-order in emission
	// grouping; alias leaves resolve declared IDs and carry
	// their generic entries (was storage projections).
	// v16: anon funcs emit in non-static graphs (was
	// rejected); anon param slots base after the pending
	// var-decl (was enclosing next at registration);
	// AnonFunc name column is stock 0-based.
	ProducerVersion  = "16"
	SchemaVersion    = "ob56-wire-1"
	ValidatorVersion = "r1"

	// identityFormatVersion namespaces the identity hash apart
	// from session's L3 cache key (which shares the part list
	// but answers a different question: cache lookup, not
	// bundle provenance).
	identityFormatVersion = "bundle-identity-v1"
)

// InvocationKind distinguishes editor-preview builds from publish
// builds. It is recorded for routing (studiowrap, Phase 9.6) and
// deliberately does not alter bundle identity or output bytes.
type InvocationKind string

const (
	InvocationPreview InvocationKind = "preview"
	InvocationPublish InvocationKind = "publish"
)

// PreparedInputs is the immutable snapshot of everything that can
// affect a build: the loaded generation plus the project sources
// and their digest. Runtime-only location fields are excluded
// from identity hashing (absolute paths never enter the key).
type PreparedInputs struct {
	ProjectID string         `json:"projectId,omitempty"`
	Kind      InvocationKind `json:"kind,omitempty"`

	// Runtime-only locations; excluded from identity.
	Root      string `json:"-"`
	AssetsDir string `json:"-"`

	Generation *toolchain.Generation `json:"-"`
	Files      []source.File         `json:"-"`
	// Snapshot is the immutable single-read of Files when
	// loaded via LoadInputs (Phase 10.2: source.Snapshot kept
	// and wired in as the loader owner). Nil for hand-built
	// inputs (tests), which fall back to Files directly.
	Snapshot      *source.Snapshot `json:"-"`
	SourcesDigest string           `json:"sourcesDigest"`
	SourceCount   int              `json:"sourceCount"`
}

// BundleIdentity is the complete content-addressed identity of a
// bundle. Key is the SHA-256 of the canonical identity payload
// (Key zeroed, plus the identity format namespace); it excludes
// absolute paths, worker counts and timestamps.
type BundleIdentity struct {
	Key              string `json:"key"`
	Producer         string `json:"producer"`
	ProducerVersion  string `json:"producerVersion"`
	SchemaVersion    string `json:"schemaVersion"`
	ValidatorVersion string `json:"validatorVersion"`

	// IdentityParts fields (Phase 9.4 shared part list, in
	// order): generation semantic digest, sources digest,
	// mode, manifest flag, gate context/enforce, seed.
	GenerationDigest string `json:"generationDigest"`
	SourcesDigest    string `json:"sourcesDigest"`
	Mode             int    `json:"mode"`
	Manifest         bool   `json:"manifest"`
	GateContext      int    `json:"gateContext"`
	GateEnforce      bool   `json:"gateEnforce"`
	SeedEff          int64  `json:"seedEff"`
	EditorStable     string `json:"editorStable,omitempty"`
	SourceCount      int    `json:"sourceCount"`
	// Debug is the stock -d mode (V1 identity Debug bit):
	// debug compiles keep log/assert calls. Omitempty keeps
	// pre-Debug identity JSON (and keys) unchanged.
	Debug bool `json:"debug,omitempty"`
}

// identityParams carries the request-shape values Identity needs
// alongside the prepared inputs (the session.Request fields that
// are not generation data).
type identityParams struct {
	mode        int
	manifest    bool
	gateContext int
	gateEnforce bool
	debug       bool
}

// Identity derives the complete bundle identity for these inputs
// under the given request shape. The generation-dependent parts
// come from Generation.IdentityParts — the same list session's
// L3 cache key hashes — so identity and cache can never disagree
// about what influences the output.
func (p PreparedInputs) Identity(params identityParams) BundleIdentity {
	gen := p.Generation
	// Field values are read back out of the shared part list
	// (indexes pinned by IdentityParts: digest, sources, mode,
	// manifest, gate context, gate enforce, seed), so identity
	// and the L3 key cannot drift in what they include.
	parts := gen.IdentityParts(p.SourcesDigest, params.mode, params.gateContext, params.manifest, params.gateEnforce)
	seed, _ := strconv.ParseInt(parts[6], 10, 64)
	id := BundleIdentity{
		Producer:         ProducerName,
		ProducerVersion:  ProducerVersion,
		SchemaVersion:    SchemaVersion,
		ValidatorVersion: ValidatorVersion,
		GenerationDigest: parts[0],
		SourcesDigest:    parts[1],
		Mode:             params.mode,
		Manifest:         params.manifest,
		GateContext:      params.gateContext,
		GateEnforce:      params.gateEnforce,
		SeedEff:          seed,
		EditorStable:     gen.EditorStable,
		SourceCount:      p.SourceCount,
		Debug:            params.debug,
	}
	id.Key = identityKey(id)
	return id
}

// identityKey hashes the identity payload with Key zeroed under
// the identity format namespace. Field order is fixed by the
// struct and every collection is already reduced to scalar
// digests, so the hash is stable across Go versions and map
// iteration order.
func identityKey(id BundleIdentity) string {
	id.Key = ""
	b, err := json.Marshal(id)
	if err != nil {
		panic(fmt.Sprintf("backend: marshal identity: %v", err))
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00", identityFormatVersion)
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

// VerifyIdentity checks that id.Key is the canonical hash of its
// fields.
func VerifyIdentity(id BundleIdentity) error {
	if id.Key == "" {
		return fmt.Errorf("identity key is empty")
	}
	if got := identityKey(id); got != id.Key {
		return fmt.Errorf("identity key mismatch: got %s, want %s", id.Key, got)
	}
	return nil
}

// Proof records deterministic evidence about the emitted bundle
// so an independent checker can verify exact file contents and
// binding identity without recompiling. No wall-clock timestamp
// is recorded: proofs are reproducible.
type Proof struct {
	Version        string            `json:"version"`
	Identity       BundleIdentity    `json:"identity"`
	Files          map[string]string `json:"files"`
	ManifestDigest string            `json:"manifestDigest"`
	TotalBytes     int64             `json:"totalBytes"`
}

// ProofFor builds a deterministic proof for the given identity
// and files.
func ProofFor(id BundleIdentity, files map[string][]byte) Proof {
	var total int64
	for _, data := range files {
		total += int64(len(data))
	}
	var manifestDigest string
	if data, ok := files[assembly.ScriptManifestFileName]; ok {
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

// VerifyProof independently recomputes every proof field from
// files and rejects any mismatch in identity or file digests.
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
	if data, ok := files[assembly.ScriptManifestFileName]; ok {
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != proof.ManifestDigest {
			return fmt.Errorf("proof manifest digest mismatch")
		}
	} else if proof.ManifestDigest != "" {
		return fmt.Errorf("proof references missing manifest")
	}
	return nil
}

// FileDigests returns path -> SHA-256 hex for every file.
func FileDigests(files map[string][]byte) map[string]string {
	out := make(map[string]string, len(files))
	for name, data := range files {
		sum := sha256.Sum256(data)
		out[name] = hex.EncodeToString(sum[:])
	}
	return out
}

// VerifyFileDigests checks each file against expected digests
// and that no extra or missing files exist.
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

// ValidationResult is the outcome of the pipeline's independent
// bundle validation (session always validates before returning a
// bundle; this surfaces that verdict structurally).
type ValidationResult struct {
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

// VerifiedBundle is compiler output plus identity, proof,
// diagnostics and validation — the complete return value of a
// backend compile. Files is the Studio-visible output tree.
type VerifiedBundle struct {
	Identity        BundleIdentity        `json:"identity"`
	Producer        string                `json:"producer"`
	ProducerVersion string                `json:"producerVersion"`
	Files           map[string][]byte     `json:"-"`
	Proof           Proof                 `json:"proof"`
	Diagnostics     []contract.Diagnostic `json:"diagnostics,omitempty"`
	Validation      ValidationResult      `json:"validation"`

	// oracle is this compile's return-class witness oracle
	// (parity binding); not serialized, exposed via
	// ReturnOracle for shadow-mode comparison.
	oracle sema.ReturnClassOracle
	// cacheHit mirrors session.Result.CacheHit (L3 exact-bundle
	// hit); not serialized, exposed via CacheHit for the slot
	// wrapper's pairing telemetry (Phase 11.5).
	cacheHit bool
}

// CacheHit reports whether this bundle was served from the L3
// exact-bundle cache without compiling.
func (vb VerifiedBundle) CacheHit() bool { return vb.cacheHit }

// ReturnOracle returns the return-class oracle bound during
// this compile, or nil when the compile aborted before checks
// completed. Parity's comparator uses it to bind return-class
// witnesses against the candidate's own registry.
func (vb VerifiedBundle) ReturnOracle() sema.ReturnClassOracle { return vb.oracle }
