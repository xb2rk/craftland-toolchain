package contract

// Named scalar identities replace ad-hoc string keys and bare integers.
type (
	FileID       uint32
	SymbolID     uint64
	CarrierID    uint16
	Opcode       uint32
	FieldNo      uint32
	SchemaID     uint32
	Phase        uint8
	Severity     uint8
	DiagCode     uint16
	ArtifactKind uint8
	Hash256      [32]byte
)

// Compile phases, in order. Diagnostics carry their phase so a rejection can
// be attributed without guessing from message text.
const (
	PhaseSource Phase = iota + 1
	PhaseParse
	PhaseResolve
	PhaseBind
	PhaseAlloc
	PhaseEmit
	PhaseValidate
)

const (
	SeverityError Severity = iota + 1
	SeverityWarning
)

// Diagnostic codes are a closed registry; unregistered codes fail IsKnown.
const (
	DiagUnknown DiagCode = iota
	DiagUnresolvedSymbol
	DiagInvalidSyntax
	DiagTypeMismatch
	DiagMissingImport
	DiagDuplicateDeclaration
	DiagUnsupportedFeature
	DiagWireSchema
	DiagImportCycle
)

// IsKnown reports whether the code belongs to the registered code table.
func (c DiagCode) IsKnown() bool { return c > DiagUnknown && c <= DiagImportCycle }

// String renders a stable symbolic name for diagnostics and tests.
func (c DiagCode) String() string {
	switch c {
	case DiagUnresolvedSymbol:
		return "unresolved-symbol"
	case DiagInvalidSyntax:
		return "invalid-syntax"
	case DiagTypeMismatch:
		return "type-mismatch"
	case DiagMissingImport:
		return "missing-import"
	case DiagDuplicateDeclaration:
		return "duplicate-declaration"
	case DiagUnsupportedFeature:
		return "unsupported-feature"
	case DiagWireSchema:
		return "wire-schema"
	case DiagImportCycle:
		return "import-cycle"
	default:
		return "unknown"
	}
}

const (
	ArtifactAssembly ArtifactKind = iota + 1
	ArtifactGraph
	ArtifactManifest
)

// Span identifies a byte range inside a FileID. Offsets are UTF-8 byte offsets.
type Span struct {
	File  FileID
	Start uint32
	End   uint32
}

// Diagnostic is a structured, assertable compile message with a typed code,
// phase and source span. It never encodes file/line as text for later parsing.
type Diagnostic struct {
	Code     DiagCode
	Severity Severity
	Phase    Phase
	Span     Span
	Message  string
}

// Artifact is one output blob with an explicit kind, never a raw map of bytes.
type Artifact struct {
	Kind  ArtifactKind
	Path  string
	Bytes []byte
}

// Flags records compile options that affect identity.
type Flags struct {
	Debug    bool
	Optimize bool
}

// Identity is the complete content-addressed identity of a bundle. Key is
// computed by ComputeIdentity and verified by VerifyIdentity.
type Identity struct {
	Key              string
	Producer         string
	ProducerVersion  string
	SchemaVersion    string
	ValidatorVersion string
	DialectID        string
	CompilerHash     string
	LibrariesHash    string
	MirrorHash       string
	ProfileHash      string
	SourcesDigest    string
	EditorDigest     string
	Flags            Flags
}

// FileDigest binds an artifact path to its SHA-256 digest.
type FileDigest struct {
	Path   string
	Digest Hash256
}

// Proof is the ordered, canonical digest set verified independently of emit.
type Proof struct {
	Identity Identity
	Files    []FileDigest
}

// Bundle is the verified output of one compile session.
type Bundle struct {
	Identity  Identity
	Proof     Proof
	Artifacts []Artifact
}
