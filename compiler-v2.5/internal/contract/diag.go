package contract

// Phase identifies a compile pipeline phase for diagnostics/evidence.
type Phase string

const (
	PhaseSource    Phase = "source"
	PhaseToolchain Phase = "toolchain"
	PhaseFrontend  Phase = "frontend"
	PhaseSema      Phase = "sema"
	PhaseLower     Phase = "lower"
	PhaseEmit      Phase = "emit"
	PhaseValidate  Phase = "validate"
	PhaseSession   Phase = "session"
)

// Severity classifies diagnostics.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// RuleID is a stable typed diagnostic rule identifier.
type RuleID string

const (
	RuleSessionMissingGeneration RuleID = "session.missing_generation"
	RuleSessionMissingSnapshot   RuleID = "session.missing_snapshot"
	RuleSourceRead               RuleID = "source.read"
	RuleSourcePath               RuleID = "source.path"
	RuleToolchainLoad            RuleID = "toolchain.load"
	RuleDialectLookup            RuleID = "dialect.lookup"
	RuleFrontendLexError         RuleID = "frontend.lex.error"
	RuleFrontendParseError       RuleID = "frontend.parse.error"
	RuleSemaDuplicateDecl        RuleID = "sema.duplicate_decl"
	RuleSemaUnresolvedImport     RuleID = "sema.unresolved_import"
	RuleSemaAmbiguousName        RuleID = "sema.ambiguous_name"
	RuleSemaUnresolvedName       RuleID = "sema.unresolved_name"
	RuleSemaTypeMismatch         RuleID = "sema.type_mismatch"
	RuleSemaArityMismatch        RuleID = "sema.arity_mismatch"
	RuleSemaReturnMismatch       RuleID = "sema.return_mismatch"
	RuleSemaControlFlow          RuleID = "sema.control_flow"
	RuleSemaBadOperand           RuleID = "sema.bad_operand"
	RuleSemaOutArg               RuleID = "sema.out_arg"

	RuleLowerUnsupported RuleID = "lower.unsupported"
	RuleLowerInvariant   RuleID = "lower.invariant"

	RuleEmitUnsupported RuleID = "emit.unsupported"
	RuleEmitInvariant   RuleID = "emit.invariant"

	RuleValidateInvalid RuleID = "validate.invalid"
)

// Diagnostic is the typed diagnostic surface. No stringly severity/phase/rule.
type Diagnostic struct {
	Rule     RuleID
	Severity Severity
	Phase    Phase
	Span     Span
	Message  string
}

// Collector gathers diagnostics.
type Collector struct {
	items []Diagnostic
}

func (c *Collector) Add(d Diagnostic) {
	if c == nil {
		return
	}
	c.items = append(c.items, d)
}

func (c *Collector) Error(rule RuleID, phase Phase, span Span, msg string) {
	c.Add(Diagnostic{Rule: rule, Severity: SeverityError, Phase: phase, Span: span, Message: msg})
}

func (c *Collector) Items() []Diagnostic {
	if c == nil || len(c.items) == 0 {
		return nil
	}
	out := make([]Diagnostic, len(c.items))
	copy(out, c.items)
	return out
}

func (c *Collector) HasErrors() bool {
	if c == nil {
		return false
	}
	for _, d := range c.items {
		if d.Severity == SeverityError {
			return true
		}
	}
	return false
}
