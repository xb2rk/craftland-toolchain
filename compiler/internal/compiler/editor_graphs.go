package compiler

import (
	"fmt"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

func (c *graphCtx) bindEditorGraphField(local, name string) (loader.EditorGraph, loader.EditorGraphField, bool) {
	e := c.editor
	fi := c.idx.Files[c.file]
	if e == nil || fi == nil {
		return loader.EditorGraph{}, loader.EditorGraphField{}, false
	}
	if _, shadowed := c.value(local); shadowed {
		return loader.EditorGraph{}, loader.EditorGraphField{}, false
	}
	var picked loader.EditorGraph
	r := c.declarations()
	for _, im := range r.imports[r.sourceModule(c.file)] {
		if im.Ident == "" {
			continue
		}
		alias := im.Alias
		if alias == "" {
			alias = im.Ident
		}
		if alias != local {
			continue
		}
		g := e.Graphs[loader.SymbolSite(im.module.path, im.Ident)]
		if picked.ID != "" || g.ID == "" || im.module.origin != editorDeclaration {
			return loader.EditorGraph{}, loader.EditorGraphField{}, false
		}
		picked = g
	}
	field, ok := picked.Fields[name]
	return picked, field, ok
}

func (b *bundleBuilder) validateEditorGraphLink(op uint64, target loader.EditorGraph, fieldID string, receiver *wire.Msg) error {
	host := wire.MsgFirst(receiver, wire.VarValueFieldFuncValue)
	hostOp, _ := wire.MsgVar(host, wire.FuncCallerFieldType)
	if op != opGetGraphField || !target.FieldIDs[fieldID] || hostOp != opGlobalEntity ||
		wire.MsgStr(host, wire.FuncCallerFieldName) != "Invoke GetGlobalEntity" || len(wire.MsgList(host, wire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph field reference")
	}
	return nil
}
