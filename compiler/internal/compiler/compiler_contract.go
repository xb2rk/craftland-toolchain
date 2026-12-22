package compiler

import "craftland/compiler/internal/syntax"

import "strings"

type emitterContract struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

func declarationPlatform(decl *syntax.Node) string {
	var client, server bool
	if decl != nil {
		for _, child := range decl.Children {
			if !strings.HasPrefix(child.Kind.String(), "decorator") {
				continue
			}
			switch tokTextJoined(child) {
			case "[platform_client]":
				client = true
			case "[platform_server]":
				server = true
			}
		}
	}
	if client != server {
		if client {
			return "client"
		}
		return "server"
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
