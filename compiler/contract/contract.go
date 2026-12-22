// Package contract defines the stable data contracts shared by the FCG
// compiler engine, the cache coordinator (phase R2) and the thin wrapper.
//
// The package is stdlib-only and depends on no other compiler package.
// Identity hashing deliberately excludes machine-local absolute paths,
// worker counts and timing.
package contract

import (
	"context"
	"sort"
)

// Generator identity for bundles produced by this repository.
const (
	GeneratorName    = "craftland-emitter"
	GeneratorVersion = "0.2.0-v2"
	SchemaVersion    = "ob56-wire-1"
	ValidatorVersion = "r1"
)

// InvocationKind distinguishes Studio Preview builds from Publish builds.
// Publish remains on stock direct until the phase B3 runtime gate passes;
// the kind is recorded for routing but does not alter bundle identity.
type InvocationKind string

const (
	InvocationPreview InvocationKind = "preview"
	InvocationPublish InvocationKind = "publish"
)

// SourceFile is one input file with its content digest and size. Path is
// always project-relative, slash-normalized, and never absolute.
type SourceFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// PreparedInputs is an immutable snapshot of everything that can affect a
// build. The location fields (Root, AssetsDir, ...) are runtime-only and are
// excluded from JSON/identity hashing.
type PreparedInputs struct {
	ProjectID string         `json:"projectId,omitempty"`
	Kind      InvocationKind `json:"kind,omitempty"`

	Root         string `json:"-"`
	AssetsDir    string `json:"-"`
	EditorGenDir string `json:"-"`
	CompilerPath string `json:"-"`
	ToolchainDir string `json:"-"`
	// DialectProfilesPath is a runtime-only alternate reviewed dialect file
	// (same JSON shape as the embedded profiles.json). It never affects
	// BundleIdentity; the selected profile/toolchain hashes already do.
	DialectProfilesPath string `json:"-"`

	DialectID      string       `json:"dialectId"`
	CompilerHash   string       `json:"compilerHash"`
	LibrariesHash  string       `json:"librariesHash"`
	MirrorHash     string       `json:"mirrorHash"`
	ProfileHash    string       `json:"profileHash"`
	RegistryHash   string       `json:"registryHash"`
	EditorStable   string       `json:"editorStable"`
	EditorVolatile string       `json:"editorVolatile"`
	Seed           uint64       `json:"seed"`
	EffectiveSeed  uint64       `json:"effectiveSeed"`
	Debug          bool         `json:"debug"`
	Optimize       bool         `json:"optimize"`
	Sources        []SourceFile `json:"sources"`
	EditorGenFiles []SourceFile `json:"editorGenFiles"`
	// EditorGenSemanticDigest is a digest of the parsed compiler-consumed editor
	// snapshot (semantic). When set, it is used for bundle identity keying so
	// no-op Studio editorGen regeneration does not bust L3.
	EditorGenSemanticDigest string `json:"editorGenSemanticDigest,omitempty"`
}

// BundleIdentity is the complete content-addressed identity of a bundle.
// Key is sha256 over the canonical identity payload. Producer namespaces
// (stock vs emitter, with version) are part of the identity so caches can
// never serve across backends.
type BundleIdentity struct {
	Key              string `json:"key"`
	Producer         string `json:"producer"`
	ProducerVersion  string `json:"producerVersion"`
	SchemaVersion    string `json:"schemaVersion"`
	ValidatorVersion string `json:"validatorVersion"`

	DialectID      string `json:"dialectId"`
	CompilerHash   string `json:"compilerHash"`
	LibrariesHash  string `json:"librariesHash"`
	MirrorHash     string `json:"mirrorHash"`
	ProfileHash    string `json:"profileHash"`
	RegistryHash   string `json:"registryHash"`
	EditorStable   string `json:"editorStable"`
	EditorVolatile string `json:"editorVolatile"`
	Seed           uint64 `json:"seed"`
	EffectiveSeed  uint64 `json:"effectiveSeed"`
	Debug          bool   `json:"debug"`
	Optimize       bool   `json:"optimize"`

	SourcesDigest         string `json:"sourcesDigest"`
	EditorGenDigest       string `json:"editorGenDigest"`
	EditorGenRawDigest    string `json:"editorGenRawDigest,omitempty"`
	SourceCount           int    `json:"sourceCount"`
	EditorGenFileCount    int    `json:"editorGenFileCount"`
}

// Diagnostic is one structured compiler diagnostic. Diagnostic classes are
// intentionally stable for parity comparison; wording may evolve.
type Diagnostic struct {
	Severity string `json:"severity"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Column   int    `json:"column,omitempty"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// Proof records deterministic evidence about the emitted bundle so an
// independent validator can verify exact file contents and binding identity.
type Proof struct {
	Version         string            `json:"version"`
	Identity        BundleIdentity    `json:"identity"`
	Files           map[string]string `json:"files"`
	ManifestDigest  string            `json:"manifestDigest"`
	TotalBytes      int64             `json:"totalBytes"`
	GeneratedAtUnix int64             `json:"generatedAtUnix,omitempty"`
}

// ValidationResult is the outcome of the independent validator.
type ValidationResult struct {
	Valid  bool     `json:"valid"`
	Errors []string `json:"errors,omitempty"`
}

// VerifiedBundle is compiler output plus manifest/proof/validation.
// Files contains the Studio-visible output tree (never StringCollection.json
// and never internal proof files).
type VerifiedBundle struct {
	Identity        BundleIdentity    `json:"identity"`
	Producer        string            `json:"producer"`
	ProducerVersion string            `json:"producerVersion"`
	Files           map[string][]byte `json:"-"`
	Proof           Proof             `json:"proof"`
	Diagnostics     []Diagnostic      `json:"diagnostics,omitempty"`
	Validation      ValidationResult  `json:"validation"`
}

// CompileOptions carries non-identity build controls. CacheDir is a
// machine-local L1/L2 cache directory (parse/declaration and per-graph
// caches); it never affects BundleIdentity or output bytes.
type CompileOptions struct {
	Workers  int    `json:"-"`
	CacheDir string `json:"-"`
}

// CompilerBackend is implemented by the stock adapter and the emitter
// adapter. Implementations must be safe for one call at a time; callers pin
// one PreparedInputs per invocation.
type CompilerBackend interface {
	Name() string
	Version() string
	Dialect() string
	Compile(ctx context.Context, in PreparedInputs, opts CompileOptions) (VerifiedBundle, error)
}

// SortSourceFiles returns a defensive sorted copy by normalized path.
func SortSourceFiles(files []SourceFile) []SourceFile {
	out := append([]SourceFile(nil), files...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
