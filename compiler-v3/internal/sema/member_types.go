package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) fieldTypeOf(sym *Symbol, name string) (TypeInfo, bool) {
	for _, f := range c.ix.mergedFields(sym) {
		if f.Name == name {
			if f.Type != nil {
				return c.classifyInFile(sym.FileID, *f.Type), true
			}
			if f.Init != nil {
				// Field init was already checked at its declaration;
				// here we only need its type (no re-checking, to avoid
				// duplicate diagnostics and init-reference recursion).
				return c.inferredInitType(sym, f.Init)
			}
			return TypeInfo{Class: ClassUnknown}, true
		}
	}
	// Graph fields live as KindField symbols owned by the graph.
	if sym.ID.Kind == KindGraph {
		return c.graphMemberType(sym, name)
	}
	return TypeInfo{}, false
}

// inferredInitType classifies a field initializer's type without
// re-checking it: explicit composite type annotations and literals
// classify directly in the declaring file's context.

// inferredInitType classifies a field initializer's type without
// re-checking it: explicit composite type annotations and literals
// classify directly in the declaring file's context.
func (c *checker) inferredInitType(sym *Symbol, init ast.Expr) (TypeInfo, bool) {
	switch v := init.(type) {
	case *ast.MapLitExpr:
		if v.Type != nil {
			return c.classifyInFile(sym.FileID, *v.Type), true
		}
	case *ast.ListLitExpr:
		if v.Type != nil {
			return c.classifyInFile(sym.FileID, *v.Type), true
		}
	case *ast.TupleLitExpr:
		return c.classifyInFile(sym.FileID, ast.DomainType{Qualifier: v.Qualifier, Type: ast.TypeRef{Kind: ast.TypeNamed, Name: v.Name}}), true
	case *ast.VectorLitExpr:
		return c.classifyInFile(sym.FileID, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: v.Head}}), true
	case *ast.LiteralExpr:
		return literalType(v), true
	case *ast.ParenExpr:
		return c.inferredInitType(sym, v.Value)
	}
	return TypeInfo{Class: ClassUnknown}, true
}

func (c *checker) graphMemberType(graph *Symbol, name string) (TypeInfo, bool) {
	for _, s := range c.ix.byOwnerName[ownerKey{module: graph.ID.Module, owner: graph.ID.Name, name: name}] {
		if s.ID.Kind == KindField {
			if s.Domain != nil {
				return c.classifyInFile(s.FileID, *s.Domain), true
			}
			if s.Init != nil {
				return c.inferredInitType(s, s.Init)
			}
			return TypeInfo{Class: ClassUnknown}, true
		}
		if s.ID.Kind == KindFunc {
			return TypeInfo{Class: ClassFunc, Name: name}, true
		}
	}
	return TypeInfo{}, false
}

func (c *checker) classifyInFile(fid contract.FileID, dt ast.DomainType) TypeInfo {
	if _, ok := c.ix.File(fid); ok && fid != 0 {
		saved := c.file
		if fi, ok := c.ix.File(fid); ok {
			c.file = fi
		}
		t := c.ix.Classify(fid, dt)
		c.file = saved
		return t
	}
	return c.classify(dt)
}
