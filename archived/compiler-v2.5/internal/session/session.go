package session

import (
	"context"

	"craftland/compiler-v2.5/internal/alloc"
	"craftland/compiler-v2.5/internal/assembly"
	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/emit"
	"craftland/compiler-v2.5/internal/ir"
	"craftland/compiler-v2.5/internal/lower"
	"craftland/compiler-v2.5/internal/sema"
	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
	"craftland/compiler-v2.5/internal/validate"
	"craftland/compiler-v2.5/internal/wire"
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

// Result is a compile result.
type Result struct {
	Diagnostics []contract.Diagnostic
	Program     ir.Program
	Graphs      []*wire.Msg
	Blobs       [][]byte
}

// Compile runs parse+sema+lower+emit+validate+assembly (P7 vertical slice).
func Compile(_ context.Context, gen *toolchain.Generation, snap *source.Snapshot, opts Options) (Result, error) {
	_ = opts
	var diags []contract.Diagnostic
	if gen == nil {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleSessionMissingGeneration, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "missing generation"})
	}
	if snap == nil {
		diags = append(diags, contract.Diagnostic{Rule: contract.RuleSessionMissingSnapshot, Severity: contract.SeverityError, Phase: contract.PhaseSession, Message: "missing snapshot"})
	}
	if len(diags) > 0 {
		return Result{Diagnostics: diags}, nil
	}
	files := snap.Files()
	sem := sema.CheckWithResult(gen, files)
	diags = append(diags, sem.Diagnostics...)
	lr := lower.Lower(sem, files)
	diags = append(diags, lr.Diagnostics...)
	allocator := alloc.Allocate(sem.Index, gen)
	em := emit.EmitWithAlloc(lr.Program, gen, allocator)
	diags = append(diags, em.Diagnostics...)
	blobs := make([][]byte, 0, len(em.Graphs))
	for _, g := range em.Graphs {
		v := validate.ValidateGraph(g)
		diags = append(diags, v.Diagnostics...)
		blobs = append(blobs, assembly.Assemble(g).Blob)
	}
	return Result{Diagnostics: diags, Program: lr.Program, Graphs: em.Graphs, Blobs: blobs}, nil
}

