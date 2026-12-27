package session

import (
	"context"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

// Store is the cache seam. Core compile does not know cache implementation.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Put(ctx context.Context, key string, value []byte) error
}

// NoopStore disables caching.
type NoopStore struct{}

func (NoopStore) Get(context.Context, string) ([]byte, bool, error) { return nil, false, nil }
func (NoopStore) Put(context.Context, string, []byte) error         { return nil }

// Options configures one compile session.
type Options struct {
	Workers int
	Cache   Store
}

// Result is a minimal skeleton compile result.
type Result struct {
	Diagnostics []contract.Diagnostic
}

// Compile is the pipeline entrypoint. Skeleton: validates inputs only.
func Compile(_ context.Context, gen *toolchain.Generation, snap *source.Snapshot, opts Options) (Result, error) {
	_ = opts
	var diags []contract.Diagnostic
	if gen == nil {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleSessionMissingGeneration, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "missing generation"})
	}
	if snap == nil {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleSessionMissingSnapshot, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "missing snapshot"})
	}
	return Result{Diagnostics: diags}, nil
}
