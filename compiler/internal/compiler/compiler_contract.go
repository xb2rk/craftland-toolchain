package compiler

import (
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
)

type emitterContract struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

func compilerContract(exe, editorGen string) (*generation.Context, emitterContract, error) {
	profiles, err := dialect.Profiles()
	if err != nil {
		return nil, emitterContract{}, err
	}
	ctx, err := generation.NewGenerationFromProfiles(exe, editorGen, profiles)
	if err != nil {
		return nil, emitterContract{}, err
	}
	d, err := dialect.DescriptorFor(ctx.Profile)
	if err != nil {
		return nil, emitterContract{}, err
	}
	return ctx, emitterContract{
		TupleAssembly:   d.Features.TupleAssembly,
		EnforcePlatform: d.Features.EnforcePlatform,
		IndexedUpdate:   d.Features.IndexedUpdate,
	}, nil
}

func declarationPlatform(decl *gnode) string {
	if decl != nil {
		for _, child := range decl.Children {
			if !strings.HasPrefix(child.Rule, "decorator") {
				continue
			}
			switch tokTextJoined(child) {
			case "[platform_client]":
				return "client"
			case "[platform_server]":
				return "server"
			}
		}
	}
	return ""
}

func (c *graphCtx) checkPlatform(platform, name, pos string) {
	if platform == "" || c.platform == "" || platform == c.platform ||
		c.alloc == nil || c.alloc.editor == nil || !c.alloc.editor.contract.EnforcePlatform {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if c.platform == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	c.unres("Error_" + kind + ":" + name + ":" + pos)
}
