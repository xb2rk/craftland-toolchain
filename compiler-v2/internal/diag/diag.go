package diag

import "fmt"

// Severity classifies how much a diagnostic should block progress.
// The compiler fails closed: an Error means the artifact is not trustworthy.
type Severity uint8

const (
	SeverityError Severity = iota + 1
	SeverityWarning
	SeverityNote
)

func (s Severity) String() string {
	switch s {
	case SeverityError:
		return "error"
	case SeverityWarning:
		return "warning"
	case SeverityNote:
		return "note"
	default:
		return "severity(?)"
	}
}

// Code is a stable, machine-readable diagnostic identifier.
// A code names the rule that was violated, not the symptom text, so callers
// can match on it without parsing messages.
type Code string

const (
	// CodeUnknown is a sentinel for diagnostics that have not been classified yet.
	// New code should prefer a specific constant over growing this bucket.
	CodeUnknown Code = "unknown"

	CodeParseError     Code = "parse_error"
	CodeUnsupported    Code = "unsupported"
	CodeTypeError      Code = "type_error"
	CodeNameError      Code = "name_error"
	CodeInvariantError Code = "invariant_error"
)

// Pos points at a location in a source file.
// Line/Col are 1-based; zero means "unknown". Source is a typed ID so we never
// confuse a source slot with an unrelated integer.
type Pos struct {
	Source SourceRef
	Line   uint32
	Col    uint32
}

func (p Pos) String() string {
	if p.Source == 0 && p.Line == 0 {
		return "<unknown>"
	}
	if p.Line == 0 {
		return fmt.Sprintf("source#%d", p.Source)
	}
	return fmt.Sprintf("source#%d:%d:%d", p.Source, p.Line, p.Col)
}

// SourceRef is the typed identity of a source file inside one compilation session.
// It indexes a source.FileSet; using a distinct type prevents mixing it with
// node/symbol/type IDs that happen to share the same underlying integer.
type SourceRef uint32

// Diagnostic is a structured compiler message.
// We keep it as data (not a formatted string) so renderers, tests, and tooling
// can inspect the code/position without scraping text.
type Diagnostic struct {
	Severity Severity
	Code     Code
	Pos      Pos
	Message  string
}

func (d Diagnostic) Error() string {
	return fmt.Sprintf("%s %s: %s: %s", d.Pos, d.Severity, d.Code, d.Message)
}

// Diagnostics is an ordered collection that also implements error.
// Order matters because deterministic output is a contract of the compiler.
type Diagnostics []Diagnostic

func (ds Diagnostics) Error() string {
	if len(ds) == 0 {
		return "no diagnostics"
	}
	if len(ds) == 1 {
		return ds[0].Error()
	}
	return fmt.Sprintf("%s (and %d more)", ds[0].Error(), len(ds)-1)
}

// HasError reports whether any diagnostic blocks a trustworthy result.
func (ds Diagnostics) HasError() bool {
	for _, d := range ds {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}
