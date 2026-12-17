// Package contract defines the stable data contracts shared by the FCG
// compiler, the cache coordinator, and the thin Studio wrapper.
//
// Responsibilities:
//   - PreparedInputs: immutable snapshot of everything that can affect a build.
//   - BundleIdentity: the complete, content-addressed identity of a bundle.
//   - VerifiedBundle: compiler output plus manifest, binding evidence and proof.
//   - CompilerBackend: the single interface implemented by stock and emitter paths.
//
// The canonical definitions and invariants live in .agents/plan/MASTER-PLAN.md.
// Types are intentionally added in phase R1 with tests, not in the bootstrap
// phase, so the skeleton stays dependency-free and buildable.
package contract
