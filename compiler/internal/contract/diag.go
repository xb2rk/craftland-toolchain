package contract

import (
	"cmp"
	"fmt"
	"slices"
)

// Phase identifies the producing pipeline package. The set mirrors
// the compiler package layout (one phase per diagnostic-emitting
// package).
type Phase string

const (
	PhaseSource    Phase = "source"
	PhaseToolchain Phase = "toolchain"
	PhaseDialect   Phase = "dialect"
	PhaseFrontend  Phase = "frontend"
	PhaseSema      Phase = "sema"
	PhaseAlloc     Phase = "alloc"
	PhaseLower     Phase = "lower"
	PhaseEmit      Phase = "emit"
	PhaseAssembly  Phase = "assembly"
	PhaseValidate  Phase = "validate"
	PhaseSession   Phase = "session"
)

// Severity classifies diagnostics.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// DiagKind is the typed sub-classification of a diagnostic
// within its Rule: the producing package declares the kind
// constants beside its rule table (e.g. operand families,
// assign-mismatch shapes), and the backend presentation
// layer maps (Rule, Kind) pairs to stock error codes. Empty
// means "no sub-classification" and maps by rule alone.
// Kind exists so presentation never has to reverse-engineer
// the mapping from Message text.
type DiagKind string

// RuleID is a stable typed diagnostic rule identifier. Values are
// declared by the producing package beside its rule table; the
// backend presentation layer maps them to stock error codes, so
// producers never format codes into Message text.
type RuleID string

const (
	// Foundation vocabulary owned here. Later phases (sema, alloc,
	// lower, emit, assembly, validate) declare their own RuleID
	// consts in their owning package; do not grow this list by
	// anticipated need — unemitted rules are rot.
	RuleSourceRead               RuleID = "source.read"
	RuleSourcePath               RuleID = "source.path"
	RuleToolchainLoad            RuleID = "toolchain.load"
	RuleDialectLookup            RuleID = "dialect.lookup"
	RuleFrontendLexError         RuleID = "frontend.lex.error"
	RuleFrontendParseError       RuleID = "frontend.parse.error"
	RuleSessionMissingGeneration RuleID = "session.missing_generation"
	RuleSessionMissingSnapshot   RuleID = "session.missing_snapshot"
)

// Diagnostic is the typed diagnostic surface: no stringly severity,
// phase, or rule. All fields are comparable, which is what makes
// Diagnostic usable directly as the Bag dedupe key — adding a
// non-comparable field (slice/map) breaks that compile-time, by
// design. The field-count ratchet in internal/archguard caps this
// struct at 6 fields (raised from 5 when Kind landed: typed
// sub-classification replaces message-prefix presentation
// mapping — see DiagKind); growing it further requires updating
// the ratchet inventory with a reason in the same commit.
type Diagnostic struct {
	Rule     RuleID
	Kind     DiagKind
	Severity Severity
	Phase    Phase
	Span     Span
	Message  string
}

// Bag accumulates diagnostics with structured dedupe. Session owns
// one Bag and passes it to phases as *Bag; see the package doc for
// ownership and concurrency rules.
type Bag struct {
	items []Diagnostic
	seen  map[Diagnostic]struct{}
}

// Add records d unless an identical diagnostic was already added.
// Dedupe is exact: same rule/severity/phase/span but a different
// message is a different diagnostic and is kept.
func (b *Bag) Add(d Diagnostic) {
	if b == nil {
		return
	}
	if b.seen == nil {
		b.seen = map[Diagnostic]struct{}{}
	}
	if _, dup := b.seen[d]; dup {
		return
	}
	b.seen[d] = struct{}{}
	b.items = append(b.items, d)
}

// Error records an error-severity diagnostic with a preformatted
// message.
func (b *Bag) Error(rule RuleID, phase Phase, span Span, msg string) {
	b.Add(Diagnostic{Rule: rule, Severity: SeverityError, Phase: phase, Span: span, Message: msg})
}

// Errorf records an error diagnostic, formatting the message here
// so producers never Sprintf into a Diagnostic themselves.
func (b *Bag) Errorf(rule RuleID, phase Phase, span Span, format string, args ...any) {
	b.Error(rule, phase, span, fmt.Sprintf(format, args...))
}

// ErrorKind records an error diagnostic with a typed
// sub-classification (see DiagKind).
func (b *Bag) ErrorKind(rule RuleID, kind DiagKind, phase Phase, span Span, format string, args ...any) {
	b.Add(Diagnostic{Rule: rule, Kind: kind, Severity: SeverityError, Phase: phase, Span: span, Message: fmt.Sprintf(format, args...)})
}

// Warningf records a warning diagnostic, formatting the message
// here (see Errorf).
func (b *Bag) Warningf(rule RuleID, phase Phase, span Span, format string, args ...any) {
	b.Add(Diagnostic{Rule: rule, Severity: SeverityWarning, Phase: phase, Span: span, Message: fmt.Sprintf(format, args...)})
}

// Merge adds every diagnostic from other, in its insertion
// order, applying the same exact dedupe as Add. A nil source
// merges nothing. This is the one merge loop for parallel
// stage bags; callers merge per-index bags in canonical order.
func (b *Bag) Merge(other *Bag) {
	if b == nil || other == nil {
		return
	}
	for _, d := range other.items {
		b.Add(d)
	}
}

// Items returns a defensive copy of the collected diagnostics in
// first-insertion order, or nil when the bag is nil or empty.
func (b *Bag) Items() []Diagnostic {
	if b == nil || len(b.items) == 0 {
		return nil
	}
	out := make([]Diagnostic, len(b.items))
	copy(out, b.items)
	return out
}

// Sorted returns a copy of the collected diagnostics in canonical
// deterministic order: path, line, column, rule, message, then the
// remaining fields as tie-breakers so the order is total. Use it
// wherever output must not depend on production order (published
// results, merged parallel bags, hashing). It does not reorder the
// bag itself.
func (b *Bag) Sorted() []Diagnostic {
	out := b.Items()
	slices.SortFunc(out, compareDiagnostics)
	return out
}

func compareDiagnostics(a, b Diagnostic) int {
	return cmp.Or(
		cmp.Compare(a.Span.Path, b.Span.Path),
		cmp.Compare(a.Span.StartLine, b.Span.StartLine),
		cmp.Compare(a.Span.StartCol, b.Span.StartCol),
		cmp.Compare(a.Rule, b.Rule),
		cmp.Compare(a.Message, b.Message),
		cmp.Compare(a.Severity, b.Severity),
		cmp.Compare(a.Phase, b.Phase),
		cmp.Compare(a.Span.File, b.Span.File),
		cmp.Compare(a.Span.StartByte, b.Span.StartByte),
		cmp.Compare(a.Span.EndByte, b.Span.EndByte),
	)
}

// HasErrors reports whether any collected diagnostic is an error.
func (b *Bag) HasErrors() bool {
	if b == nil {
		return false
	}
	for _, d := range b.items {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}
