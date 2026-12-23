// Package diag collects structured compiler diagnostics.
//
// Why a collector instead of bare slices: bind runs per file (and
// per graph in parallel later), so diagnostics are produced
// concurrently and must merge deterministically. The collector
// deduplicates identical findings and sorts by (file, line, col,
// code) — output never depends on worker scheduling.
package diag

import (
	"fmt"
	"sort"
	"sync"

	"craftland/compiler2/internal/contract"
)

// Collector accumulates diagnostics. Safe for concurrent Add.
type Collector struct {
	mu   sync.Mutex
	seen map[contract.Diagnostic]bool
	list []contract.Diagnostic
}

// New returns an empty collector.
func New() *Collector {
	return &Collector{seen: map[contract.Diagnostic]bool{}}
}

// Add records one diagnostic. Duplicate (severity,file,span,code,
// message) tuples are kept once.
func (c *Collector) Add(d contract.Diagnostic) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[contract.Diagnostic]bool{}
	}
	if c.seen[d] {
		return
	}
	c.seen[d] = true
	c.list = append(c.list, d)
}

// Errorf records an error diagnostic with a stable code.
func (c *Collector) Errorf(code, file string, span contract.Span, format string, args ...any) {
	c.Add(contract.Diagnostic{
		Severity: "error",
		File:     file,
		Span:     span,
		Code:     code,
		Message:  fmt.Sprintf(format, args...),
	})
}

// Merge folds another collector's diagnostics into this one.
func (c *Collector) Merge(other *Collector) {
	if c == nil || other == nil {
		return
	}
	other.mu.Lock()
	snapshot := append([]contract.Diagnostic(nil), other.list...)
	other.mu.Unlock()
	for _, d := range snapshot {
		c.Add(d)
	}
}

// Diagnostics returns the collected diagnostics in canonical order:
// file, line, column, code, message.
func (c *Collector) Diagnostics() []contract.Diagnostic {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]contract.Diagnostic(nil), c.list...)
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Span.Line != b.Span.Line {
			return a.Span.Line < b.Span.Line
		}
		if a.Span.Col != b.Span.Col {
			return a.Span.Col < b.Span.Col
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
	return out
}

// HasErrors reports whether any error diagnostic was recorded.
func (c *Collector) HasErrors() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, d := range c.list {
		if d.Severity == "error" {
			return true
		}
	}
	return false
}

// Len returns the number of distinct diagnostics.
func (c *Collector) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.list)
}
