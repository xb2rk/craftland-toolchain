package driver

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/source"
)

// Options configures one compilation session.
// It is a data value (not flags/env) so the driver stays deterministic and
// testable; CLI/env parsing lives at the edge (cmd/).
type Options struct {
	// Emit is reserved for M2+; M0 only proves the pipeline wiring compiles.
	Emit bool
}

// Result is the observable outcome of a session.
// Keeping it structured (not just files on disk) lets tests assert on the
// result without scraping the filesystem.
type Result struct {
	Diagnostics diag.Diagnostics
}

// Session orchestrates a single compilation: load -> parse -> sema -> lower -> emit -> verify.
//
// Why a session object: it owns the shared immutable snapshots (sources, model,
// cache handles) so we read once and reuse, and it gives one place to enforce
// determinism and stage ordering.
type Session struct {
	Files   *source.FileSet
	Options Options
}

// New builds a session with an empty source set.
func New(opts Options) *Session {
	return &Session{
		Files:   &source.FileSet{},
		Options: opts,
	}
}

// Run executes the pipeline. M0 returns an empty result; real stages land in
// M1-M3 behind the interfaces defined in their packages.
func (s *Session) Run() Result {
	return Result{}
}
