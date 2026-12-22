package compiler

import (
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// bindBuiltinPropertyNames binds every indexed builtin property ID to
// its display name for the canonical comparator.
func bindBuiltinPropertyNames(bs *loader.BuiltinSymbol, ids bindings) error {
	for id, name := range bs.PropertyNames {
		if err := ids.bind(propSpace, id, name); err != nil {
			return err
		}
	}
	return nil
}

func (c *graphCtx) bindBuiltinProperty(text, member, pos string, host typedOperand) (propertyIR, bool) {
	qualifier, owner := qualifiedDeclaration(text)
	if c.alloc.Types[owner] != 0 {
		return propertyIR{}, false
	}
	if c.idx.Files[c.file] == nil {
		return propertyIR{}, false
	}
	var visible, prelude []loader.BuiltinProperty
	registry := c.declarations()
	from := registry.sourceModule(c.file)
	for _, p := range c.bs.Properties[owner+"."+member] {
		if c.bs.PropertyNames[p.ID] == "" {
			continue
		}
		imported := qualifier == "" && p.Library == "StdLibrary.fcc" ||
			registry.visible(from, declarationModule{builtinDeclaration, p.Library}, qualifier, owner)
		if imported {
			visible = append(visible, p)
		} else if qualifier == "" {
			prelude = append(prelude, p)
		}
	}
	if len(visible) == 0 {
		// Some partial builtin components are visible through their base
		// component even when the file declaring the field was not imported.
		visible = prelude
	}
	var selected loader.BuiltinProperty
	for _, p := range visible {
		if selected.ID != 0 && (selected.ID != p.ID || selected.Type != p.Type || selected.ReadOnly != p.ReadOnly || selected.Platform != p.Platform) {
			return propertyIR{}, false
		}
		selected = p
	}
	if selected.ID != 0 {
		c.checkPlatform(selected.Platform, owner+"."+member, pos)
	}
	return propertyIR{component: owner, member: member, source: syntax.SourceType{Text: selected.Type, File: selected.Library}, position: pos,
		id: selected.ID, receiver: host, readOnly: selected.ReadOnly}, selected.ID != 0
}
