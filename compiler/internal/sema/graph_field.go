package sema

import "craftland/compiler/internal/frontend/ast"

// Graph field typing: declared types read straight from the
// owning graph's declaration; untyped fields (no declared
// type) are inferred by checking the owning graph's field
// initializer on demand. GraphResolver owns the resolution
// order and the inference memo; the checker supplies only the
// inference hook that runs an initializer in its graph context
// (Pattern E single owner).

type fieldInfo struct {
	typ     TypeHandle
	hasType bool
}

// fieldKey identifies one cross-graph field inference.
type fieldKey struct {
	graph SymbolID
	name  string
}

// GraphResolver resolves cross-graph field reads for one
// check run: declared type first, then the memoized inference
// result, then the checker's inference hook (busy-guarded so
// cyclic field initializers fail closed).
type GraphResolver struct {
	reg   *Registry
	infer func(GraphTarget, string) (TypeHandle, bool)
	memo  map[fieldKey]fieldInfo
	busy  map[fieldKey]bool
}

// NewGraphResolver binds a resolver to reg with the checker's
// initializer-inference hook.
func NewGraphResolver(reg *Registry, infer func(GraphTarget, string) (TypeHandle, bool)) *GraphResolver {
	return &GraphResolver{
		reg:   reg,
		infer: infer,
		memo:  map[fieldKey]fieldInfo{},
		busy:  map[fieldKey]bool{},
	}
}

// FieldType resolves one cross-graph field's type.
func (gr *GraphResolver) FieldType(target GraphTarget, name string) (TypeHandle, bool) {
	if h, ok := gr.reg.GraphFieldType(target, name); ok {
		return h, true
	}
	key := fieldKey{graph: target.Graph, name: name}
	if fi, ok := gr.memo[key]; ok {
		return fi.typ, fi.hasType
	}
	if gr.busy[key] || gr.infer == nil {
		return TypeHandle{}, false
	}
	gr.busy[key] = true
	defer delete(gr.busy, key)
	h, ok := gr.infer(target, name)
	gr.memo[key] = fieldInfo{typ: h, hasType: ok}
	return h, ok
}

// GraphFieldType resolves a declared graph field's type from
// the target graph. Duplicate field names reject; fields
// written without a type fail here (initializer inference is
// the resolver's hook, recorded in the row).
// Declare graphs (EditorGenLib) carry their property types
// in source: DeclarePropDecl members resolve the same way.
func (r *Registry) GraphFieldType(target GraphTarget, name string) (TypeHandle, bool) {
	if d, ok := r.declOf(target.Graph).(*ast.DeclareGraphDecl); ok {
		var found TypeHandle
		seen := false
		for _, m := range d.Body {
			p, ok := m.(*ast.DeclarePropDecl)
			if !ok || p.Name != name {
				continue
			}
			if seen {
				return TypeHandle{}, false
			}
			seen = true
			h, ok := r.ResolveType(target.Module, p.Type)
			if !ok {
				return TypeHandle{}, false
			}
			found = h
		}
		return found, seen
	}
	d, ok := r.declOf(target.Graph).(*ast.GraphDecl)
	if !ok {
		return TypeHandle{}, false
	}
	var found TypeHandle
	seen := false
	for i := range d.Body {
		f, ok := d.Body[i].(*ast.FieldDecl)
		if !ok || f.Name != name {
			continue
		}
		if seen {
			return TypeHandle{}, false
		}
		seen = true
		if f.Type == nil {
			return TypeHandle{}, false
		}
		h, ok := r.ResolveType(target.Module, *f.Type)
		if !ok {
			return TypeHandle{}, false
		}
		found = h
	}
	return found, seen
}
