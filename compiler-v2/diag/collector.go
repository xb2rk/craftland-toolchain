package diag

import (
	"fmt"
	"sort"

	"craftland/compiler-v2/contract"
)

type key struct {
	code    contract.DiagCode
	phase   contract.Phase
	span    contract.Span
	message string
}

// Collector deduplicates typed diagnostics and returns them in canonical
// order. It owns no I/O and never renders diagnostics for machine parsing.
type Collector struct {
	seen map[key]contract.Diagnostic
}

// Add validates the diagnostic code and records the diagnostic once.
func (c *Collector) Add(d contract.Diagnostic) error {
	if !d.Code.IsKnown() {
		return fmt.Errorf("diag: unregistered code %d", d.Code)
	}
	if c.seen == nil {
		c.seen = make(map[key]contract.Diagnostic)
	}
	c.seen[key{d.Code, d.Phase, d.Span, d.Message}] = d
	return nil
}

// Sorted returns diagnostics ordered by phase, file, span and code.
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
		return a.Code < b.Code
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
