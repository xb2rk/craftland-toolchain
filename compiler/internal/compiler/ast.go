package compiler

// Source-tree helpers and declaration model for the FCG front end.

import (
	"craftland/compiler/internal/syntax"
)

type Member struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // func|field|event|enum-member|tuple-field
	SigHash  string `json:"sigHash,omitempty"`
	BodyHash string `json:"bodyHash,omitempty"`
	InitHash string `json:"initHash,omitempty"`
	InitText string `json:"initText,omitempty"`
	TypeText string `json:"typeText,omitempty"`
	typeNode *syntax.Node
	initNode *syntax.Node
	// func/event members only:
	Params     []Param `json:"params,omitempty"`
	Result     string  `json:"result,omitempty"`
	resultNode *syntax.Node
	funcHeader *syntax.Node
	Line       int    `json:"line,omitempty"`
	Col        int    `json:"col,omitempty"`
	Owner      string `json:"owner,omitempty"`
	IsAsync    bool   `json:"isAsync,omitempty"`
	platform   string
	readOnly   bool
}

type Param struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	IsOut       bool   `json:"isOut,omitempty"`
	Line        int    `json:"line,omitempty"`
	Col         int    `json:"col,omitempty"`
	defaultExpr *syntax.Node
	typeNode    *syntax.Node
}

type Decl struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"` // type|enum|tuple|alias|funcpoint|component|graph|func|event
	SigHash        string `json:"sigHash,omitempty"`
	TargetText     string `json:"targetText,omitempty"`
	aliasExpr      *syntax.Node
	functionHeader *syntax.Node
	file           string
	nominalBase    string
	componentBases []string
	acceptedTypes  []string
	notNull        bool
	IsStatic       bool     `json:"isStatic,omitempty"`
	Platform       string   `json:"platform,omitempty"` // client|server from [platform_*] decorator
	Members        []Member `json:"members,omitempty"`
	Params         []Param  `json:"params,omitempty"`
	ElementType    string   `json:"elementType,omitempty"`
}

type Import struct {
	Alias  string `json:"alias"`
	Target string `json:"target"`
	Ident  string `json:"ident,omitempty"`
}

type FileIndex struct {
	Path         string   `json:"path"`
	Imports      []Import `json:"imports,omitempty"`
	Decls        []Decl   `json:"decls,omitempty"`
	RefNames     []string `json:"refNames,omitempty"`
	RefChains    []string `json:"refChains,omitempty"`
	ParseErrs    int      `json:"parseErrs"`
	sourceDigest string
	graphTree    *syntax.Node
}

type ProjectIndex struct {
	Files        map[string]*FileIndex `json:"files"`
	Order        []string              `json:"order"`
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

// memberFromField builds a Member from a fieldDecl node.
func nominalTypeDecl(n *syntax.Node) Decl {
	d := Decl{Kind: "type"}
	for _, decorator := range findChildren(n, syntax.KindDecoratorForTypeDecl) {
		if tokTextJoined(decorator) == "[notnull]" {
			d.notNull = true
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
			d.nominalBase, d.SigHash = tokTextJoined(base), hashNode(base)
			break
		}
	}
	return d
}

func memberFromField(fd *syntax.Node) Member {
	m := Member{Name: identOf(findChild(fd, syntax.KindQualifiedIdent)), Kind: "field"}
	if q := findChild(fd, syntax.KindQualifiedIdent); q != nil {
		if t := firstTok(q); t != nil {
			m.Line, m.Col = t.Line, t.Col
		}
	}
	if dt := findChild(fd, syntax.KindDomainType); dt != nil {
		m.typeNode = dt
		m.TypeText = tokTextJoined(dt)
		m.SigHash = hashNode(dt)
	}
	for _, c := range fd.Children {
		if c.Kind == syntax.KindOperand || c.Kind == syntax.KindIdentLiteralValue {
			m.initNode = c
			m.InitHash = hashNode(c)
			m.InitText = tokTextJoined(c)
		}
	}
	return m
}

func paramsOf(sig *syntax.Node) []Param {
	var out []Param
	if sig == nil {
		return out
	}
	for _, pw := range findChildren(sig, syntax.KindParametersWithOut) {
		for _, pd := range findChildren(pw, syntax.KindParameterWithOutDecl) {
			p := Param{}
			if q := findChild(pd, syntax.KindQualifiedIdent); q != nil {
				p.Name = identOf(q)
				if t := firstTok(q); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			if dt := findChild(pd, syntax.KindDomainType); dt != nil {
				p.Type = tokTextJoined(dt)
				p.typeNode = dt
			}
			if out := findChild(pd, syntax.KindOutVar); out != nil {
				p.IsOut = true
				if t := firstTok(out); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			p.defaultExpr = findChild(pd, syntax.KindBasicLit)
			out = append(out, p)
		}
	}
	return out
}

func memberFromFunc(fd *syntax.Node) Member {
	m := Member{Name: "", Kind: "func"}
	if h := findChild(fd, syntax.KindFuncHeaderDecl); h != nil {
		m.funcHeader = h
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
					m.resultNode = dt
				}
			}
		}
	}
	if cb := findChild(fd, syntax.KindCodeBlock); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

func memberFromEvent(ed *syntax.Node) Member {
	m := Member{Name: "", Kind: "event"}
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
				par := Param{}
				if q := findChild(pd, syntax.KindQualifiedIdent); q != nil {
					par.Name = identOf(q)
					if t := firstTok(q); t != nil {
						par.Line, par.Col = t.Line, t.Col
					}
				}
				if dt := findChild(pd, syntax.KindDomainType); dt != nil {
					par.Type = tokTextJoined(dt)
					par.typeNode = dt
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
func collectMembers(block *syntax.Node) []Member {
	var out []Member
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.KindComponentFieldDecl, syntax.KindPropertyDecl:
			m := memberFromField(findChild(n, syntax.KindFieldDecl))
			m.platform = declarationPlatform(n)
			for _, decorator := range findChildren(n, syntax.KindDecoratorForFieldDecl) {
				m.readOnly = m.readOnly || findChild(decorator, syntax.KindDecoratorReadOnlyDecl) != nil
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
