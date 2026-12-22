package compiler

// Source-tree helpers and declaration builders for the FCG front end.
// The index model types themselves live in internal/syntax (V2-3a).

import (
	"craftland/compiler/internal/syntax"
)

type ProjectIndex struct {
	Files        map[string]*syntax.FileIndex `json:"files"`
	Order        []string                     `json:"order"`
	profile      *bundleProfile
	declarations *declarationRegistry
}

// Transition wrappers over syntax.Node (V2-1b, D-049). Production call
// sites migrated from the legacy gnode tree to syntax.Node in this slice;
// these thin helpers keep the established call shapes until slice V2-3
// moves bind into its own package and calls the syntax methods directly.
// Deletion gate: no call sites outside this file's consumers in bind
// remain — grep for these names in production must reach zero (definitions
// here excepted) before this block is deleted.
func findChild(n *syntax.Node, k syntax.Kind) *syntax.Node { return n.FindChild(k) }

func findChildren(n *syntax.Node, k syntax.Kind) []*syntax.Node { return n.FindChildren(k) }

func allChan0(n *syntax.Node) []*syntax.Node { return n.Chan0Tokens() }

func tokTextJoined(n *syntax.Node) string { return n.TokenText() }

func hashNode(n *syntax.Node) string { return n.Hash() }

func identOf(n *syntax.Node) string { return n.IdentText() }

func domainTypeName(dt *syntax.Node) string { return syntax.DomainTypeName(dt) }

func typeNameOf(t *syntax.Node) string { return syntax.TypeNameOf(t) }

func unquoteStringTok(n *syntax.Node) string {
	for _, t := range allChan0(n) {
		s := t.Tok
		if len(s) >= 2 && (s[0] == '"' || s[0] == '`') {
			s = s[1 : len(s)-1]
		}
		return s
	}
	return ""
}

// memberFromField builds a syntax.Member from a fieldDecl node.
func nominalTypeDecl(n *syntax.Node) syntax.Decl {
	d := syntax.Decl{Kind: "type"}
	for _, decorator := range findChildren(n, syntax.KindDecoratorForTypeDecl) {
		if tokTextJoined(decorator) == "[notnull]" {
			d.NotNull = true
		}
	}
	h := findChild(n, syntax.KindDefineTypeHeader)
	if h == nil {
		return d
	}
	d.Name = typeNameOf(findChild(h, syntax.KindType))
	for i, ch := range h.Children {
		if d.Name == "" && ch.Kind == syntax.KindNone && ch.TokType == syntax.TokIdentifier {
			d.Name = ch.Tok
		}
		if ch.Tok == ":" && i+1 < len(h.Children) {
			base := h.Children[i+1]
			d.NominalBase, d.SigHash = tokTextJoined(base), hashNode(base)
			break
		}
	}
	return d
}

func memberFromField(fd *syntax.Node) syntax.Member {
	m := syntax.Member{Name: identOf(findChild(fd, syntax.KindQualifiedIdent)), Kind: "field"}
	if q := findChild(fd, syntax.KindQualifiedIdent); q != nil {
		if t := firstTok(q); t != nil {
			m.Line, m.Col = t.Line, t.Col
		}
	}
	if dt := findChild(fd, syntax.KindDomainType); dt != nil {
		m.TypeNode = dt
		m.TypeText = tokTextJoined(dt)
		m.SigHash = hashNode(dt)
	}
	for _, c := range fd.Children {
		if c.Kind == syntax.KindOperand || c.Kind == syntax.KindIdentLiteralValue {
			m.InitNode = c
			m.InitHash = hashNode(c)
			m.InitText = tokTextJoined(c)
		}
	}
	return m
}

func paramsOf(sig *syntax.Node) []syntax.Param {
	var out []syntax.Param
	if sig == nil {
		return out
	}
	for _, pw := range findChildren(sig, syntax.KindParametersWithOut) {
		for _, pd := range findChildren(pw, syntax.KindParameterWithOutDecl) {
			p := syntax.Param{}
			if q := findChild(pd, syntax.KindQualifiedIdent); q != nil {
				p.Name = identOf(q)
				if t := firstTok(q); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			if dt := findChild(pd, syntax.KindDomainType); dt != nil {
				p.Type = tokTextJoined(dt)
				p.TypeNode = dt
			}
			if out := findChild(pd, syntax.KindOutVar); out != nil {
				p.IsOut = true
				if t := firstTok(out); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			p.DefaultExpr = findChild(pd, syntax.KindBasicLit)
			out = append(out, p)
		}
	}
	return out
}

func memberFromFunc(fd *syntax.Node) syntax.Member {
	m := syntax.Member{Name: "", Kind: "func"}
	if h := findChild(fd, syntax.KindFuncHeaderDecl); h != nil {
		m.FuncHeader = h
		if t := firstTok(h); t != nil {
			m.IsAsync = t.Tok == "async"
		}
		m.Name = identOf(findChild(h, syntax.KindQualifiedIdent))
		if q := findChild(h, syntax.KindQualifiedIdent); q != nil {
			if t := firstTok(q); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
		}
		if sig := findChild(h, syntax.KindSignature); sig != nil {
			m.SigHash = hashNode(sig)
			m.Params = paramsOf(sig)
			if r := findChild(sig, syntax.KindResult); r != nil {
				if dt := findChild(r, syntax.KindDomainType); dt != nil {
					m.Result = tokTextJoined(dt)
					m.ResultNode = dt
				}
			}
		}
	}
	if cb := findChild(fd, syntax.KindCodeBlock); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

func memberFromEvent(ed *syntax.Node) syntax.Member {
	m := syntax.Member{Name: "", Kind: "event"}
	hdr := findChild(ed, syntax.KindEventListenHeaderDecl)
	if hdr == nil {
		hdr = findChild(ed, syntax.KindEventHeaderDecl)
	}
	if hdr != nil {
		qs := findChildren(hdr, syntax.KindQualifiedIdent)
		if len(qs) > 0 {
			m.Name = identOf(qs[len(qs)-1])
			if t := firstTok(qs[len(qs)-1]); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
			if len(qs) > 1 {
				m.Owner = identOf(qs[0])
			}
		}
		if p := findChild(hdr, syntax.KindParameters); p != nil {
			m.SigHash = hashNode(p)
			for _, pd := range findChildren(p, syntax.KindParameterDecl) {
				par := syntax.Param{}
				if q := findChild(pd, syntax.KindQualifiedIdent); q != nil {
					par.Name = identOf(q)
					if t := firstTok(q); t != nil {
						par.Line, par.Col = t.Line, t.Col
					}
				}
				if dt := findChild(pd, syntax.KindDomainType); dt != nil {
					par.Type = tokTextJoined(dt)
					par.TypeNode = dt
				}
				m.Params = append(m.Params, par)
			}
		}
	}
	if cb := findChild(ed, syntax.KindCodeBlock); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

// collectMembers walks a block subtree collecting member declarations
// without descending into their bodies.
func collectMembers(block *syntax.Node) []syntax.Member {
	var out []syntax.Member
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.KindComponentFieldDecl, syntax.KindPropertyDecl:
			m := memberFromField(findChild(n, syntax.KindFieldDecl))
			m.Platform = declarationPlatform(n)
			for _, decorator := range findChildren(n, syntax.KindDecoratorForFieldDecl) {
				m.ReadOnly = m.ReadOnly || findChild(decorator, syntax.KindDecoratorReadOnlyDecl) != nil
			}
			out = append(out, m)
			return
		case syntax.KindFieldDecl:
			out = append(out, memberFromField(n))
			return
		case syntax.KindFuncDecl:
			out = append(out, memberFromFunc(n))
			return
		case syntax.KindEventDecl:
			out = append(out, memberFromEvent(n))
			return
		case syntax.KindCodeBlock:
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(block)
	return out
}
