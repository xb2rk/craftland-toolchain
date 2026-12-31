package syntax

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// Index builders: turn a parsed syntax tree into the index model
// (FileIndex with declarations, members and references). They moved
// here from the compiler pipeline in V2-3b so later zones (loader in
// particular) index library sources without importing the pipeline.
// The unexported helpers mirror the Node methods for the established
// builder call shapes; bind keeps its own transition wrappers until
// V2-3e.

func findChild(n *Node, k Kind) *Node { return n.FindChild(k) }

func findChildren(n *Node, k Kind) []*Node { return n.FindChildren(k) }

func allChan0(n *Node) []*Node { return n.Chan0Tokens() }

func tokTextJoined(n *Node) string { return n.TokenText() }

func hashNode(n *Node) string { return n.Hash() }

func identOf(n *Node) string { return n.IdentText() }

func firstTok(n *Node) *Node { return n.FirstToken() }

func unquoteStringTok(n *Node) string {
	for _, t := range allChan0(n) {
		s := t.Tok
		if len(s) >= 2 && (s[0] == '"' || s[0] == '`') {
			s = s[1 : len(s)-1]
		}
		return s
	}
	return ""
}

// memberFromField builds a Member from a fieldDecl node.
func nominalTypeDecl(n *Node) Decl {
	d := Decl{Kind: "type"}
	for _, decorator := range findChildren(n, KindDecoratorForTypeDecl) {
		if tokTextJoined(decorator) == "[notnull]" {
			d.NotNull = true
		}
	}
	h := findChild(n, KindDefineTypeHeader)
	if h == nil {
		return d
	}
	d.Name = TypeNameOf(findChild(h, KindType))
	for i, ch := range h.Children {
		if d.Name == "" && ch.Kind == KindNone && ch.TokType == TokIdentifier {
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

func MemberFromField(fd *Node) Member {
	m := Member{Name: identOf(findChild(fd, KindQualifiedIdent)), Kind: "field"}
	if q := findChild(fd, KindQualifiedIdent); q != nil {
		if t := firstTok(q); t != nil {
			m.Line, m.Col = t.Line, t.Col
		}
	}
	if dt := findChild(fd, KindDomainType); dt != nil {
		m.TypeNode = dt
		m.TypeText = tokTextJoined(dt)
		m.SigHash = hashNode(dt)
	}
	for _, c := range fd.Children {
		if c.Kind == KindOperand || c.Kind == KindIdentLiteralValue {
			m.InitNode = c
			m.InitHash = hashNode(c)
			m.InitText = tokTextJoined(c)
		}
	}
	return m
}

func ParamsOf(sig *Node) []Param {
	var out []Param
	if sig == nil {
		return out
	}
	for _, pw := range findChildren(sig, KindParametersWithOut) {
		for _, pd := range findChildren(pw, KindParameterWithOutDecl) {
			p := Param{}
			if q := findChild(pd, KindQualifiedIdent); q != nil {
				p.Name = identOf(q)
				if t := firstTok(q); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			if dt := findChild(pd, KindDomainType); dt != nil {
				p.Type = tokTextJoined(dt)
				p.TypeNode = dt
			}
			if out := findChild(pd, KindOutVar); out != nil {
				p.IsOut = true
				if t := firstTok(out); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			p.DefaultExpr = findChild(pd, KindBasicLit)
			out = append(out, p)
		}
	}
	return out
}

func MemberFromFunc(fd *Node) Member {
	m := Member{Name: "", Kind: "func"}
	if h := findChild(fd, KindFuncHeaderDecl); h != nil {
		m.FuncHeader = h
		if t := firstTok(h); t != nil {
			m.IsAsync = t.Tok == "async"
		}
		m.Name = identOf(findChild(h, KindQualifiedIdent))
		if q := findChild(h, KindQualifiedIdent); q != nil {
			if t := firstTok(q); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
		}
		if sig := findChild(h, KindSignature); sig != nil {
			m.SigHash = hashNode(sig)
			m.Params = ParamsOf(sig)
			if r := findChild(sig, KindResult); r != nil {
				if dt := findChild(r, KindDomainType); dt != nil {
					m.Result = tokTextJoined(dt)
					m.ResultNode = dt
				}
			}
		}
	}
	if cb := findChild(fd, KindCodeBlock); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

func MemberFromEvent(ed *Node) Member {
	m := Member{Name: "", Kind: "event"}
	hdr := findChild(ed, KindEventListenHeaderDecl)
	if hdr == nil {
		hdr = findChild(ed, KindEventHeaderDecl)
	}
	if hdr != nil {
		qs := findChildren(hdr, KindQualifiedIdent)
		if len(qs) > 0 {
			m.Name = identOf(qs[len(qs)-1])
			if t := firstTok(qs[len(qs)-1]); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
			if len(qs) > 1 {
				m.Owner = identOf(qs[0])
			}
		}
		if p := findChild(hdr, KindParameters); p != nil {
			m.SigHash = hashNode(p)
			for _, pd := range findChildren(p, KindParameterDecl) {
				par := Param{}
				if q := findChild(pd, KindQualifiedIdent); q != nil {
					par.Name = identOf(q)
					if t := firstTok(q); t != nil {
						par.Line, par.Col = t.Line, t.Col
					}
				}
				if dt := findChild(pd, KindDomainType); dt != nil {
					par.Type = tokTextJoined(dt)
					par.TypeNode = dt
				}
				m.Params = append(m.Params, par)
			}
		}
	}
	if cb := findChild(ed, KindCodeBlock); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

// collectMembers walks a block subtree collecting member declarations
// without descending into their bodies.
func collectMembers(block *Node) []Member {
	var out []Member
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case KindComponentFieldDecl, KindPropertyDecl:
			m := MemberFromField(findChild(n, KindFieldDecl))
			m.Platform = declarationPlatform(n)
			for _, decorator := range findChildren(n, KindDecoratorForFieldDecl) {
				m.ReadOnly = m.ReadOnly || findChild(decorator, KindDecoratorReadOnlyDecl) != nil
			}
			out = append(out, m)
			return
		case KindFieldDecl:
			out = append(out, MemberFromField(n))
			return
		case KindFuncDecl:
			out = append(out, MemberFromFunc(n))
			return
		case KindEventDecl:
			out = append(out, MemberFromEvent(n))
			return
		case KindCodeBlock:
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(block)
	return out
}

// IndexParsedFile builds the FileIndex for one parsed source file:
// imports, declarations (in source order, sorted by name/kind),
// identifier references and dotted ref chains. digest is the source
// content digest recorded for cache verification (SourceDigest).
func IndexParsedFile(rel, digest string, root *Node, errs int) *FileIndex {
	fi := &FileIndex{Path: rel, ParseErrs: errs, SourceDigest: digest}

	var visit func(n *Node)
	visit = func(n *Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case KindImportFile:
			imp := Import{Target: unquoteStringTok(findChild(n, KindString))}
			if q := findChild(n, KindQualifiedIdent); q != nil {
				imp.Alias = identOf(q)
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case KindImportPartFile:
			imp := Import{Target: unquoteStringTok(findChild(n, KindString))}
			if q := findChild(n, KindQualifiedIdent); q != nil {
				imp.Alias = identOf(q)
			}
			for _, t := range allChan0(n) {
				if t.TokType == TokIdentifier { // IDENTIFIER right after import
					imp.Ident = t.Tok
					break
				}
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case KindDefineType:
			fi.Decls = append(fi.Decls, nominalTypeDecl(n))
			return
		case KindDefineEnum:
			fi.Decls = append(fi.Decls, enumDecl(n))
			return
		case KindDefineTuple:
			d := Decl{Kind: "tuple"}
			if dt := findChild(n, KindDomainType); dt != nil {
				d.Name = DomainTypeName(dt)
			}
			if blk := findChild(n, KindTupleBlock); blk != nil {
				d.Members = collectMembers(blk)
				for i := range d.Members {
					d.Members[i].Kind = "tuple-field"
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindDefineAlias:
			h := findChild(n, KindDefineAliasHeader)
			d := Decl{Kind: "alias"}
			if h != nil {
				d.Name = identOf(findChild(h, KindQualifiedIdent))
				if a := findChild(h, KindAliasStmt); a != nil {
					d.TargetText = tokTextJoined(a)
					d.SigHash = hashNode(a)
					d.AliasExpr = a
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindDefineFuncPointType:
			d := Decl{Kind: "funcpoint"}
			if tn := findChild(n, KindType); tn != nil {
				d.Name = TypeNameOf(tn)
			}
			if a := findChild(n, KindAnonFuncHeaderDecl); a != nil {
				d.SigHash = hashNode(a)
				d.FunctionHeader = a
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindDefineComponent:
			h := findChild(n, KindDefineComponentHeader)
			d := Decl{Kind: "component", ComponentBases: componentBases(n)}
			if h != nil {
				// partial flag = ABSTRACT/PARTIAL tokens before COMPONENT
				var pre []string
				for _, c := range h.Children {
					if c.Kind == KindComponentDecl {
						break
					}
					if c.Kind == KindNone {
						pre = append(pre, c.Tok)
					}
				}
				d.SigHash = hashStrings(pre)
				if cd := findChild(h, KindComponentDecl); cd != nil {
					d.Name = DomainTypeName(findChild(cd, KindDomainType))
					if blk := findChild(cd, KindComponentBlockDecl); blk != nil {
						d.Members = collectMembers(blk)
					}
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindDefineGraph:
			d := Decl{Kind: "graph"}
			if dg := findChild(n, KindDeclareGraph); dg != nil {
				for _, c := range dg.Children {
					if c.Tok == "static" {
						d.IsStatic = true
					}
					if c.Kind == KindNone && c.TokType == TokIdentifier {
						d.Name = c.Tok
						break
					}
				}
				if blk := findChild(dg, KindDeclareGraphBlock); blk != nil {
					d.Members = graphBlockMembers(blk)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindGraphDecl:
			d := Decl{Kind: "graph"}
			for _, c := range n.Children {
				if c.Kind == KindDecoratorForGraph {
					platform := strings.ToLower(tokTextJoined(c))
					if platform == "[platform_server]" {
						d.Platform = "server"
					} else if platform == "[platform_client]" {
						d.Platform = "client"
					}
				}
				if c.Kind == KindNone && c.Tok == "static" {
					d.IsStatic = true
				}
				if c.Kind == KindNone && c.TokType == TokIdentifier {
					d.Name = c.Tok
					break
				}
			}
			if blk := findChild(n, KindGraphBlock); blk != nil {
				d.Members = collectMembers(blk)
			}
			fi.Decls = append(fi.Decls, d)
			return
		case KindDefineFunc:
			if h := findChild(n, KindFuncHeaderDecl); h != nil {
				m := MemberFromFunc(n)
				fi.Decls = append(fi.Decls, Decl{Kind: "func", Name: m.Name, SigHash: m.SigHash,
					Platform: declarationPlatform(n), Members: []Member{m}})
			}
			return
		case KindDefineEvent:
			hdr := findChild(n, KindEventHeaderDecl)
			d := Decl{Kind: "event", Platform: declarationPlatform(n)}
			if hdr != nil {
				d.Name = identOf(findChild(hdr, KindQualifiedIdent))
				if p := findChild(hdr, KindParameters); p != nil {
					d.SigHash = hashNode(p)
					d.Params = MemberFromEvent(n).Params
				}
			}
			// Stock tolerates a repeated identical event declaration; keep a
			// single declaration so lookup and binding stay unambiguous. A
			// repeated name with a different signature still stays duplicated
			// and fails binding.
			if d.Name != "" {
				duplicate := false
				for _, prev := range fi.Decls {
					if prev.Kind == "event" && prev.Name == d.Name && prev.Platform == d.Platform && prev.SigHash == d.SigHash && SameParams(prev.Params, d.Params) {
						duplicate = true
						break
					}
				}
				if duplicate {
					return
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(root)

	// References: identifier tokens under general_identifier_token,
	// plus dotted chains over the channel-0 token stream.
	nameSet := map[string]bool{}
	var refWalk func(n *Node)
	refWalk = func(n *Node) {
		if n == nil {
			return
		}
		if n.Kind == KindGeneralIdentifierToken {
			if s := identOf(n); s != "" {
				nameSet[s] = true
			}
			return
		}
		for _, c := range n.Children {
			refWalk(c)
		}
	}
	refWalk(root)
	for name := range nameSet {
		fi.RefNames = append(fi.RefNames, name)
	}
	sort.Strings(fi.RefNames)

	// Soft keywords that can also act as identifiers in dotted chains.
	identTypes := map[TokKind]bool{
		TokIdentifier: true, TokList: true, TokMap: true,
		TokColor: true, TokEntity: true, TokType: true,
		TokElement: true, TokFrom: true,
	}
	toks := allChan0(root)
	chainSet := map[string]bool{}
	for i := 0; i < len(toks); i++ {
		if !identTypes[toks[i].TokType] {
			continue
		}
		parts := []string{toks[i].Tok}
		j := i
		for j+2 < len(toks) && toks[j+1].TokType == TokDot && identTypes[toks[j+2].TokType] {
			parts = append(parts, toks[j+2].Tok)
			j += 2
		}
		if len(parts) > 1 {
			chainSet[strings.Join(parts, ".")] = true
		}
	}
	for c := range chainSet {
		fi.RefChains = append(fi.RefChains, c)
	}
	sort.Strings(fi.RefChains)
	for i := range fi.Decls {
		fi.Decls[i].File = rel
	}
	sort.Slice(fi.Decls, func(a, b int) bool {
		if fi.Decls[a].Name != fi.Decls[b].Name {
			return fi.Decls[a].Name < fi.Decls[b].Name
		}
		return fi.Decls[a].Kind < fi.Decls[b].Kind
	})
	return fi
}

func graphBlockMembers(blk *Node) []Member {
	var out []Member
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case KindDeclareGraphDefProp:
			m := Member{Name: identOf(findChild(n, KindQualifiedIdent)), Kind: "field"}
			if dt := findChild(n, KindDomainType); dt != nil {
				m.TypeText = tokTextJoined(dt)
				m.SigHash = hashNode(dt)
			}
			out = append(out, m)
			return
		case KindDeclareGraphDefFunc:
			m := Member{Name: identOf(findChild(n, KindQualifiedIdent)), Kind: "func"}
			if sig := findChild(n, KindSignature); sig != nil {
				m.SigHash = hashNode(sig)
			}
			out = append(out, m)
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(blk)
	return out
}

func hashStrings(ss []string) string {
	h := sha256.New()
	for _, s := range ss {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func enumDecl(n *Node) Decl {
	h := findChild(n, KindDefineEnumHeader)
	d := Decl{Kind: "enum", Name: DomainTypeName(findChild(h, KindDomainType))}
	for _, decorator := range findChildren(n, KindDecoratorForEnumDecl) {
		if element := findChild(decorator, KindDecoratorElementDecl); element != nil {
			d.ElementType = tokTextJoined(findChild(element, KindDomainType))
		}
		if accept := findChild(decorator, KindDecoratorAcceptDecl); accept != nil {
			for _, typ := range findChildren(accept, KindDomainType) {
				d.AcceptedTypes = append(d.AcceptedTypes, tokTextJoined(typ))
			}
		}
	}
	blk := findChild(h, KindEnumBlock)
	if blk == nil {
		blk = findChild(n, KindEnumBlock)
	}
	var visit func(*Node)
	visit = func(x *Node) {
		if x == nil {
			return
		}
		if x.Kind == KindEnumStmt {
			m := Member{Kind: "enum-member", Name: identOf(findChild(x, KindQualifiedIdent))}
			if lit := findChild(x, KindBasicLit); lit != nil {
				m.SigHash = hashNode(lit)
				m.InitHash = m.SigHash
				m.InitText = tokTextJoined(lit)
			}
			d.Members = append(d.Members, m)
			return
		}
		for _, ch := range x.Children {
			visit(ch)
		}
	}
	visit(blk)
	return d
}

func componentBases(n *Node) []string {
	var bases []string
	for _, decorator := range findChildren(n, KindDecoratorForComponentDecl) {
		if combine := findChild(decorator, KindDecoratorCombineDecl); combine != nil {
			for _, child := range combine.Children {
				if child.Kind == KindDomainType || child.Kind == KindQualifiedIdent {
					bases = append(bases, tokTextJoined(child))
				}
			}
		}
	}
	return bases
}

func declarationPlatform(decl *Node) string {
	var client, server bool
	if decl != nil {
		for _, child := range decl.Children {
			if !strings.HasPrefix(child.Kind.String(), "decorator") {
				continue
			}
			switch tokTextJoined(child) {
			case "[platform_client]":
				client = true
			case "[platform_server]":
				server = true
			}
		}
	}
	if client != server {
		if client {
			return "client"
		}
		return "server"
	}
	return ""
}

func SameParams(a, b []Param) bool {
	if len(a) != len(b) {
		return false
	}
	for i, p := range a {
		if p.Type != b[i].Type || p.IsOut != b[i].IsOut {
			return false
		}
	}
	return true
}
