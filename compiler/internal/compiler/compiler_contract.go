package compiler

type emitterContract struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

func (c *graphCtx) checkPlatform(platform, name, pos string) {
	if platform == "" || c.platform == "" || platform == c.platform ||
		c.alloc == nil || c.editor == nil || !c.editor.contract.EnforcePlatform {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if c.platform == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	c.unres("Error_" + kind + ":" + name + ":" + pos)
}
