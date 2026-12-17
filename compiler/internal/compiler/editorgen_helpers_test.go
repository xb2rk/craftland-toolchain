package compiler

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
)

// readEditorSnapshot pins the reviewed stock dialect for the T2 parity
// harness. Production compiles pair EditorGen through snapshot.Verify.
func readEditorSnapshot(exe, dir string) (*editorSnapshot, error) {
	profiles, err := dialect.Profiles()
	if err != nil {
		return nil, err
	}
	ctx, err := generation.NewGenerationFromProfiles(exe, dir, profiles)
	if err != nil {
		return nil, err
	}
	d, err := dialect.DescriptorFor(ctx.Profile)
	if err != nil {
		return nil, err
	}
	return loadEditorSnapshot(ctx, emitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, dir, nil, "")
}
