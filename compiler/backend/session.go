package backend

import (
	"context"
	"fmt"
	"strings"

	"craftland/compiler/contract"
	engine "craftland/compiler/internal/compiler"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/snapshot"
)

// Session is a pinned compile context: the snapshot was verified once
// at LoadSession time, and the generation context, editor snapshot,
// builtin index and operand roles were harvested into memory. Compile
// on a Session therefore never re-reads the toolchain or EditorGen.
//
// Why this is safe without re-verification: the caller (Studio slot
// wrapper) holds the per-project lock for the whole compile, so the
// project/toolchain files cannot legitimately change underneath it;
// any illegitimate change is detected at LoadSession by the snapshot
// hashes. The previous flow (LoadInputs then Compile) re-verified —
// i.e. re-read and re-hashed everything — on every compile, which
// pinned-toolchain benchmarks showed costs tens of milliseconds and
// most of the warm-compile floor.
type Session struct {
	in      contract.PreparedInputs
	backend *Backend
	pinned  *engine.PinnedInputs
}

// LoadSession verifies one project snapshot and pins all compile inputs.
func LoadSession(ctx context.Context, opts LoadOptions) (*Session, error) {
	in, genCtx, mgr, err := snapshot.LoadWithManager(ctx, snapshot.LoadOptions{
		ProjectID:           opts.ProjectID,
		Kind:                opts.Kind,
		Root:                opts.Root,
		AssetsDir:           opts.AssetsDir,
		EditorGenDir:        opts.EditorGenDir,
		CompilerPath:        opts.CompilerPath,
		ToolchainDir:        opts.ToolchainDir,
		Debug:               opts.Debug,
		Optimize:            opts.Optimize,
		DialectID:           opts.DialectID,
		DialectProfilesPath: opts.DialectProfilesPath,
		Registry:            opts.Registry,
	})
	if err != nil {
		return nil, err
	}

	// Resolve the effective registry/descriptor exactly as the engine
	// compile path does, so a Session and a plain Compile agree on
	// dialect selection and fail with the same errors.
	registry := opts.Registry
	if registry == nil && opts.DialectProfilesPath != "" {
		registry, err = dialect.LoadFile(opts.DialectProfilesPath)
		if err != nil {
			return nil, fmt.Errorf("dialect profiles: %w", err)
		}
	}
	if registry != nil && opts.DialectID != "" {
		registry, err = registry.Select(opts.DialectID)
		if err != nil {
			return nil, err
		}
	}
	var d *dialect.Descriptor
	if registry != nil {
		d, err = registry.DescriptorFor(genCtx.Profile)
	} else {
		d, err = dialect.DescriptorFor(genCtx.Profile)
	}
	if err != nil {
		return nil, err
	}
	if d.ID != in.DialectID {
		return nil, fmt.Errorf("dialect mismatch: inputs %q, toolchain %q", in.DialectID, d.ID)
	}
	if genCtx.ProfileHash != in.ProfileHash || genCtx.RegistryHash != in.RegistryHash {
		return nil, fmt.Errorf("toolchain registry/profile hash drifted from PreparedInputs")
	}
	if strings.TrimSpace(in.DialectID) == "" {
		return nil, fmt.Errorf("session: inputs missing dialect id")
	}

	be := New()
	pinned, err := be.inner.PinInputs(ctx, in, genCtx, d, registry, opts.CacheDir, mgr)
	if err != nil {
		return nil, err
	}
	return &Session{in: in, backend: be, pinned: pinned}, nil
}

// Inputs returns the verified snapshot this session was loaded from.
func (s *Session) Inputs() contract.PreparedInputs { return s.in }

// Compile compiles the pinned snapshot. It performs no toolchain or
// EditorGen disk reads.
func (s *Session) Compile(ctx context.Context, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	return s.backend.inner.CompilePinned(ctx, s.in, opts, s.pinned)
}

// CompileForParity is Compile plus the parity source index (shadow mode).
func (s *Session) CompileForParity(ctx context.Context, opts contract.CompileOptions) (contract.VerifiedBundle, *ParitySourceIndex, error) {
	bundle, data, err := s.backend.inner.CompileForParityPinned(ctx, s.in, opts, s.pinned)
	if data == nil || err != nil {
		return bundle, nil, err
	}
	idx := &ParitySourceIndex{index: data.Index, identity: data.Identity, assetsDir: data.AssetsDir,
		snapTypes: data.AllocTypes, snapProps: data.AllocProps, snapDerived: data.AllocDerived}
	if len(data.Plans) > 0 {
		idx.plans = make(map[string]typeOperandPlan, len(data.Plans))
		for f, p := range data.Plans {
			idx.plans[f] = typeOperandPlan{root: p.Root, schema: p.Schema, marks: p.Marks}
		}
	}
	return bundle, idx, nil
}
