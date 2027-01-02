package backend

import (
	"errors"
	"fmt"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
)

// ErrCompileFailed marks a compile rejected by diagnostics
// (as opposed to a wiring/IO failure): the returned
// VerifiedBundle carries the diagnostics for reporting.
var ErrCompileFailed = errors.New("backend: compile failed")

// CompileOptions carries the non-identity build controls.
// Cache, when non-nil, enables session's L3 exact-bundle cache;
// it never affects output bytes or bundle identity.
type CompileOptions struct {
	Mode     session.Mode
	Manifest bool
	Cache    *blobstore.Store
	// Workers caps the deterministic stage pools; 0 selects
	// the parallel package default. Output is identical for
	// any count.
	Workers int
	// Debug is the stock -d mode: log/assert calls are kept
	// instead of stripped. It changes output bytes, so it
	// enters bundle identity and the session L3 key.
	Debug bool
	// WantIndex asks the session for its registry symbol
	// index (editor consumers); bypasses L3 hits.
	WantIndex bool
}

// Backend is the compile adapter over session. It is stateless;
// one Backend may serve any number of sequential compiles.
type Backend struct{}

// New returns a stateless Backend.
func New() *Backend { return &Backend{} }

// Compile runs one full compile over prepared inputs and returns
// the verified bundle: identity + proof over the emitted files,
// the structural validation verdict (session validates every
// bundle before returning it), and all diagnostics. On
// diagnostic failure the bundle has no files and the error wraps
// ErrCompileFailed.
func (b *Backend) Compile(in PreparedInputs, opts CompileOptions) (VerifiedBundle, error) {
	if in.Generation == nil {
		return VerifiedBundle{}, fmt.Errorf("backend: prepared inputs without generation")
	}
	gate := sema.PlatformGate{}
	if ed := in.Generation.Editor; ed != nil {
		gate.Enforce = ed.Contract.EnforcePlatform
	}
	files := in.Files
	if in.Snapshot != nil {
		files = in.Snapshot.Files()
	}
	if in.SourcesDigest == "" {
		in.SourcesDigest = source.DigestFiles(files)
	}
	res := session.Compile(session.Request{
		Generation:     in.Generation,
		Files:          files,
		Mode:           opts.Mode,
		Manifest:       opts.Manifest,
		Gate:           gate,
		Cache:          opts.Cache,
		Workers:        opts.Workers,
		Debug:          opts.Debug,
		CacheNamespace: ProducerVersion,
		WantIndex:      opts.WantIndex,
	})
	vb := VerifiedBundle{
		Producer:        ProducerName,
		ProducerVersion: ProducerVersion,
		Diagnostics:     res.Diags.Items(),
		Index:           res.Index,
		oracle:          res.ReturnOracle,
		cacheHit:        res.CacheHit,
	}
	vb.Validation = validationOf(res.Diags)
	if res.Diags.HasErrors() {
		n := 0
		for _, d := range res.Diags.Items() {
			if d.Severity == contract.SeverityError {
				n++
			}
		}
		return vb, fmt.Errorf("%w: %d error(s)", ErrCompileFailed, n)
	}
	id := in.Identity(identityParams{
		mode:        int(opts.Mode),
		manifest:    opts.Manifest,
		gateContext: int(gate.Context),
		gateEnforce: gate.Enforce,
		debug:       opts.Debug,
	})
	vb.Identity = id
	vb.Files = res.Bundle.Files
	vb.Proof = ProofFor(id, vb.Files)
	return vb, nil
}

// Publish atomically writes a verified bundle to dir. The proof
// is re-verified against the files first, so a tampered or
// mismatched bundle never reaches disk; the write itself is
// assembly.WriteBundle's staged swap (readers never observe a
// half-written tree, and a failed write keeps the old tree).
func Publish(dir string, vb VerifiedBundle) error {
	if !vb.Validation.Valid {
		return fmt.Errorf("backend: refusing to publish invalid bundle (%d error(s))", len(vb.Validation.Errors))
	}
	if len(vb.Files) == 0 {
		return fmt.Errorf("backend: refusing to publish empty bundle")
	}
	if err := VerifyProof(vb.Proof, vb.Files); err != nil {
		return fmt.Errorf("backend: proof mismatch: %w", err)
	}
	return assembly.WriteBundle(dir, assembly.Bundle{Files: vb.Files})
}

// validationOf folds a diagnostic bag into the structural
// validation verdict carried by VerifiedBundle.
func validationOf(bag *contract.Bag) ValidationResult {
	out := ValidationResult{Valid: true}
	for _, d := range bag.Items() {
		if d.Severity == contract.SeverityError {
			out.Valid = false
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %s", d.Rule, d.Message))
		}
	}
	return out
}
