package sema

// Editor graph fields: snapshot registration identity joined
// with the declared property type from the editor declare
// graph at Build (editor_join.go, V1 bindEditorGraphField);
// lookups here are pure hits on the joined table.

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
// alias), the joined table must carry exactly one such graph,
// and the field must be registered there.
func (r *Registry) ResolveEditorGraphField(from Module, local, field string) (EditorGraphField, TypeHandle, bool) {
	var picked *joinedEditorGraph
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
		g, ok := r.editorGraphs[site]
		if picked != nil || !ok {
			return EditorGraphField{}, TypeHandle{}, false
		}
		gg := g
		picked = &gg
	}
	if picked == nil {
		return EditorGraphField{}, TypeHandle{}, false
	}
	f, ok := picked.fields[field]
	if !ok || f.id == "" {
		return EditorGraphField{}, TypeHandle{}, false
	}
	out := EditorGraphField{
		GraphID: picked.id, FieldID: f.id,
		Library: picked.library, Graph: picked.graph,
	}
	return out, f.typ, true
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
