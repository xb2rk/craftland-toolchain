package compiler

import (
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Pin a listener to either a source event declaration or an unambiguous
// official declaration paired with the builtin numeric symbol mirror.
func (c *graphCtx) listenerID(qualifier, name string, params []syntax.Param) (uint64, bool) {
	if sig, ok := c.bindEvent(qualifier, name); ok {
		c.checkPlatform(sig.Platform, name, "")
		return sig.ID, c.sameParamTypes(sig.Params, sig.Module, params, c.file)
	}
	module := ""
	if qualifier != "" {
		r := c.declarations()
		target := r.QualifiedImport(r.SourceModule(c.file), qualifier, name)
		if target.Origin != bind.BuiltinDeclaration {
			return 0, false
		}
		module = target.Path
	}
	var selected loader.ListenerSignature
	for _, candidate := range c.bs.Listeners[name] {
		if (module != "" && candidate.Module != module) || !c.sameParamTypes(candidate.Params, candidate.Module, params, c.file) {
			continue
		}
		if selected.ID != 0 && (selected.ID != candidate.ID || selected.Platform != candidate.Platform) {
			return 0, false
		}
		selected = candidate
	}
	if selected.ID != 0 {
		c.checkPlatform(selected.Platform, name, "")
	}
	return selected.ID, selected.ID != 0
}
