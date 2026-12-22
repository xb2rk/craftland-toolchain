package compiler

func (c *graphCtx) checkPlatform(platform, name, pos string) {
	if platform == "" || c.platform == "" || platform == c.platform ||
		c.alloc == nil || c.editor == nil || !c.editor.Contract.EnforcePlatform {
		return
	}
	kind := "CallNonServerMetaWithServer"
	if c.platform == "client" {
		kind = "CallNonClientMetaWithClient"
	}
	c.unres("Error_" + kind + ":" + name + ":" + pos)
}
