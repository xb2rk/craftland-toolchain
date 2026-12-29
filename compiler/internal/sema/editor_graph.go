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

// EditorGraphFieldByTarget resolves a field by its
// declare-graph symbol identity: checker member refs and emit
// carry the target, so no alias spelling is ever re-derived
// (V1 pairs snapshot registration with the declaration).
func (r *Registry) EditorGraphFieldByTarget(target SymbolID, field string) (EditorGraphField, TypeHandle, bool) {
	g, ok := r.editorGraphs[target]
	if !ok {
		return EditorGraphField{}, TypeHandle{}, false
	}
	return editorGraphFieldOf(&g, field)
}

func editorGraphFieldOf(picked *joinedEditorGraph, field string) (EditorGraphField, TypeHandle, bool) {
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
