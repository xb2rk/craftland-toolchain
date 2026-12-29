package sema

import (
	"strings"

	"craftland/compiler/internal/toolchain"
)

// Editor graph fields: snapshot registration identity joined
// with the declared property type from the editor declare
// graph (V1 bindEditorGraphField), resolved in one place.

// EditorGraphField is one resolved editor graph field identity
// (snapshot registration IDs). Type is joined by the resolver
// return, not stored here (no struct bloat; Pattern C).
type EditorGraphField struct {
	GraphID string
	FieldID string
	Library string
	Graph   string
}

// ResolveEditorGraphField resolves a field of an editor graph
// imported by part import (V1 bindEditorGraphField): the
// local name matches the import's alias (or its Ident when no
// alias), the snapshot must carry exactly one such graph, and
// the field must be registered. The field type is joined from
// the editor declare-graph decl when available (single join).
func (r *Registry) ResolveEditorGraphField(ed *toolchain.EditorSnapshot, from Module, local, field string) (EditorGraphField, TypeHandle, bool) {
	if ed == nil {
		return EditorGraphField{}, TypeHandle{}, false
	}
	var picked *toolchain.EditorGraph
	var pickedSite string
	var pickedMod Module
	for _, im := range r.imports[from] {
		if im.decl.Name == "" {
			continue
		}
		alias := im.decl.Alias
		if alias == "" {
			alias = im.decl.Name
		}
		if alias != local {
			continue
		}
		if im.module.Origin != OriginEditor {
			return EditorGraphField{}, TypeHandle{}, false
		}
		site := im.module.Path + "\x00" + im.decl.Name
		g, ok := ed.Graphs[site]
		if picked != nil || !ok || g.ID == "" {
			return EditorGraphField{}, TypeHandle{}, false
		}
		gg := g
		picked = &gg
		pickedSite = site
		pickedMod = im.module
	}
	if picked == nil {
		return EditorGraphField{}, TypeHandle{}, false
	}
	fid, ok := picked.FieldIDs[field]
	if !ok || fid == "" {
		return EditorGraphField{}, TypeHandle{}, false
	}
	_, graphName, _ := strings.Cut(pickedSite, "\x00")
	out := EditorGraphField{
		GraphID: picked.ID, FieldID: fid,
		Library: picked.Library, Graph: graphName,
	}
	t, _ := r.editorDeclareGraphFieldType(pickedMod, graphName, field)
	return out, t, true
}

func (r *Registry) editorDeclareGraphFieldType(mod Module, graph, field string) (TypeHandle, bool) {
	// Editor declare graphs are registered as graph declarations
	// in the editor module; find by name.
	for _, idx := range r.entries[declKey{KindGraph, graph}] {
		s := r.symbols[idx]
		if moduleOf(s.ID) != mod {
			continue
		}
		return r.GraphFieldType(GraphTarget{Module: mod, Graph: s.ID}, field)
	}
	// Declare graphs may be indexed under their actual kind/name;
	// scan module symbols as fallback.
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Owner != "" || s.ID.Name != graph || moduleOf(s.ID) != mod {
			continue
		}
		if s.ID.Kind != KindGraph {
			continue
		}
		return r.GraphFieldType(GraphTarget{Module: mod, Graph: s.ID}, field)
	}
	return TypeHandle{}, false
}
