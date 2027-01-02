package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// IndexEntry is one exported symbol-table row for editor
// consumers (hover/completion/definition, rename preview):
// identity, location (0-based line/column, LSP-style),
// and the cheap DeclInfo facts an editor needs without
// re-deriving signature shapes. Built once per compile
// from the finished registry; never computed on demand.
type IndexEntry struct {
	ID         string
	Module     string
	Kind       string
	Owner      string
	Name       string
	Path       string
	Line       int
	Column     int
	Static     bool
	Platform   string
	Deprecated bool
	Preview    bool
	// ParamCount/HasResult come from the callable
	// candidate when present; harmless zeros otherwise.
	ParamCount int
	HasResult  bool
}

// Index returns the registry's symbol index in registry
// order (deterministic for a given input set).
func (r *Registry) Index() []IndexEntry {
	syms := r.Symbols()
	out := make([]IndexEntry, 0, len(syms))
	for i := range syms {
		sym := &syms[i]
		span := declNameSpan(sym.Decl)
		e := IndexEntry{
			ID:     sym.ID.String(),
			Module: sym.ID.Module.Path,
			Kind:   sym.ID.Kind.String(),
			Owner:  sym.ID.Owner,
			Name:   sym.ID.Name,
			Path:   span.Path,
		}
		if span.StartLine > 0 {
			e.Line = span.StartLine - 1
			e.Column = span.StartCol - 1
			if e.Column < 0 {
				e.Column = 0
			}
		}
		if info, ok := r.infoOf(sym.ID); ok {
			e.Static = info.Static
			e.Platform = info.Platform.String()
			e.Deprecated = info.Deprecated
			e.Preview = info.Preview
			if info.HasCandidate {
				e.ParamCount = len(info.Candidate.Params)
				e.HasResult = info.Candidate.HasResult
			}
		}
		out = append(out, e)
	}
	return out
}

// declNameSpan prefers the name-token span for decl forms
// that carry one; everything else falls back to the
// declaration span.
func declNameSpan(decl ast.Node) contract.Span {
	switch d := decl.(type) {
	case *ast.FieldDecl:
		return d.NameSpan
	case *ast.FuncDecl:
		return d.NameSpan
	case *ast.FuncHeaderDecl:
		return d.NameSpan
	case *ast.EventListenerDecl:
		return d.NameSpan
	case *ast.DeclarePropDecl:
		return d.NameSpan
	case *ast.DeclareFuncDecl:
		return d.NameSpan
	}
	return decl.Span()
}
