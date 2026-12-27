package bind

import (
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

func (c *GraphCtx) aliasDeclaration(file, typ string) *syntax.Decl {
	if d, ok := c.visibleDeclAt(file, "alias", typ); ok {
		return d
	}
	_, name := QualifiedDeclaration(typ)
	if c.Alloc != nil && c.Alloc.Types[name] != 0 {
		return nil
	}
	if d, ok := c.Declarations().External(file, EditorDeclaration, "alias", typ, false); ok {
		return d
	}
	if d, ok := c.Declarations().External(file, BuiltinDeclaration, "alias", typ, true); ok {
		return d
	}
	return nil
}

// AliasNode decomposes an alias declaration node: parentheses are
// preserved in the parsed declaration but erased when they do not
// change the operation. A change of operator remains a nested type.
func AliasNode(node *syntax.Node) (op, leaf string, children []*syntax.Node) {
	if node == nil {
		return "", "", nil
	}
	k := node.Children
	if len(k) == 1 && k[0].Kind == syntax.KindDomainType {
		return "", tokTextJoined(k[0]), nil
	}
	if len(k) == 3 {
		if k[0].Tok == "(" && k[2].Tok == ")" {
			return AliasNode(k[1])
		}
		if op = k[1].Tok; op == "|" || op == "&" {
			var parts []*syntax.Node
			for _, child := range []*syntax.Node{k[0], k[2]} {
				if next, _, nested := AliasNode(child); next == op {
					parts = append(parts, nested...)
				} else {
					parts = append(parts, child)
				}
			}
			return op, "", parts
		}
	}
	return "", "", nil
}

func aliasNode(node *syntax.Node) (op, leaf string, children []*syntax.Node) {
	return AliasNode(node)
}

func (c *GraphCtx) aliasAccepts(file, typ string, v irpkg.TypedOperand) bool {
	seen := map[*syntax.Decl]bool{}
	var accepts func(string, *syntax.Node) bool
	accepts = func(at string, node *syntax.Node) bool {
		op, leaf, children := AliasNode(node)
		if op == "" {
			if leaf == "" {
				return false
			}
			if operandAssignable(leaf, v) ||
				c.declarationValueAssignable(syntax.SourceType{Text: leaf, File: at}, v) ||
				c.componentTypeAssignable(v.Source.File, leaf, v.Typ) {
				return true
			}
			if d := c.aliasDeclaration(at, leaf); d != nil && !seen[d] {
				seen[d] = true
				defer delete(seen, d)
				return accepts(d.File, d.AliasExpr)
			}
			return false
		}
		for _, child := range children {
			if match := accepts(at, child); match == (op == "|") {
				return match
			}
		}
		return op == "&"
	}
	if d := c.aliasDeclaration(file, typ); d != nil {
		seen[d] = true
		return accepts(d.File, d.AliasExpr)
	}
	return false
}
