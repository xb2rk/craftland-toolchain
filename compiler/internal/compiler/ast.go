package compiler

// Source-tree helpers and declaration model for the FCG front end.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"strings"

	"craftland/compiler/internal/compiler/parser/antlr"
)

type gnode struct {
	Rule     string
	Tok      string
	TokType  int
	Channel  int
	Line     int
	Col      int
	Children []*gnode
}

func dumpTree(t antlr.Tree, ruleNames []string) *gnode {
	if tn, ok := t.(antlr.TerminalNode); ok {
		sym := tn.GetSymbol()
		return &gnode{Tok: sym.GetText(), TokType: sym.GetTokenType(), Channel: sym.GetChannel(), Line: sym.GetLine(), Col: sym.GetColumn()}
	}
	rc, ok := t.(antlr.RuleContext)
	if !ok {
		return &gnode{Rule: reflect.TypeOf(t).String()}
	}
	var rule string
	if index := rc.GetRuleIndex(); index >= 0 && index < len(ruleNames) {
		rule = ruleNames[index]
	} else {
		name := reflect.TypeOf(t).String()
		name = name[strings.LastIndex(name, ".")+1:]
		name = strings.TrimSuffix(strings.TrimPrefix(name, "*"), "Context")
		rule = strings.ToLower(name[:1]) + name[1:]
	}
	n := &gnode{Rule: rule}
	if children := rc.GetChildren(); len(children) != 0 {
		n.Children = make([]*gnode, len(children))
		for i, child := range children {
			n.Children[i] = dumpTree(child, ruleNames)
		}
	}
	return n
}

type Member struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"` // func|field|event|enum-member|tuple-field
	SigHash  string `json:"sigHash,omitempty"`
	BodyHash string `json:"bodyHash,omitempty"`
	InitHash string `json:"initHash,omitempty"`
	InitText string `json:"initText,omitempty"`
	TypeText string `json:"typeText,omitempty"`
	typeNode *gnode
	initNode *gnode
	// func/event members only:
	Params     []Param `json:"params,omitempty"`
	Result     string  `json:"result,omitempty"`
	resultNode *gnode
	funcHeader *gnode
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
	defaultExpr *gnode
	typeNode    *gnode
}

type Decl struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"` // type|enum|tuple|alias|funcpoint|component|graph|func|event
	SigHash        string `json:"sigHash,omitempty"`
	TargetText     string `json:"targetText,omitempty"`
	aliasExpr      *gnode
	functionHeader *gnode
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
	graphTree    *gnode
}

type ProjectIndex struct {
	Files        map[string]*FileIndex `json:"files"`
	Order        []string              `json:"order"`
	profile      *bundleProfile
	declarations *declarationRegistry
}

func chan0Toks(n *gnode, out *[]*gnode) {
	if n == nil {
		return
	}
	if n.Rule == "" {
		if n.Channel == 0 {
			*out = append(*out, n)
		}
		return
	}
	for _, c := range n.Children {
		chan0Toks(c, out)
	}
}

func allChan0(n *gnode) []*gnode {
	var out []*gnode
	chan0Toks(n, &out)
	return out
}

func tokTextJoined(n *gnode) string {
	var sb strings.Builder
	for _, t := range allChan0(n) {
		sb.WriteString(t.Tok)
	}
	return sb.String()
}

func hashNode(n *gnode) string {
	if n == nil {
		return ""
	}
	h := sha256.New()
	for _, t := range allChan0(n) {
		fmt.Fprintf(h, "%d\x00%s\x00", t.TokType, t.Tok)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func findChild(n *gnode, rule string) *gnode {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Rule == rule {
			return c
		}
	}
	return nil
}

func findChildren(n *gnode, rule string) []*gnode {
	var out []*gnode
	if n == nil {
		return out
	}
	for _, c := range n.Children {
		if c.Rule == rule {
			out = append(out, c)
		}
	}
	return out
}

// identOf returns the single identifier token text under a
// qualifiedIdent/general_identifier_token subtree.
func identOf(n *gnode) string {
	if n == nil {
		return ""
	}
	for _, t := range allChan0(n) {
		return t.Tok
	}
	return ""
}

// domainTypeName extracts the named type from a domainType subtree:
// first general_identifier_token not nested inside a generic argument.
func domainTypeName(dt *gnode) string {
	if dt == nil {
		return ""
	}
	var walk func(n *gnode, nested bool) string
	walk = func(n *gnode, nested bool) string {
		if n.Rule == "general_identifier_token" && !nested {
			return identOf(n)
		}
		for _, c := range n.Children {
			if s := walk(c, nested || c.Rule == "domainType" && c != dt); s != "" {
				return s
			}
		}
		return ""
	}
	if s := walk(dt, false); s != "" {
		return s
	}
	toks := allChan0(dt)
	if len(toks) > 0 {
		return toks[0].Tok
	}
	return ""
}

func typeNameOf(t *gnode) string {
	// t is a type_ node: name is its first identifier-ish token.
	var walk func(n *gnode) string
	walk = func(n *gnode) string {
		if n.Rule == "general_identifier_token" {
			return identOf(n)
		}
		for _, c := range n.Children {
			if c.Rule == "domainType" {
				continue // generic arguments are not the name
			}
			if s := walk(c); s != "" {
				return s
			}
		}
		return ""
	}
	if s := walk(t); s != "" {
		return s
	}
	toks := allChan0(t)
	if len(toks) > 0 {
		return toks[0].Tok
	}
	return ""
}

func unquoteStringTok(n *gnode) string {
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
func nominalTypeDecl(n *gnode) Decl {
	d := Decl{Kind: "type"}
	for _, decorator := range findChildren(n, "decoratorForTypeDecl") {
		if tokTextJoined(decorator) == "[notnull]" {
			d.notNull = true
		}
	}
	h := findChild(n, "defineTypeHeader")
	if h == nil {
		return d
	}
	d.Name = typeNameOf(findChild(h, "type_"))
	for i, ch := range h.Children {
		if d.Name == "" && ch.Rule == "" && ch.TokType == 60 {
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

func memberFromField(fd *gnode) Member {
	m := Member{Name: identOf(findChild(fd, "qualifiedIdent")), Kind: "field"}
	if q := findChild(fd, "qualifiedIdent"); q != nil {
		if t := firstTok(q); t != nil {
			m.Line, m.Col = t.Line, t.Col
		}
	}
	if dt := findChild(fd, "domainType"); dt != nil {
		m.typeNode = dt
		m.TypeText = tokTextJoined(dt)
		m.SigHash = hashNode(dt)
	}
	for _, c := range fd.Children {
		if c.Rule == "operand" || c.Rule == "identLiteralValue" {
			m.initNode = c
			m.InitHash = hashNode(c)
			m.InitText = tokTextJoined(c)
		}
	}
	return m
}

func paramsOf(sig *gnode) []Param {
	var out []Param
	if sig == nil {
		return out
	}
	for _, pw := range findChildren(sig, "parametersWithOut") {
		for _, pd := range findChildren(pw, "parameterWithOutDecl") {
			p := Param{}
			if q := findChild(pd, "qualifiedIdent"); q != nil {
				p.Name = identOf(q)
				if t := firstTok(q); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			if dt := findChild(pd, "domainType"); dt != nil {
				p.Type = tokTextJoined(dt)
				p.typeNode = dt
			}
			if out := findChild(pd, "outVar"); out != nil {
				p.IsOut = true
				if t := firstTok(out); t != nil {
					p.Line, p.Col = t.Line, t.Col
				}
			}
			p.defaultExpr = findChild(pd, "basicLit")
			out = append(out, p)
		}
	}
	return out
}

func memberFromFunc(fd *gnode) Member {
	m := Member{Name: "", Kind: "func"}
	if h := findChild(fd, "funcHeaderDecl"); h != nil {
		m.funcHeader = h
		if t := firstTok(h); t != nil {
			m.IsAsync = t.Tok == "async"
		}
		m.Name = identOf(findChild(h, "qualifiedIdent"))
		if q := findChild(h, "qualifiedIdent"); q != nil {
			if t := firstTok(q); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
		}
		if sig := findChild(h, "signature"); sig != nil {
			m.SigHash = hashNode(sig)
			m.Params = paramsOf(sig)
			if r := findChild(sig, "result"); r != nil {
				if dt := findChild(r, "domainType"); dt != nil {
					m.Result = tokTextJoined(dt)
					m.resultNode = dt
				}
			}
		}
	}
	if cb := findChild(fd, "codeBlock"); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

func memberFromEvent(ed *gnode) Member {
	m := Member{Name: "", Kind: "event"}
	hdr := findChild(ed, "eventListenHeaderDecl")
	if hdr == nil {
		hdr = findChild(ed, "eventHeaderDecl")
	}
	if hdr != nil {
		qs := findChildren(hdr, "qualifiedIdent")
		if len(qs) > 0 {
			m.Name = identOf(qs[len(qs)-1])
			if t := firstTok(qs[len(qs)-1]); t != nil {
				m.Line, m.Col = t.Line, t.Col
			}
			if len(qs) > 1 {
				m.Owner = identOf(qs[0])
			}
		}
		if p := findChild(hdr, "parameters"); p != nil {
			m.SigHash = hashNode(p)
			for _, pd := range findChildren(p, "parameterDecl") {
				par := Param{}
				if q := findChild(pd, "qualifiedIdent"); q != nil {
					par.Name = identOf(q)
					if t := firstTok(q); t != nil {
						par.Line, par.Col = t.Line, t.Col
					}
				}
				if dt := findChild(pd, "domainType"); dt != nil {
					par.Type = tokTextJoined(dt)
					par.typeNode = dt
				}
				m.Params = append(m.Params, par)
			}
		}
	}
	if cb := findChild(ed, "codeBlock"); cb != nil {
		m.BodyHash = hashNode(cb)
	}
	return m
}

// collectMembers walks a block subtree collecting member declarations
// without descending into their bodies.
func collectMembers(block *gnode) []Member {
	var out []Member
	var walk func(n *gnode)
	walk = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "componentFieldDecl", "propertyDecl":
			m := memberFromField(findChild(n, "fieldDecl"))
			m.platform = declarationPlatform(n)
			for _, decorator := range findChildren(n, "decoratorForFieldDecl") {
				m.readOnly = m.readOnly || findChild(decorator, "decoratorReadOnlyDecl") != nil
			}
			out = append(out, m)
			return
		case "fieldDecl":
			out = append(out, memberFromField(n))
			return
		case "funcDecl":
			out = append(out, memberFromFunc(n))
			return
		case "eventDecl":
			out = append(out, memberFromEvent(n))
			return
		case "codeBlock":
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(block)
	return out
}
