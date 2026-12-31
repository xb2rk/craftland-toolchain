package sema

import "craftland/compiler/internal/frontend/ast"

// Split declarations: one abstract component plus partial
// continuations in other files (and [partial] enums) are a
// single stock declaration. They index as one canonical
// symbol — the first part in sorted file order — with unioned
// members, or every prelude lookup of the name reads ambiguous
// (Pattern B). Merging is per-origin; cross-origin component
// parts stay separate symbols and union through the component
// index (components.go, Pattern A).

type splitKey struct {
	kind Kind
	name string
}

type splitState struct {
	idx   int
	id    SymbolID
	parts []ast.Decl
}

type splitIndexer struct {
	states map[splitKey]*splitState
}

func newSplitIndexer() *splitIndexer {
	return &splitIndexer{states: map[splitKey]*splitState{}}
}

// continuation reports whether d continues an already indexed
// split declaration; when it does, d joins the part list and
// the canonical (first-part) identity is returned. Same-module
// plain duplicates also merge (first identity wins for
// lookups; the duplicate itself is diagnosed at check time).
func (si *splitIndexer) continuation(kind Kind, name string, module Module, d ast.Decl) (SymbolID, bool) {
	st, exists := si.states[splitKey{kind, name}]
	if !exists || !(splitMergeable(st.parts, d) || st.id.Module == module) {
		return SymbolID{}, false
	}
	st.parts = append(st.parts, d)
	return st.id, true
}

// noteFirst records the first part seen for a split-capable
// name when none exists yet.
func (si *splitIndexer) noteFirst(kind Kind, name string, id SymbolID, d ast.Decl) {
	key := splitKey{kind, name}
	if _, exists := si.states[key]; !exists {
		si.states[key] = &splitState{id: id, parts: []ast.Decl{d}}
	}
}

// noteIndexed records the symbol index of the latest indexed
// part under a split-capable name.
func (si *splitIndexer) noteIndexed(kind Kind, name string, idx int) {
	si.states[splitKey{kind, name}].idx = idx
}

// finish folds every multi-part split into its canonical
// symbol's declaration view.
func (si *splitIndexer) finish(r *Registry) {
	for _, st := range si.states {
		if len(st.parts) > 1 {
			r.symbols[st.idx].Decl = mergeSplitDecl(st.parts)
		}
	}
}

// splitMergeable reports whether d continues an already
// indexed split declaration: a component when either side
// carries an abstract/partial modifier (GRAMMAR §4.6), an
// enum when either side is [partial] (§4.4). Plain
// cross-module duplicates never merge — same-module plain
// duplicates merge in continuation (keyed above).
func splitMergeable(parts []ast.Decl, d ast.Decl) bool {
	for _, p := range parts {
		switch p := p.(type) {
		case *ast.ComponentDecl:
			if p.Modifier != "" {
				return true
			}
		case *ast.EnumDecl:
			if p.Partial {
				return true
			}
		}
	}
	switch d := d.(type) {
	case *ast.ComponentDecl:
		return d.Modifier != ""
	case *ast.EnumDecl:
		return d.Partial
	}
	return false
}

// mergeSplitDecl folds split parts into one declaration view:
// fields/members and decorators union in part order (a later
// part may carry the [combine …] bases or [element] decorator
// the first part lacks); identity comes from the first part.
func mergeSplitDecl(parts []ast.Decl) ast.Decl {
	switch first := parts[0].(type) {
	case *ast.ComponentDecl:
		out := *first
		for _, p := range parts[1:] {
			part := p.(*ast.ComponentDecl)
			out.Fields = append(out.Fields, part.Fields...)
			// Union decorators: a later part may carry the
			// [combine …] base list the first part lacks
			// (stock Player: combine on the StdLibrary main
			// part, partials elsewhere sorted earlier).
			out.Decorators = append(out.Decorators, part.Decorators...)
		}
		return &out
	case *ast.EnumDecl:
		out := *first
		for _, p := range parts[1:] {
			part := p.(*ast.EnumDecl)
			out.Members = append(out.Members, part.Members...)
			out.Decorators = append(out.Decorators, part.Decorators...)
		}
		return &out
	}
	return parts[0]
}
