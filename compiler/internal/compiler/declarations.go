package compiler

import (
	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/loader"
)

func (c *graphCtx) declarations() *bind.DeclarationRegistry {
	if c.idx != nil && c.idx.declarations != nil {
		return c.idx.declarations
	}
	var editor *loader.EditorSnapshot
	if c.alloc != nil {
		editor = c.editor
	}
	return bind.NewDeclarationRegistry(&c.idx.ProjectIndex, c.bs, editor)
}
