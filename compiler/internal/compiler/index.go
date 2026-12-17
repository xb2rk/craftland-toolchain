package compiler

// CC12.8-lite: declaration index + member-level delta classification
// + conservative invalidate closure, built on the reconstructed
// parser trees (same gnode dump as the equivalence driver).
//
// This is a shadow analysis tool for the CC12.8 investment decision:
// it never feeds the wrapper's routing. Categories follow PLAN.md
// CC12.8: body / constant / signature / alias / event / partial /
// import / resource (resource = .meta sidecars, out of scope here).
// Invalidate is conservative: any file whose identifier references
// touch a changed declaration (plus transitive importers) is listed;
// body-only changes invalidate nothing by construction.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"

	"craftland/compiler/internal/compiler/parser/antlr"

	gen "craftland/compiler/internal/compiler/parser/gen"
	lex "craftland/compiler/internal/compiler/parser/lexer"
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

func dumpTree(t antlr.Tree) *gnode {
	if tn, ok := t.(antlr.TerminalNode); ok {
		sym := tn.GetSymbol()
		return &gnode{Tok: sym.GetText(), TokType: sym.GetTokenType(), Channel: sym.GetChannel(), Line: sym.GetLine(), Col: sym.GetColumn()}
	}
	rc, ok := t.(antlr.RuleContext)
	if !ok {
		return &gnode{Rule: reflect.TypeOf(t).String()}
	}
	name := reflect.TypeOf(t).String()
	name = name[strings.LastIndex(name, ".")+1:]
	name = strings.TrimPrefix(name, "*")
	name = strings.TrimSuffix(name, "Context")
	rule := strings.ToLower(name[:1]) + name[1:]
	n := &gnode{Rule: rule}
	for i := 0; i < rc.GetChildCount(); i++ {
		n.Children = append(n.Children, dumpTree(rc.GetChild(i)))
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
	aliasTypes     []string
	functionHeader *gnode
	file           string
	nominalBase    string
	componentBases []string
	acceptedTypes  []string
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
	Files   map[string]*FileIndex `json:"files"`
	Order   []string              `json:"order"`
	profile *bundleProfile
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

func indexFile(rel string, src string) *FileIndex {
	root, errs := parseSourceTree(src)
	return indexParsedFile(rel, src, root, errs)
}

func parseSourceTree(src string) (*gnode, int) {
	var parser sourceParser
	return parser.parse(src)
}

// One project owns the ANTLR recognizers and their prediction tables. The
// copied tree has no references to the recognizers or their input streams.
type sourceParser struct {
	lexer        *lex.FCGLexer
	parser       *gen.FCGParser
	lexerErrors  errListener
	parserErrors errListener
}

func (s *sourceParser) parse(src string) (*gnode, int) {
	input := antlr.NewInputStream(src)
	if s.lexer == nil {
		s.lexer = lex.NewFCGLexer(input)
		s.lexer.RemoveErrorListeners()
		s.lexer.AddErrorListener(&s.lexerErrors)
		s.parser = gen.NewFCGParser(antlr.NewCommonTokenStream(s.lexer, 0))
		s.parser.RemoveErrorListeners()
		s.parser.AddErrorListener(&s.parserErrors)
	} else {
		s.lexer.SetInputStream(input)
		s.parser.SetInputStream(antlr.NewCommonTokenStream(s.lexer, 0))
	}
	s.lexerErrors.msgs = s.lexerErrors.msgs[:0]
	s.parserErrors.msgs = s.parserErrors.msgs[:0]
	tree := s.parser.SourceFile()
	return dumpTree(tree), len(s.lexerErrors.msgs) + len(s.parserErrors.msgs)
}

func indexParsedFile(rel, src string, root *gnode, errs int) *FileIndex {
	fi := &FileIndex{Path: rel, ParseErrs: errs, sourceDigest: digestHex([]byte(src))}

	var visit func(n *gnode)
	visit = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "importFile":
			imp := Import{Target: unquoteStringTok(findChild(n, "string_"))}
			if q := findChild(n, "qualifiedIdent"); q != nil {
				imp.Alias = identOf(q)
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case "importPartFile":
			imp := Import{Target: unquoteStringTok(findChild(n, "string_"))}
			if q := findChild(n, "qualifiedIdent"); q != nil {
				imp.Alias = identOf(q)
			}
			for _, t := range allChan0(n) {
				if t.TokType == 60 { // IDENTIFIER right after import
					imp.Ident = t.Tok
					break
				}
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case "defineType":
			fi.Decls = append(fi.Decls, nominalTypeDecl(n))
			return
		case "defineEnum":
			fi.Decls = append(fi.Decls, enumDecl(n))
			return
		case "defineTuple":
			d := Decl{Kind: "tuple"}
			if dt := findChild(n, "domainType"); dt != nil {
				d.Name = domainTypeName(dt)
			}
			if blk := findChild(n, "tupleBlock"); blk != nil {
				d.Members = collectMembers(blk)
				for i := range d.Members {
					d.Members[i].Kind = "tuple-field"
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineAlias":
			h := findChild(n, "defineAliasHeader")
			d := Decl{Kind: "alias"}
			if h != nil {
				d.Name = identOf(findChild(h, "qualifiedIdent"))
				if a := findChild(h, "aliasStmt"); a != nil {
					d.TargetText = tokTextJoined(a)
					d.SigHash = hashNode(a)
					d.aliasTypes = aliasAlternatives(a)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineFuncPointType":
			d := Decl{Kind: "funcpoint"}
			if tn := findChild(n, "type_"); tn != nil {
				d.Name = typeNameOf(tn)
			}
			if a := findChild(n, "anonFuncHeaderDecl"); a != nil {
				d.SigHash = hashNode(a)
				d.functionHeader = a
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineComponent":
			h := findChild(n, "defineComponentHeader")
			d := Decl{Kind: "component", componentBases: componentBases(n)}
			if h != nil {
				// partial flag = ABSTRACT/PARTIAL tokens before COMPONENT
				var pre []string
				for _, c := range h.Children {
					if c.Rule == "componentDecl" {
						break
					}
					if c.Rule == "" {
						pre = append(pre, c.Tok)
					}
				}
				d.SigHash = hashStrings(pre)
				if cd := findChild(h, "componentDecl"); cd != nil {
					d.Name = domainTypeName(findChild(cd, "domainType"))
					if blk := findChild(cd, "componentBlockDecl"); blk != nil {
						d.Members = collectMembers(blk)
					}
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineGraph":
			d := Decl{Kind: "graph"}
			if dg := findChild(n, "declareGraph"); dg != nil {
				for _, c := range dg.Children {
					if c.Tok == "static" {
						d.IsStatic = true
					}
					if c.Rule == "" && c.TokType == 60 {
						d.Name = c.Tok
						break
					}
				}
				if blk := findChild(dg, "declareGraphBlock"); blk != nil {
					d.Members = graphBlockMembers(blk)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "graphDecl":
			d := Decl{Kind: "graph"}
			for _, c := range n.Children {
				if c.Rule == "decoratorForGraph" {
					platform := strings.ToLower(tokTextJoined(c))
					if platform == "[platform_server]" {
						d.Platform = "server"
					} else if platform == "[platform_client]" {
						d.Platform = "client"
					}
				}
				if c.Rule == "" && c.Tok == "static" {
					d.IsStatic = true
				}
				if c.Rule == "" && c.TokType == 60 {
					d.Name = c.Tok
					break
				}
			}
			if blk := findChild(n, "graphBlock"); blk != nil {
				d.Members = collectMembers(blk)
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineFunc":
			if h := findChild(n, "funcHeaderDecl"); h != nil {
				m := memberFromFunc(&gnode{Rule: "funcDecl", Children: []*gnode{h}})
				fi.Decls = append(fi.Decls, Decl{Kind: "func", Name: m.Name, SigHash: m.SigHash})
			}
			return
		case "defineEvent":
			hdr := findChild(n, "eventHeaderDecl")
			d := Decl{Kind: "event"}
			if hdr != nil {
				d.Name = identOf(findChild(hdr, "qualifiedIdent"))
				if p := findChild(hdr, "parameters"); p != nil {
					d.SigHash = hashNode(p)
					d.Params = memberFromEvent(n).Params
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
	var refWalk func(n *gnode)
	refWalk = func(n *gnode) {
		if n == nil {
			return
		}
		if n.Rule == "general_identifier_token" {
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

	identTypes := map[int]bool{60: true, 53: true, 54: true, 49: true, 56: true, 43: true, 15: true, 17: true}
	toks := allChan0(root)
	chainSet := map[string]bool{}
	for i := 0; i < len(toks); i++ {
		if !identTypes[toks[i].TokType] {
			continue
		}
		parts := []string{toks[i].Tok}
		j := i
		for j+2 < len(toks) && toks[j+1].TokType == 70 && identTypes[toks[j+2].TokType] {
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
		fi.Decls[i].file = rel
	}
	sort.Slice(fi.Decls, func(a, b int) bool {
		if fi.Decls[a].Name != fi.Decls[b].Name {
			return fi.Decls[a].Name < fi.Decls[b].Name
		}
		return fi.Decls[a].Kind < fi.Decls[b].Kind
	})
	return fi
}

func graphBlockMembers(blk *gnode) []Member {
	var out []Member
	var walk func(n *gnode)
	walk = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "declareGraphDefProp":
			m := Member{Name: identOf(findChild(n, "qualifiedIdent")), Kind: "field"}
			if dt := findChild(n, "domainType"); dt != nil {
				m.TypeText = tokTextJoined(dt)
				m.SigHash = hashNode(dt)
			}
			out = append(out, m)
			return
		case "declareGraphDefFunc":
			m := Member{Name: identOf(findChild(n, "qualifiedIdent")), Kind: "func"}
			if sig := findChild(n, "signature"); sig != nil {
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

func indexProject(root string) (*ProjectIndex, error) {
	return buildProjectIndex(root, false, nil, 1)
}

func buildProjectIndex(root string, keepGraphs bool, profile *bundleProfile, workers int) (*ProjectIndex, error) {
	var paths []string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := filepath.Ext(p)
		if ext != ".fcg" && ext != ".fcc" && ext != ".fcgt" {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err == nil {
			paths = append(paths, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	workers = min(max(1, workers), max(1, len(paths)))
	entries := make([]*FileIndex, len(paths))
	failures := make([]error, len(paths))
	workerProfiles := make([]*bundleProfile, workers)
	run := func(worker int) {
		var parser sourceParser
		var stats *bundleProfile
		if profile != nil {
			stats = startBundleProfile()
		}
		for i := worker; i < len(paths); i += workers {
			entries[i], failures[i] = indexSourceFile(root, paths[i], keepGraphs, &parser, stats)
		}
		workerProfiles[worker] = stats
	}
	start := profile.start()
	if workers == 1 {
		run(0)
	} else {
		var group sync.WaitGroup
		for worker := range workers {
			group.Go(func() { run(worker) })
		}
		group.Wait()
	}
	profile.record("indexWall", start)
	if profile != nil {
		for _, stats := range workerProfiles {
			profile.merge(stats)
		}
		profile.counts["parseWorkers"] = workers
	}

	// Workers produce file-local trees only. Identity allocation still consumes
	// the same ordered index, independent of when any worker finishes.
	idx := &ProjectIndex{Files: make(map[string]*FileIndex, len(paths)), Order: paths, profile: profile}
	for i, path := range paths {
		if failures[i] != nil {
			return nil, failures[i]
		}
		idx.Files[path] = entries[i]
	}
	indexGraphImportSpellings(root, idx)
	sort.Strings(idx.Order)
	return idx, nil
}

func indexSourceFile(root, path string, keepGraphs bool, parser *sourceParser, profile *bundleProfile) (*FileIndex, error) {
	start := profile.start()
	data, err := os.ReadFile(filepath.Join(root, path))
	profile.record("sourceRead", start)
	if err != nil {
		return nil, err
	}
	src := string(data)
	start = profile.start()
	tree, errs := parser.parse(src)
	profile.record("parseIndex", start)
	start = profile.start()
	fi := indexParsedFile(path, src, tree, errs)
	profile.record("index", start)
	if keepGraphs && filepath.Ext(path) == ".fcg" {
		fi.graphTree = tree
	}
	return fi, nil
}

// Stock assigns graph blob and debug identities to the logical source path.
// On a case-insensitive filesystem an import may name the same file under a
// second spelling. Prove the physical identity before indexing that unit.
func indexGraphImportSpellings(root string, idx *ProjectIndex) {
	byFoldedPath := make(map[string]string, len(idx.Files))
	for file := range idx.Files {
		if filepath.Ext(file) != ".fcg" {
			continue
		}
		key := strings.ToLower(file)
		if _, duplicate := byFoldedPath[key]; duplicate {
			byFoldedPath[key] = ""
		} else {
			byFoldedPath[key] = file
		}
	}
	for i := 0; i < len(idx.Order); i++ {
		file := idx.Order[i]
		for _, im := range idx.Files[file].Imports {
			name := localImportPath(file, im.Target)
			if name == "" || idx.Files[name] != nil {
				continue
			}
			physical := byFoldedPath[strings.ToLower(name)]
			if physical == "" {
				continue
			}
			want, err := os.Stat(filepath.Join(root, name))
			if err != nil {
				continue
			}
			actual, err := os.Stat(filepath.Join(root, physical))
			if err != nil || !os.SameFile(want, actual) {
				continue
			}
			unit := *idx.Files[physical]
			unit.Path = name
			idx.Files[name] = &unit
			idx.Order = append(idx.Order, name)
		}
	}
}

// ---------- delta classification ----------

type Change struct {
	File     string `json:"file"`
	Category string `json:"category"` // body|constant|signature|alias|event|partial|import|enum|member-added|member-removed|decl-added|decl-removed|file-added|file-removed
	Decl     string `json:"decl,omitempty"`
	DeclKind string `json:"declKind,omitempty"`
	Member   string `json:"member,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

func declKey(d Decl) string     { return d.Kind + ":" + d.Name }
func memberKey(m Member) string { return m.Kind + ":" + m.Name }

func classifyDelta(prev, cur *ProjectIndex) []Change {
	var changes []Change
	paths := map[string]bool{}
	for p := range prev.Files {
		paths[p] = true
	}
	for p := range cur.Files {
		paths[p] = true
	}
	sorted := make([]string, 0, len(paths))
	for p := range paths {
		sorted = append(sorted, p)
	}
	sort.Strings(sorted)
	for _, p := range sorted {
		pf, inPrev := prev.Files[p]
		cf, inCur := cur.Files[p]
		if !inPrev {
			changes = append(changes, Change{File: p, Category: "file-added"})
			continue
		}
		if !inCur {
			changes = append(changes, Change{File: p, Category: "file-removed"})
			continue
		}
		// imports
		impOf := func(f *FileIndex) map[string]string {
			m := map[string]string{}
			for _, im := range f.Imports {
				m[im.Alias] = im.Target
			}
			return m
		}
		pi, ci := impOf(pf), impOf(cf)
		impKeys := map[string]bool{}
		for k := range pi {
			impKeys[k] = true
		}
		for k := range ci {
			impKeys[k] = true
		}
		for _, alias := range sortedKeys(impKeys) {
			if pi[alias] != ci[alias] {
				changes = append(changes, Change{File: p, Category: "import", Decl: alias, Detail: pi[alias] + " -> " + ci[alias]})
			}
		}
		pd := map[string]Decl{}
		for _, d := range pf.Decls {
			pd[declKey(d)] = d
		}
		cd := map[string]Decl{}
		for _, d := range cf.Decls {
			cd[declKey(d)] = d
		}
		keys := map[string]bool{}
		for k := range pd {
			keys[k] = true
		}
		for k := range cd {
			keys[k] = true
		}
		for _, k := range sortedKeys(keys) {
			pdcl, hasP := pd[k]
			cdcl, hasC := cd[k]
			if !hasP {
				changes = append(changes, Change{File: p, Category: "decl-added", Decl: cdcl.Name, DeclKind: cdcl.Kind})
				continue
			}
			if !hasC {
				changes = append(changes, Change{File: p, Category: "decl-removed", Decl: pdcl.Name, DeclKind: pdcl.Kind})
				continue
			}
			// per-kind signature of the declaration itself
			switch pdcl.Kind {
			case "alias":
				if pdcl.SigHash != cdcl.SigHash {
					changes = append(changes, Change{File: p, Category: "alias", Decl: pdcl.Name, DeclKind: pdcl.Kind, Detail: pdcl.TargetText + " -> " + cdcl.TargetText})
				}
			case "component":
				if pdcl.SigHash != cdcl.SigHash {
					changes = append(changes, Change{File: p, Category: "partial", Decl: pdcl.Name, DeclKind: pdcl.Kind})
				}
			case "type", "funcpoint":
				if pdcl.SigHash != cdcl.SigHash {
					changes = append(changes, Change{File: p, Category: "signature", Decl: pdcl.Name, DeclKind: pdcl.Kind})
				}
			case "func":
				if pdcl.SigHash != cdcl.SigHash {
					changes = append(changes, Change{File: p, Category: "signature", Decl: pdcl.Name, DeclKind: pdcl.Kind})
				}
			case "event":
				if pdcl.SigHash != cdcl.SigHash {
					changes = append(changes, Change{File: p, Category: "event", Decl: pdcl.Name, DeclKind: pdcl.Kind})
				}
			case "enum":
				// member-level below covers value changes; name-set diff also here
			}
			// members
			pm := map[string]Member{}
			for _, m := range pdcl.Members {
				pm[memberKey(m)] = m
			}
			cm := map[string]Member{}
			for _, m := range cdcl.Members {
				cm[memberKey(m)] = m
			}
			mkeys := map[string]bool{}
			for k := range pm {
				mkeys[k] = true
			}
			for k := range cm {
				mkeys[k] = true
			}
			for _, mk := range sortedKeys(mkeys) {
				pmm, hasP := pm[mk]
				cmm, hasC := cm[mk]
				if !hasP {
					changes = append(changes, Change{File: p, Category: "member-added", Decl: pdcl.Name, DeclKind: pdcl.Kind, Member: cmm.Name})
					continue
				}
				if !hasC {
					cat := "member-removed"
					if pmm.Kind == "event" {
						cat = "event"
					}
					changes = append(changes, Change{File: p, Category: cat, Decl: pdcl.Name, DeclKind: pdcl.Kind, Member: pmm.Name})
					continue
				}
				if pmm.SigHash != cmm.SigHash {
					cat := "signature"
					if pmm.Kind == "event" || pdcl.Kind == "enum" {
						cat = "event"
						if pdcl.Kind == "enum" {
							cat = "enum"
						}
					}
					changes = append(changes, Change{File: p, Category: cat, Decl: pdcl.Name, DeclKind: pdcl.Kind, Member: pmm.Name})
					continue
				}
				if pmm.InitHash != cmm.InitHash {
					changes = append(changes, Change{File: p, Category: "constant", Decl: pdcl.Name, DeclKind: pdcl.Kind, Member: pmm.Name})
					continue
				}
				if pmm.BodyHash != cmm.BodyHash {
					changes = append(changes, Change{File: p, Category: "body", Decl: pdcl.Name, DeclKind: pdcl.Kind, Member: pmm.Name})
				}
			}
		}
	}
	return changes
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// ---------- invalidate closure ----------

func resolveImportTarget(fromFile, target string, idx *ProjectIndex) string {
	dir := pathDir(fromFile)
	joined := cleanSlash(dir + "/" + target)
	if _, ok := idx.Files[joined]; ok {
		return joined
	}
	// basename fallback (unique)
	base := pathBase(joined)
	found := ""
	for p := range idx.Files {
		if pathBase(p) == base {
			if found != "" {
				return ""
			}
			found = p
		}
	}
	return found
}

func pathDir(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}
func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}
func cleanSlash(p string) string {
	parts := strings.Split(p, "/")
	var out []string
	for _, part := range parts {
		if part == "." || part == "" {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	return strings.Join(out, "/")
}

func computeInvalidate(prev, cur *ProjectIndex, changes []Change) (affected []string, reasons map[string][]string) {
	reasons = map[string][]string{}
	direct := map[string]bool{}
	addReason := func(file, why string) {
		if _, ok := reasons[file]; !ok {
			reasons[file] = []string{why}
		} else {
			found := false
			for _, r := range reasons[file] {
				if r == why {
					found = true
				}
			}
			if !found {
				reasons[file] = append(reasons[file], why)
			}
		}
	}
	// Names that changed in an interface-affecting way.
	type changedName struct{ decl, member, cat, file, kind string }
	var changed []changedName
	for _, ch := range changes {
		switch ch.Category {
		case "body":
			continue // body-only: no invalidate by construction
		case "file-added":
			continue
		}
		changed = append(changed, changedName{ch.Decl, ch.Member, ch.Category, ch.File, ch.DeclKind})
	}
	for _, cn := range changed {
		// Decl-name matching: always for decl-level changes; for member
		// changes only when the decl is a type-like identity whose
		// layout is part of consumers' compiled form (component/type/
		// enum). Graph members match by member name/chains only, so a
		// field constant change does not invalidate mere alias users.
		declNameMatches := cn.member == "" ||
			((cn.kind == "component" || cn.kind == "type" || cn.kind == "enum") &&
				(cn.cat == "signature" || cn.cat == "constant" || cn.cat == "enum" || cn.cat == "partial" || cn.cat == "event"))
		for path, fi := range cur.Files {
			if path == cn.file {
				continue
			}
			names := map[string]bool{}
			for _, n := range fi.RefNames {
				names[n] = true
			}
			hit := ""
			if cn.member != "" && names[cn.member] {
				hit = cn.member
			}
			if hit == "" && declNameMatches && cn.decl != "" && names[cn.decl] {
				hit = cn.decl
			}
			if hit == "" {
				for _, chain := range fi.RefChains {
					if cn.member != "" && (chain == cn.member || strings.HasSuffix(chain, "."+cn.member)) {
						hit = chain
						break
					}
					if declNameMatches && cn.decl != "" && (chain == cn.decl || strings.HasPrefix(chain, cn.decl+".")) {
						hit = chain
						break
					}
				}
			}
			if hit != "" {
				direct[path] = true
				addReason(path, cn.cat+":"+cn.decl+":"+cn.member+" via "+hit)
			}
		}
	}
	// Transitive importers closure over the union index.
	affectedSet := map[string]bool{}
	for p := range direct {
		affectedSet[p] = true
	}
	importersOf := map[string][]string{}
	for path, fi := range cur.Files {
		for _, im := range fi.Imports {
			if tgt := resolveImportTarget(path, im.Target, cur); tgt != "" && tgt != path {
				importersOf[tgt] = append(importersOf[tgt], path)
			}
		}
	}
	queue := make([]string, 0, len(direct))
	for p := range direct {
		queue = append(queue, p)
	}
	for len(queue) > 0 {
		curFile := queue[0]
		queue = queue[1:]
		for _, imp := range importersOf[curFile] {
			if !affectedSet[imp] {
				affectedSet[imp] = true
				addReason(imp, "imports "+curFile)
				queue = append(queue, imp)
			}
		}
	}
	for p := range affectedSet {
		affected = append(affected, p)
	}
	sort.Strings(affected)
	return affected, reasons
}

// ---------- commands ----------

func runIndex(path string) {
	idx, err := indexProject(path)
	if err != nil {
		panic(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(idx)
}

func runDeltaInvalidate(prevPath, newPath string, invalidate bool) {
	prev, err := indexProject(prevPath)
	if err != nil {
		panic(err)
	}
	cur, err := indexProject(newPath)
	if err != nil {
		panic(err)
	}
	changes := classifyDelta(prev, cur)
	out := map[string]any{"changes": changes}
	if changes == nil {
		out["changes"] = []Change{}
	}
	if invalidate {
		affected, reasons := computeInvalidate(prev, cur, changes)
		if affected == nil {
			affected = []string{}
		}
		out["invalidate"] = affected
		out["reasons"] = reasons
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(out)
}
