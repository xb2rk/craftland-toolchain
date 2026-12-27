package contract

// Phase identifies a compile pipeline phase for diagnostics/evidence.
type Phase string

const (
	PhaseSource   Phase = "source"
	PhaseFrontend Phase = "frontend"
	PhaseSema     Phase = "sema"
	PhaseLower    Phase = "lower"
	PhaseEmit     Phase = "emit"
	PhaseValidate Phase = "validate"
)

// Severity classifies diagnostics.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Span is a source range. Offsets are byte-based; line/col are 1-based when known.
type Span struct {
	File      string
	StartByte int
	EndByte   int
	StartLine int
	StartCol  int
}

// RuleID is a stable typed diagnostic rule identifier.
type RuleID string

// Diagnostic is a typed compile diagnostic. No string parsing is required by callers.
type Diagnostic struct {
	Rule     RuleID
	Severity Severity
	Phase    Phase
	Span     Span
	Message  string
}
