package bind

import (
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// bindBuiltinPropertyNames binds every indexed builtin property ID to
// its display name for the canonical comparator.
func BindBuiltinPropertyNames(bs *loader.BuiltinSymbol, ids Bindings) error {
	for id, name := range bs.PropertyNames {
		if err := BindKey(ids, NamedBindingKey(PropSpace, "builtin-prop", name), id); err != nil {
			return err
		}
	}
	return nil
}

func (c *GraphCtx) bindBuiltinProperty(text, member, pos string, host irpkg.TypedOperand) (irpkg.PropertyIR, bool) {
	qualifier, owner := QualifiedDeclaration(text)
	if c.Alloc.Types[owner] != 0 {
		return irpkg.PropertyIR{}, false
	}
	if c.Idx.Files[c.File] == nil {
		return irpkg.PropertyIR{}, false
	}
	var visible, prelude []loader.BuiltinProperty
	registry := c.Declarations()
	from := registry.SourceModule(c.File)
	for _, p := range c.BS.Properties[owner+"."+member] {
		if c.BS.PropertyNames[p.ID] == "" {
			continue
		}
		imported := qualifier == "" && p.Library == "StdLibrary.fcc" ||
			registry.Visible(from, DeclarationModule{Origin: BuiltinDeclaration, Path: p.Library}, qualifier, owner)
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
			return irpkg.PropertyIR{}, false
		}
		selected = p
	}
	if selected.ID != 0 {
		c.checkPlatform(selected.Platform, owner+"."+member, pos)
	}
	return irpkg.PropertyIR{Component: owner, Member: member, Source: syntax.SourceType{Text: selected.Type, File: selected.Library}, Position: pos,
		ID: selected.ID, Receiver: host, ReadOnly: selected.ReadOnly}, selected.ID != 0
}
