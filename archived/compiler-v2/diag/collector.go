package diag

import (
	"fmt"
	"regexp"
	"sort"

	"craftland/compiler-v2/contract"
)

type key struct {
	rule    contract.RuleID
	phase   contract.Phase
	span    contract.Span
	message string
}

// Collector deduplicates typed diagnostics and returns them in canonical
// order. It owns no I/O and never renders diagnostics for machine parsing.
type Collector struct {
	seen map[key]contract.Diagnostic
}

var ruleVerbRe = regexp.MustCompile(`%[a-zA-Z]`)

// Add validates the diagnostic rule and records the diagnostic once.
func (c *Collector) Add(d contract.Diagnostic) error {
	if !d.Rule.IsKnown() {
		return fmt.Errorf("diag: unregistered rule %d", d.Rule)
	}
	if c.seen == nil {
		c.seen = make(map[key]contract.Diagnostic)
	}
	c.seen[key{d.Rule, d.Phase, d.Span, d.Message}] = d
	return nil
}

// AddRule records a diagnostic from the rule's catalog template, using the
// rule's default severity and phase. Argument count must match the template
// placeholders; a mismatch falls back to Error_UnknownCompileFailure with an
// explicit internal note instead of producing a malformed "%!v" message.
func (c *Collector) AddRule(rule contract.RuleID, span contract.Span, args ...any) error {
	info, ok := rule.Info()
	if !ok || rule == contract.RuleUnknown {
		return fmt.Errorf("diag: unregistered rule %d", rule)
	}
	return c.AddRulePhase(rule, info.Phase, span, args...)
}

// AddRulePhase is AddRule with an explicit phase override (e.g. emit-stage
// sites reporting a bind-phase rule).
func (c *Collector) AddRulePhase(rule contract.RuleID, phase contract.Phase, span contract.Span, args ...any) error {
	info, ok := rule.Info()
	if !ok || rule == contract.RuleUnknown {
		return fmt.Errorf("diag: unregistered rule %d", rule)
	}
	verbs := ruleVerbRe.FindAllString(info.Template, -1)
	if len(verbs) != len(args) {
		fallback, _ := contract.RuleUnknownCompileFailure.Info()
		return c.Add(contract.Diagnostic{
			Rule: contract.RuleUnknownCompileFailure, Severity: fallback.Severity,
			Phase: phase, Span: span,
			Message: fmt.Sprintf("internal diagnostic format mismatch for %s: %v", rule.String(), args),
		})
	}
	return c.Add(contract.Diagnostic{
		Rule: rule, Severity: info.Severity, Phase: phase, Span: span,
		Message: fmt.Sprintf(info.Template, args...),
	})
}

// Sorted returns diagnostics ordered by phase, file, span and rule.
func (c *Collector) Sorted() []contract.Diagnostic {
	out := make([]contract.Diagnostic, 0, len(c.seen))
	for _, d := range c.seen {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Phase != b.Phase {
			return a.Phase < b.Phase
		}
		if a.Span.File != b.Span.File {
			return a.Span.File < b.Span.File
		}
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Message < b.Message
	})
	return out
}

// HasErrors reports whether any recorded diagnostic has error severity.
func (c *Collector) HasErrors() bool {
	for _, d := range c.seen {
		if d.Severity == contract.SeverityError {
			return true
		}
	}
	return false
}
