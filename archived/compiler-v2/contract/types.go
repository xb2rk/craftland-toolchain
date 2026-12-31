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

// Diagnostic rules are a closed registry (see diag_rules.go): stock rules
// come from the pinned catalog, internal rules cover wire/proof failures.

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
	Rule     RuleID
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
