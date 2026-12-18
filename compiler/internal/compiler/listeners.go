package compiler

type listenerSignature struct {
	module   string
	id       uint64
	params   []Param
	platform string
}

// Pin a listener to either a source event declaration or an unambiguous
// official declaration paired with the builtin numeric symbol mirror.
func (c *graphCtx) listenerID(qualifier, name string, params []Param) (uint64, bool) {
	if id, signature, file, ok := c.bindEvent(qualifier, name); ok {
		return id, c.sameParamTypes(signature, file, params, c.file)
	}
	module := ""
	if qualifier != "" {
		fi := c.idx.Files[c.file]
		if fi == nil {
			return 0, false
		}
		for _, im := range fi.Imports {
			if im.Alias != qualifier {
				continue
			}
			if module != "" || im.Target != pathBase(im.Target) || manifestImportTarget(c.file, im.Target, c.idx) != "" {
				return 0, false
			}
			module = im.Target
		}
		if module == "" {
			return 0, false
		}
	}
	var selected listenerSignature
	for _, candidate := range c.bs.listeners[name] {
		if (module != "" && candidate.module != module) || !c.sameParamTypes(candidate.params, candidate.module, params, c.file) {
			continue
		}
		if selected.id != 0 && (selected.id != candidate.id || selected.platform != candidate.platform) {
			return 0, false
		}
		selected = candidate
	}
	if selected.id != 0 {
		c.checkPlatform(selected.platform, name, "")
	}
	return selected.id, selected.id != 0
}
