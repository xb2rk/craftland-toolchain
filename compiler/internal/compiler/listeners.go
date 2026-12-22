package compiler

import "craftland/compiler/internal/syntax"

type listenerSignature struct {
	module   string
	id       uint64
	params   []syntax.Param
	platform string
}

// Pin a listener to either a source event declaration or an unambiguous
// official declaration paired with the builtin numeric symbol mirror.
func (c *graphCtx) listenerID(qualifier, name string, params []syntax.Param) (uint64, bool) {
	if sig, ok := c.bindEvent(qualifier, name); ok {
		c.checkPlatform(sig.platform, name, "")
		return sig.id, c.sameParamTypes(sig.params, sig.module, params, c.file)
	}
	module := ""
	if qualifier != "" {
		r := c.declarations()
		target := r.qualifiedImport(r.sourceModule(c.file), qualifier, name)
		if target.origin != builtinDeclaration {
			return 0, false
		}
		module = target.path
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
