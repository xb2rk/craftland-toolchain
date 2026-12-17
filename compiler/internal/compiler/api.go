package compiler

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/snapshot"
	"craftland/compiler/internal/validate"
)

// Backend is the emitter implementation of contract.CompilerBackend. It
// reads the pinned toolchain libraries and EditorGen snapshot but never
// spawns the stock compiler executable.
type Backend struct{}

// NewBackend returns a reusable emitter backend.
func NewBackend() *Backend { return &Backend{} }

func (b *Backend) Name() string    { return contract.GeneratorName }
func (b *Backend) Version() string { return contract.GeneratorVersion }
func (b *Backend) Dialect() string { return dialect.OB56DialectID }

// CompileError carries deterministic diagnostics for an uncompilable
// project. It still allows callers to inspect the partial bundle verdict.
type CompileError struct {
	Diagnostics []contract.Diagnostic
}

func (e *CompileError) Error() string {
	if len(e.Diagnostics) == 0 {
		return "compile failed"
	}
	return fmt.Sprintf("compile failed with %d diagnostic(s): %s", len(e.Diagnostics), e.Diagnostics[0].Message)
}

// Compile implements contract.CompilerBackend.
func (b *Backend) Compile(ctx context.Context, in contract.PreparedInputs, opts contract.CompileOptions) (contract.VerifiedBundle, error) {
	identity := in.Identity(contract.GeneratorName, contract.GeneratorVersion, contract.ValidatorVersion)
	fail := func(err error, diags []contract.Diagnostic) (contract.VerifiedBundle, error) {
		return contract.VerifiedBundle{
			Identity:        identity,
			Producer:        contract.GeneratorName,
			ProducerVersion: contract.GeneratorVersion,
			Diagnostics:     diags,
			Validation:      contract.ValidationResult{Valid: false, Errors: []string{err.Error()}},
		}, err
	}
	if err := ctx.Err(); err != nil {
		return fail(err, nil)
	}
	genCtx, err := snapshot.VerifyWithContext(in)
	if err != nil {
		return fail(err, nil)
	}
	d, err := dialect.DescriptorFor(genCtx.Profile)
	if err != nil {
		return fail(err, nil)
	}
	if d.ID != in.DialectID {
		return fail(fmt.Errorf("dialect mismatch: inputs %q, toolchain %q", in.DialectID, d.ID), nil)
	}
	if genCtx.ProfileHash != in.ProfileHash || genCtx.RegistryHash != in.RegistryHash {
		return fail(fmt.Errorf("toolchain registry/profile hash drifted from PreparedInputs"), nil)
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 1
	}

	editor, err := loadEditorSnapshot(genCtx, emitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, in.EditorGenDir)
	if err != nil {
		return fail(err, nil)
	}
	if editor.profile.ProfileHash != in.ProfileHash || editor.profile.RegistryHash != in.RegistryHash {
		return fail(fmt.Errorf("EditorGen pairing drifted from PreparedInputs"), nil)
	}
	toolchainDir := in.ToolchainDir
	if toolchainDir == "" {
		toolchainDir = filepath.Dir(in.CompilerPath)
	}
	bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return fail(err, nil)
	}
	if err := loadCallables(toolchainDir, bs); err != nil {
		return fail(err, nil)
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		return fail(err, nil)
	}
	idx, err := buildProjectIndex(in.AssetsDir, true, startBundleProfile(), workers)
	if err != nil {
		return fail(err, nil)
	}
	bundle, err := generateBundleMode(idx, in.AssetsDir, bs, editor, roles, in.Debug)
	if err != nil {
		return fail(err, nil)
	}
	if len(bundle.diagnostics) != 0 {
		diags := diagnosticsFromRaw(bundle.diagnostics)
		return fail(&CompileError{Diagnostics: diags}, diags)
	}
	files, err := bundle.materializeFiles()
	if err != nil {
		return fail(err, nil)
	}
	proof := contract.ProofFor(identity, files)
	editorDecl := generation.EditorDeclarations{
		Components: make(map[uint64]string, len(editor.components)),
		Enums:      editor.enumTypes,
		Events:     make(map[uint64]string, len(editor.events)),
		Properties: make(generation.PartialFields, len(editor.props)),
	}
	for name, id := range editor.components {
		editorDecl.Components[id] = name
	}
	for name, ev := range editor.events {
		editorDecl.Events[ev.id] = name
	}
	for id, prop := range editor.props {
		editorDecl.Properties[id] = generation.PartialField{Owner: prop.owner, Component: prop.component, Name: prop.name}
	}
	verdict := validate.Validate(validate.Options{
		Files: files, Identity: identity, Proof: proof,
		Context: editor.profile, EditorGenDir: in.EditorGenDir, Editor: editorDecl,
	})
	out := contract.VerifiedBundle{
		Identity:        identity,
		Producer:        contract.GeneratorName,
		ProducerVersion: contract.GeneratorVersion,
		Files:           files,
		Proof:           proof,
		Validation:      verdict,
	}
	if !verdict.Valid {
		return out, fmt.Errorf("independent validation failed: %s", strings.Join(verdict.Errors, "; "))
	}
	return out, nil
}

func diagnosticsFromRaw(raw map[string]bool) []contract.Diagnostic {
	report := newPreviewDiagnostics(raw)
	out := make([]contract.Diagnostic, 0, len(report.issues))
	for _, issue := range report.issues {
		message := issue.code
		if issue.detail != "" {
			message += ": " + issue.detail
		}
		out = append(out, contract.Diagnostic{
			Severity: "error",
			File:     issue.file,
			Line:     issue.line,
			Column:   issue.column,
			Code:     issue.code,
			Message:  message,
		})
	}
	return out
}
