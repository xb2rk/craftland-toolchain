package bind

import "craftland/compiler/internal/loader"

func (c *GraphCtx) bindEditorGraphField(local, name string) (loader.EditorGraph, loader.EditorGraphField, bool) {
	e := c.Editor
	fi := c.Idx.Files[c.File]
	if e == nil || fi == nil {
		return loader.EditorGraph{}, loader.EditorGraphField{}, false
	}
	if _, shadowed := c.value(local); shadowed {
		return loader.EditorGraph{}, loader.EditorGraphField{}, false
	}
	var picked loader.EditorGraph
	r := c.Declarations()
	for _, im := range r.ProjectImports(r.SourceModule(c.File)) {
		if im.Import.Ident == "" {
			continue
		}
		alias := im.Import.Alias
		if alias == "" {
			alias = im.Import.Ident
		}
		if alias != local {
			continue
		}
		g := e.Graphs[loader.SymbolSite(im.Module.Path, im.Import.Ident)]
		if picked.ID != "" || g.ID == "" || im.Module.Origin != EditorDeclaration {
			return loader.EditorGraph{}, loader.EditorGraphField{}, false
		}
		picked = g
	}
	field, ok := picked.Fields[name]
	return picked, field, ok
}
