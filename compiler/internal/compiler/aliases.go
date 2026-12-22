package compiler

import (
	"strconv"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

func (c *graphCtx) aliasDeclaration(file, typ string) *syntax.Decl {
	if d, ok := c.visibleDeclAt(file, "alias", typ); ok {
		return d
	}
	_, name := bind.QualifiedDeclaration(typ)
	if c.alloc != nil && c.alloc.Types[name] != 0 {
		return nil
	}
	if d, ok := c.declarations().External(file, bind.EditorDeclaration, "alias", typ, false); ok {
		return d
	}
	if d, ok := c.declarations().External(file, bind.BuiltinDeclaration, "alias", typ, true); ok {
		return d
	}
	return nil
}

// Preserve parentheses in the parsed declaration, but erase them when they
// do not change the operation. A change of operator remains a nested type.
func aliasNode(node *syntax.Node) (op, leaf string, children []*syntax.Node) {
	if node == nil {
		return "", "", nil
	}
	k := node.Children
	if len(k) == 1 && k[0].Kind == syntax.KindDomainType {
		return "", tokTextJoined(k[0]), nil
	}
	if len(k) == 3 {
		if k[0].Tok == "(" && k[2].Tok == ")" {
			return aliasNode(k[1])
		}
		if op = k[1].Tok; op == "|" || op == "&" {
			var parts []*syntax.Node
			for _, child := range []*syntax.Node{k[0], k[2]} {
				if next, _, nested := aliasNode(child); next == op {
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

func (c *graphCtx) aliasAccepts(file, typ string, v irpkg.TypedOperand) bool {
	seen := map[*syntax.Decl]bool{}
	var accepts func(string, *syntax.Node) bool
	accepts = func(at string, node *syntax.Node) bool {
		op, leaf, children := aliasNode(node)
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

func (c *emitCtx) emitAlias(d syntax.Decl) []*wire.Msg {
	var entries []*wire.Msg
	var emit func(*syntax.Node, uint64, string, string)
	emit = func(node *syntax.Node, id uint64, name, site string) {
		op, leaf, children := aliasNode(node)
		field := wire.UgcTypeFieldAcceptTypeIDs
		var refs []uint64
		if op == "" {
			refs = append(refs, c.typeIDOfSource(syntax.SourceType{Text: leaf, File: c.file, Node: node}))
		} else {
			if op == "&" {
				field = wire.UgcTypeFieldBaseTypeIDs
			}
			for i, child := range children {
				if _, childType, _ := aliasNode(child); childType != "" {
					refs = append(refs, c.typeIDOfSource(syntax.SourceType{Text: childType, File: c.file, Node: child}))
				} else {
					childSite := site + "/" + strconv.Itoa(i)
					childID := c.alloc.StableID("alias", childSite)
					emit(child, childID, "", childSite)
					refs = append(refs, childID)
				}
			}
		}
		m := msg(map[int][]any{wire.UgcTypeFieldDeclare: v64(4), wire.UgcTypeFieldID: v64(id), field: {refs}})
		if name != "" {
			m.V[wire.UgcTypeFieldName] = s1(name)
		}
		entries = append(entries, m)
	}
	emit(d.AliasExpr, c.alloc.Types[d.Name], d.Name, d.File+"#"+d.Name)
	return entries
}
