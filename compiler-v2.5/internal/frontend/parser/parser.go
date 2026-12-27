// Package parser builds a typed ast.File from FC tokens. It is a
// rule-per-function recursive-descent port of the V1 hand parser
// (archived/compiler-v1/internal/parser) driven by GRAMMAR.md: file
// forms are chosen by token lookahead, expressions use precedence
// climbing with the V1 ambiguity procedure (generic-first retry,
// tuple-prefix head retry, speculative brace literals), and every
// failure is a typed contract.Diagnostic with a span. Pure: no IO.
package parser

import (
	"fmt"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/frontend/lexer"
	"craftland/compiler-v2.5/internal/source"
)

// Result is the parse outcome for one file.
type Result struct {
	File        *ast.File
	Diagnostics []contract.Diagnostic
}

// ParseFile lexes and parses one snapshot file.
func ParseFile(file source.File) Result {
	toks, diags := lexer.Lex(file.ID, file.Path, file.Bytes)
	p := &parser{toks: toks, genericFirst: true}
	p.diags = append(p.diags, diags...)
	f := p.sourceFile(file)
	return Result{File: f, Diagnostics: p.diags}
}

type parser struct {
	toks  []lexer.Token
	pos   int
	diags []contract.Diagnostic
	// genericFirst selects the generic-postfix reading of '<' over the
	// comparison reading during expression retries (V1 parseExprRetry).
	genericFirst bool
	// noTuplePrefix disallows tuple-literal prefixes while reparsing
	// if/while/for heads, where '{' after the head is the code block.
	noTuplePrefix bool
}

type checkpoint struct {
	pos   int
	diags int
}

func (p *parser) save() checkpoint { return checkpoint{pos: p.pos, diags: len(p.diags)} }

func (p *parser) restore(c checkpoint) {
	p.pos = c.pos
	p.diags = p.diags[:c.diags]
}

func (p *parser) checkpointClean(c checkpoint) bool { return len(p.diags) == c.diags }

func (p *parser) cur() lexer.Token {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}

func (p *parser) peek(n int) lexer.Token {
	i := p.pos + n
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

func (p *parser) at(k lexer.Kind) bool { return p.cur().Kind == k }

func (p *parser) atAny(ks ...lexer.Kind) bool {
	for _, k := range ks {
		if p.at(k) {
			return true
		}
	}
	return false
}

func (p *parser) advance() lexer.Token {
	t := p.cur()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *parser) diag(span contract.Span, msg string) {
	p.diags = append(p.diags, contract.Diagnostic{
		Rule: contract.RuleFrontendParseError, Severity: contract.SeverityError,
		Phase: contract.PhaseFrontend, Span: span, Message: msg,
	})
}

func (p *parser) errorf(msg string) { p.diag(p.cur().Span, msg) }

// expect consumes the current token when it matches kind; otherwise it
// records a diagnostic and returns a synthetic token without consuming.
func (p *parser) expect(kind lexer.Kind) lexer.Token {
	t := p.cur()
	if t.Kind == kind {
		return p.advance()
	}
	p.diag(t.Span, fmt.Sprintf("expected %s, got %s %q", kind, t.Kind, t.Text))
	return lexer.Token{Kind: kind, Span: t.Span}
}

// eos consumes a statement terminator: ';'/EOS/EOF, or an empty match
// before a closing bracket (V1 closingBracket predicate).
func (p *parser) eos() bool {
	if p.atAny(lexer.Semi, lexer.EOS, lexer.EOF) {
		p.advance()
		return true
	}
	if p.at(lexer.RBrace) || p.at(lexer.RParen) {
		return true
	}
	p.errorf("expected end of statement")
	return false
}

// eosSoft consumes a terminator when present and is otherwise silent.
// Used after self-delimiting constructs (decorators, same-line fields)
// where V1's strict eos counted an error but built the same tree; the
// bracket/field boundary itself is the separator (GRAMMAR §4.5/§5
// same-line field examples).
func (p *parser) eosSoft() {
	if p.atAny(lexer.Semi, lexer.EOS, lexer.EOF) {
		p.advance()
	}
}

// --- follow sets (V1 follow* equivalents, typed) ---

var (
	followTerm         = kindSet(lexer.Semi, lexer.EOS, lexer.EOF, lexer.RBrace)
	followCommaRParen  = kindSet(lexer.Comma, lexer.RParen)
	followCommaRCurly  = kindSet(lexer.Comma, lexer.RBrace)
	followRParen       = kindSet(lexer.RParen)
	followRBracket     = kindSet(lexer.RBracket)
	followColon        = kindSet(lexer.Colon)
	followComma        = kindSet(lexer.Comma)
	followLCurly       = kindSet(lexer.LBrace)
	followCommaLCurly  = kindSet(lexer.Comma, lexer.LBrace, lexer.RParen)
	followLCurlyRParen = kindSet(lexer.LBrace, lexer.RParen)
	followFieldVal     = kindSet(lexer.Semi, lexer.EOS, lexer.EOF, lexer.RBrace, lexer.Comma)
)

func kindSet(ks ...lexer.Kind) map[lexer.Kind]bool {
	m := make(map[lexer.Kind]bool, len(ks))
	for _, k := range ks {
		m[k] = true
	}
	return m
}

var followStatement = func() map[lexer.Kind]bool {
	m := kindSet(lexer.PlusPlus, lexer.MinusMinus, lexer.Assign)
	for t := range followTerm {
		m[t] = true
	}
	for t := range compoundAssignKinds {
		m[t] = true
	}
	return m
}()

var compoundAssignKinds = kindSet(
	lexer.PlusEq, lexer.MinusEq, lexer.StarEq, lexer.SlashEq, lexer.PercentEq,
	lexer.AmpEq, lexer.CaretEq, lexer.PipeEq, lexer.ShrEq, lexer.ShlEq)

// --- token classes (GRAMMAR §9.1) ---

func isGeneralIdent(k lexer.Kind) bool {
	switch k {
	case lexer.KwElement, lexer.KwFrom, lexer.KwType, lexer.KwColor,
		lexer.KwList, lexer.KwMap, lexer.KwEntity, lexer.Ident:
		return true
	}
	return false
}

func isReservedTypeWord(k lexer.Kind) bool {
	switch k {
	case lexer.KwObject, lexer.KwBool, lexer.KwInt, lexer.KwInt64,
		lexer.KwFloat, lexer.KwString, lexer.KwVector2, lexer.KwVector3,
		lexer.KwQuaternion, lexer.KwLocString, lexer.KwStruct, lexer.KwExport:
		return true
	}
	return false
}

func (p *parser) atDomainTypeStart() bool {
	k := p.cur().Kind
	return isReservedTypeWord(k) || k == lexer.KwEntity || k == lexer.KwList ||
		k == lexer.KwMap || k == lexer.KwAsync || k == lexer.KwFunc || isGeneralIdent(k)
}

func (p *parser) atAnonFuncStart() bool {
	return p.at(lexer.KwFunc) || (p.at(lexer.KwAsync) && p.peek(1).Kind == lexer.KwFunc)
}

func (p *parser) qualifiedIdent() string {
	if isGeneralIdent(p.cur().Kind) {
		return p.advance().Text
	}
	p.errorf("expected identifier")
	return ""
}

// plainIdent consumes exactly one IDENTIFIER token (graph names and
// part-import names, GRAMMAR §3.1/§3.3; gt; not a general identifier).
func (p *parser) plainIdent() string {
	if p.at(lexer.Ident) {
		return p.advance().Text
	}
	p.errorf("expected identifier")
	return ""
}

func spanOf(first, last contract.Span) contract.Span {
	first.EndByte = last.EndByte
	return first
}

func spanBetween(a, b contract.Span) contract.Span { return spanOf(a, b) }

// --- speculation helpers (V1 specNode/specSucceeds) ---

func (p *parser) specExpr(fn func() ast.Expr) (ast.Expr, bool) {
	c := p.save()
	n := fn()
	if n != nil && p.checkpointClean(c) {
		return n, true
	}
	p.restore(c)
	return nil, false
}

func (p *parser) specBool(fn func() bool) bool {
	c := p.save()
	ok := fn() && p.checkpointClean(c)
	p.restore(c)
	return ok
}

func (p *parser) specFollow(fn func() ast.Expr, follow map[lexer.Kind]bool) (ast.Expr, bool) {
	c := p.save()
	n := fn()
	if n != nil && p.checkpointClean(c) && follow[p.cur().Kind] {
		return n, true
	}
	p.restore(c)
	return nil, false
}

func (p *parser) withTupleAllowed(fn func()) {
	save := p.noTuplePrefix
	p.noTuplePrefix = false
	fn()
	p.noTuplePrefix = save
}

// parseExprRetry tries the generic-postfix reading of '<' first; when
// the parse is not clean at a follow token it rewinds and reparses
// with the comparison reading (V1 parseExprRetry).
func (p *parser) parseExprRetry(follow map[lexer.Kind]bool) ast.Expr {
	c := p.save()
	p.genericFirst = true
	n := p.parseExpression(0)
	if p.checkpointClean(c) && follow[p.cur().Kind] {
		return n
	}
	p.restore(c)
	p.genericFirst = false
	n = p.parseExpression(0)
	p.genericFirst = true
	return n
}

// --- file level (GRAMMAR §3) ---

func (p *parser) sourceFile(file source.File) *ast.File {
	f := &ast.File{Path: file.Path, FileID: file.ID}
	if p.looksLikeGraphFile() {
		f.Kind = ast.GraphFileKind
		p.graphFile(f)
	} else {
		f.Kind = ast.HeaderFileKind
		p.headerFile(f)
	}
	if len(p.toks) > 0 {
		start := p.toks[0].Span
		end := p.prevSpan()
		f.Span_ = spanBetween(start, end)
	}
	return f
}

func (p *parser) prevSpan() contract.Span {
	if p.pos == 0 {
		return p.cur().Span
	}
	return p.toks[p.pos-1].Span
}

// looksLikeGraphFile skips imports, decorator groups, separators and an
// optional STATIC, then checks for GRAPH (V1 looksLikeGraphFile).
func (p *parser) looksLikeGraphFile() bool {
	save := p.pos
	defer func() { p.pos = save }()
	for p.at(lexer.KwImport) {
		p.advance()
		for !p.atAny(lexer.Semi, lexer.EOS, lexer.EOF) {
			p.advance()
		}
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
		}
	}
	for {
		if p.at(lexer.LBracket) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
			continue
		}
		break
	}
	if p.at(lexer.KwStatic) {
		p.advance()
	}
	return p.at(lexer.KwGraph)
}

func (p *parser) skipBracketGroup() {
	depth := 0
	for !p.at(lexer.EOF) {
		t := p.advance()
		if t.Kind == lexer.LBracket {
			depth++
		}
		if t.Kind == lexer.RBracket {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (p *parser) graphFile(f *ast.File) {
	for p.at(lexer.KwImport) {
		f.Imports = append(f.Imports, p.importDecl())
		p.eos()
	}
	f.Graph = p.graphDecl()
	p.eos()
	p.expect(lexer.EOF)
}

func (p *parser) headerFile(f *ast.File) {
	for p.at(lexer.KwImport) {
		f.Imports = append(f.Imports, p.importFile())
		p.eos()
	}
	f.HeaderDecls = p.headerDecls()
	p.expect(lexer.EOF)
}

func (p *parser) importDecl() *ast.ImportDecl {
	if p.peek(1).Kind == lexer.StringLit || p.peek(1).Kind == lexer.RawStringLit {
		return p.importFile()
	}
	return p.importPartFile()
}

func (p *parser) stringText() string {
	if p.atAny(lexer.StringLit, lexer.RawStringLit) {
		return p.advance().Text
	}
	p.errorf("expected string literal")
	return ""
}

func (p *parser) importFile() *ast.ImportDecl {
	start := p.expect(lexer.KwImport).Span
	path := p.stringText()
	p.expect(lexer.KwAs)
	alias := p.qualifiedIdent()
	return &ast.ImportDecl{Lib: true, Path: path, Alias: alias, HasAli: true,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) importPartFile() *ast.ImportDecl {
	start := p.expect(lexer.KwImport).Span
	name := p.plainIdent()
	d := &ast.ImportDecl{Name: name}
	if p.at(lexer.KwAs) {
		p.advance()
		d.Alias = p.qualifiedIdent()
		d.HasAli = true
	}
	p.expect(lexer.KwFrom)
	d.Path = p.stringText()
	d.Span_ = spanBetween(start, p.prevSpan())
	return d
}

func (p *parser) graphDecl() *ast.GraphDecl {
	decs := p.parseDecorators()
	static := false
	var decStart contract.Span
	if len(decs) > 0 {
		decStart = decs[0].Span_
	}
	start := p.cur().Span
	if len(decs) > 0 {
		start = decStart
	}
	if p.at(lexer.KwStatic) {
		p.advance()
		static = true
	}
	p.expect(lexer.KwGraph)
	name := p.plainIdent()
	lb := p.expect(lexer.LBrace)
	body := p.graphElementList()
	rb := p.expect(lexer.RBrace)
	_ = lb
	return &ast.GraphDecl{Static: static, Name: name, Body: body, Decorators: decs,
		Span_: spanBetween(start, rb.Span)}
}

func (p *parser) graphElementList() []ast.Decl {
	var elems []ast.Decl
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		before := p.pos
		var elem ast.Decl
		switch p.cur().Kind {
		case lexer.KwFunc, lexer.KwAsync:
			elem = p.funcDecl()
		case lexer.KwEvent:
			elem = p.eventListenerDecl()
		default:
			elem = p.propertyDecl()
		}
		elems = append(elems, elem)
		p.eosSoft()
		if p.pos == before {
			p.advance()
		}
	}
	return elems
}

// --- header declarations (GRAMMAR §3.2/§4) ---

func (p *parser) headerDecls() []ast.Decl {
	var decls []ast.Decl
	for {
		kw, ok := p.scanHeaderKeyword()
		if !ok {
			break
		}
		before := p.pos
		var d ast.Decl
		switch kw {
		case lexer.KwDefine:
			d = p.defineTypeOrFuncPoint()
		case lexer.KwAlias:
			d = p.defineAlias()
		case lexer.KwEnum:
			d = p.defineEnum()
		case lexer.KwTuple:
			d = p.defineTuple()
		case lexer.KwComponent, lexer.KwAbstract, lexer.KwPartial:
			d = p.defineComponent()
		case lexer.KwFunc, lexer.KwAsync:
			d = p.defineFuncHeader()
		case lexer.KwEvent:
			d = p.defineEventHeader()
		case lexer.KwDeclare:
			d = p.defineDeclareGraph()
		}
		if d == nil {
			break
		}
		decls = append(decls, d)
		if kw == lexer.KwFunc || kw == lexer.KwAsync || kw == lexer.KwEvent {
			p.eos()
		}
		if p.pos == before {
			p.advance()
		}
	}
	return decls
}

func (p *parser) scanHeaderKeyword() (lexer.Kind, bool) {
	save := p.pos
	defer func() { p.pos = save }()
	for {
		if p.at(lexer.LBracket) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
			continue
		}
		break
	}
	switch p.cur().Kind {
	case lexer.KwDefine, lexer.KwAlias, lexer.KwEnum, lexer.KwTuple,
		lexer.KwComponent, lexer.KwAbstract, lexer.KwPartial,
		lexer.KwFunc, lexer.KwAsync, lexer.KwEvent, lexer.KwDeclare:
		return p.cur().Kind, true
	}
	return lexer.Invalid, false
}

func (p *parser) defineTypeOrFuncPoint() ast.Decl {
	if p.at(lexer.KwDefine) && p.defineIsFuncPoint() {
		return p.defineFuncPointType()
	}
	return p.defineType()
}

// defineIsFuncPoint scans for a depth-0 COLON followed by an anonymous
// func header before the statement end (V1 defineIsFuncPoint).
func (p *parser) defineIsFuncPoint() bool {
	depth := 0
	for i := p.pos + 1; i < len(p.toks); i++ {
		t := p.toks[i].Kind
		switch t {
		case lexer.LParen, lexer.LBracket, lexer.LBrace:
			depth++
		case lexer.RParen, lexer.RBracket, lexer.RBrace:
			depth--
		case lexer.Colon:
			if depth == 0 {
				n := p.toks[i+1].Kind
				return n == lexer.KwFunc || (n == lexer.KwAsync && i+2 < len(p.toks) && p.toks[i+2].Kind == lexer.KwFunc)
			}
		case lexer.Semi, lexer.EOS, lexer.EOF:
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

func (p *parser) defineType() ast.Decl {
	decs := p.parseDecorators()
	start := p.expect(lexer.KwDefine).Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	name := p.typeRule()
	d := &ast.DefineTypeDecl{Name: name, Decorators: decs}
	if p.at(lexer.Colon) {
		p.advance()
		dt := p.domainType()
		d.Domain = &dt
	}
	p.eos()
	d.Span_ = spanBetween(start, p.prevSpan())
	return d
}

func (p *parser) defineFuncPointType() ast.Decl {
	start := p.expect(lexer.KwDefine).Span
	name := p.typeRule()
	p.expect(lexer.Colon)
	async, sig := p.anonFuncHeader()
	p.eos()
	return &ast.DefineFuncPointDecl{Name: name, Async: async, Sig: sig,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineAlias() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	kw := p.expect(lexer.KwAlias)
	_ = kw
	name := p.qualifiedIdent()
	p.expect(lexer.Assign)
	typ := p.aliasStmt()
	p.eos()
	return &ast.AliasDecl{Name: name, Type: typ, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineEnum() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	d := &ast.EnumDecl{Decorators: decs}
	if p.at(lexer.KwPartial) {
		p.advance()
		d.Partial = true
	}
	p.expect(lexer.KwEnum)
	d.Name = p.domainType()
	p.expect(lexer.LBrace)
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		before := p.pos
		d.Members = append(d.Members, p.enumStmtDecl())
		if p.pos == before {
			p.advance()
		}
	}
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) enumStmtDecl() ast.EnumMember {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	m := ast.EnumMember{Name: p.qualifiedIdent(), Decorators: decs}
	if p.at(lexer.Assign) {
		p.advance()
		m.Value = p.basicLit()
	}
	p.eosSoft()
	m.Span_ = spanBetween(start, p.prevSpan())
	return m
}

func (p *parser) defineTuple() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	p.expect(lexer.KwTuple)
	name := p.domainType()
	p.expect(lexer.LBrace)
	d := &ast.TupleDecl{Name: name, Decorators: decs}
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		before := p.pos
		d.Fields = append(d.Fields, *p.fieldDecl())
		p.eosSoft()
		if p.pos == before {
			p.advance()
		}
	}
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) defineComponent() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	d := &ast.ComponentDecl{Decorators: decs}
	if p.atAny(lexer.KwAbstract, lexer.KwPartial) {
		d.Modifier = p.advance().Text
	}
	p.expect(lexer.KwComponent)
	d.Name = p.domainType()
	p.expect(lexer.LBrace)
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		before := p.pos
		fdecs := p.parseDecorators()
		fd := p.fieldDecl()
		fd.Decorators = fdecs
		d.Fields = append(d.Fields, *fd)
		p.eosSoft()
		if p.pos == before {
			p.advance()
		}
	}
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) defineFuncHeader() ast.Decl {
	decs := p.parseDecorators()
	async, name, sig, start := p.funcHeader()
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	return &ast.FuncHeaderDecl{Async: async, Name: name, Sig: sig, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineEventHeader() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	p.expect(lexer.KwEvent)
	name := p.qualifiedIdent()
	params := p.eventParams()
	return &ast.EventHeaderDecl{Name: name, Params: params, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineDeclareGraph() ast.Decl {
	decs := p.parseDecorators()
	start := p.cur().Span
	if len(decs) > 0 {
		start = decs[0].Span_
	}
	p.expect(lexer.KwDeclare)
	d := &ast.DeclareGraphDecl{Decorators: decs}
	if p.at(lexer.KwStatic) {
		p.advance()
		d.Static = true
	}
	p.expect(lexer.KwGraph)
	d.Name = p.plainIdent()
	p.expect(lexer.LBrace)
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		before := p.pos
		var m ast.DeclareMember
		if p.atAnonFuncStart() {
			m = p.declareFunc()
		} else {
			m = p.declareProp()
		}
		d.Body = append(d.Body, m)
		p.eosSoft()
		if p.pos == before {
			p.advance()
		}
	}
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) declareProp() ast.DeclareMember {
	start := p.cur().Span
	name := p.qualifiedIdent()
	dt := p.domainType()
	return &ast.DeclarePropDecl{Name: name, Type: dt, Span_: spanBetween(start, dt.Span_)}
}

func (p *parser) declareFunc() *ast.DeclareFuncDecl {
	start := p.cur().Span
	async := false
	if p.at(lexer.KwAsync) {
		p.advance()
		async = true
	}
	p.expect(lexer.KwFunc)
	name := p.qualifiedIdent()
	sig := p.signature()
	return &ast.DeclareFuncDecl{Async: async, Name: name, Sig: sig,
		Span_: spanBetween(start, p.prevSpan())}
}

// --- decorators (GRAMMAR §4.1) ---

func (p *parser) parseDecorators() []ast.Decorator {
	var decs []ast.Decorator
	for p.at(lexer.LBracket) {
		decs = append(decs, p.decoratorBody())
		p.eosSoft()
	}
	return decs
}

func (p *parser) decoratorBody() ast.Decorator {
	lb := p.expect(lexer.LBracket)
	d := ast.Decorator{Kind: ast.DecoratorCustom}
	switch p.cur().Kind {
	case lexer.KwAccept:
		p.advance()
		d.Kind = ast.DecoratorAccept
		first := p.domainType()
		d.Type = &first
		d.Types = append(d.Types, first)
		for p.at(lexer.Comma) {
			p.advance()
			dt := p.domainType()
			d.Types = append(d.Types, dt)
		}
	case lexer.KwElement:
		p.advance()
		d.Kind = ast.DecoratorElement
		dt := p.domainType()
		d.Type = &dt
	case lexer.KwBridging:
		p.advance()
		d.Kind = ast.DecoratorBridging
	case lexer.KwCombine:
		p.advance()
		d.Kind = ast.DecoratorCombine
		first := p.domainType()
		d.Types = append(d.Types, first)
		for p.at(lexer.Comma) {
			p.advance()
			d.Types = append(d.Types, p.domainType())
		}
	case lexer.KwReadonly:
		p.advance()
		d.Kind = ast.DecoratorReadOnly
	default:
		if p.at(lexer.Ident) {
			d.Name = p.advance().Text
		} else {
			p.errorf("expected decorator name")
		}
	}
	rb := p.expect(lexer.RBracket)
	d.Span_ = spanBetween(lb.Span, rb.Span)
	return d
}

// --- types (GRAMMAR §9) ---

func (p *parser) domainType() ast.DomainType {
	start := p.cur().Span
	dt := ast.DomainType{}
	if isGeneralIdent(p.cur().Kind) && p.peek(1).Kind == lexer.Dot {
		dt.Qualifier = p.qualifiedIdent()
		p.advance() // '.'
	}
	dt.Type = p.typeRule()
	dt.Span_ = spanBetween(start, dt.Type.Span_)
	return dt
}

func (p *parser) typeRule() ast.TypeRef {
	start := p.cur().Span
	switch {
	case p.at(lexer.KwEntity) && p.peek(1).Kind == lexer.Lt:
		return p.genericType("entity")
	case p.at(lexer.KwList) && p.peek(1).Kind == lexer.Lt:
		return p.genericType("List")
	case p.at(lexer.KwMap) && p.peek(1).Kind == lexer.Lt:
		return p.genericType("Map")
	case isReservedTypeWord(p.cur().Kind):
		tok := p.advance()
		return ast.TypeRef{Kind: ast.TypeReserved, Name: tok.Text, Span_: tok.Span}
	case p.atAnonFuncStart():
		async, sig := p.anonFuncHeader()
		return ast.TypeRef{Kind: ast.TypeFunc, Func: &ast.FuncTypeRef{Async: async, Sig: sig},
			Span_: spanBetween(start, p.prevSpan())}
	case isGeneralIdent(p.cur().Kind):
		tok := p.advance()
		return ast.TypeRef{Kind: ast.TypeNamed, Name: tok.Text, Span_: tok.Span}
	default:
		p.errorf("expected type")
		return ast.TypeRef{Kind: ast.TypeNamed, Span_: start}
	}
}

func (p *parser) genericType(base string) ast.TypeRef {
	head := p.advance() // List/Map/entity
	p.expect(lexer.Lt)
	tr := ast.TypeRef{Kind: ast.TypeGeneric, Name: base, Span_: head.Span}
	tr.Args = append(tr.Args, p.domainType())
	if base == "Map" {
		p.expect(lexer.Comma)
		tr.Args = append(tr.Args, p.domainType())
	}
	gt := p.expect(lexer.Gt)
	tr.Span_ = spanBetween(head.Span, gt.Span)
	return tr
}

// --- signatures & parameters (GRAMMAR §6) ---

func (p *parser) outVar() {
	p.expect(lexer.KwOut)
	p.expect(lexer.KwVar)
}

func (p *parser) paramWithOutDecl() ast.ParamWithOut {
	start := p.cur().Span
	prm := ast.ParamWithOut{}
	if p.at(lexer.KwOut) {
		p.outVar()
		prm.Out = true
	}
	prm.Name = p.qualifiedIdent()
	prm.Type = p.domainType()
	if p.at(lexer.Assign) {
		p.advance()
		prm.Default = p.basicLit()
	}
	if prm.Default != nil {
		prm.Span_ = spanBetween(start, prm.Default.Span())
	} else {
		prm.Span_ = spanBetween(start, prm.Type.Span_)
	}
	return prm
}

func (p *parser) paramsWithOut() []ast.ParamWithOut {
	p.expect(lexer.LParen)
	var params []ast.ParamWithOut
	if !p.at(lexer.RParen) {
		for {
			params = append(params, p.paramWithOutDecl())
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
			if p.at(lexer.RParen) {
				break
			}
		}
	}
	p.expect(lexer.RParen)
	return params
}

func (p *parser) eventParams() []ast.Param {
	p.expect(lexer.LParen)
	var params []ast.Param
	if !p.at(lexer.RParen) {
		for {
			start := p.cur().Span
			name := p.qualifiedIdent()
			dt := p.domainType()
			params = append(params, ast.Param{Name: name, Type: dt, Span_: spanBetween(start, dt.Span_)})
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
			if p.at(lexer.RParen) {
				break
			}
		}
	}
	p.expect(lexer.RParen)
	return params
}

func (p *parser) signature() ast.Signature {
	sig := ast.Signature{Params: p.paramsWithOut()}
	if p.atDomainTypeStart() {
		dt := p.domainType()
		sig.Result = &dt
	}
	return sig
}

func (p *parser) funcHeader() (async bool, name string, sig ast.Signature, start contract.Span) {
	start = p.cur().Span
	if p.at(lexer.KwAsync) {
		p.advance()
		async = true
	}
	p.expect(lexer.KwFunc)
	name = p.qualifiedIdent()
	sig = p.signature()
	return async, name, sig, start
}

func (p *parser) anonFuncHeader() (async bool, sig ast.Signature) {
	if p.at(lexer.KwAsync) {
		p.advance()
		async = true
	}
	p.expect(lexer.KwFunc)
	sig = p.signature()
	return async, sig
}

// aliasStmt / parseAlias: `|` prec 1, `&` prec 2, parens (V1 parseAlias).
func (p *parser) aliasStmt() ast.AliasExpr { return p.parseAlias(1) }

func (p *parser) parseAlias(minPrec int) ast.AliasExpr {
	var left ast.AliasExpr
	if p.at(lexer.LParen) {
		lp := p.advance()
		inner := p.parseAlias(0)
		rp := p.expect(lexer.RParen)
		left = &ast.AliasParenExpr{Inner: inner, Span_: spanBetween(lp.Span, rp.Span)}
	} else {
		dt := p.domainType()
		left = &ast.AliasTypeExpr{Type: dt, Span_: dt.Span_}
	}
	for {
		var op ast.AliasOp
		prec := 0
		switch p.cur().Kind {
		case lexer.Pipe:
			op, prec = ast.AliasOr, 1
		case lexer.Amp:
			op, prec = ast.AliasAnd, 2
		}
		if prec == 0 || prec < minPrec {
			break
		}
		p.advance()
		right := p.parseAlias(prec + 1)
		left = &ast.AliasBinaryExpr{Op: op, Left: left, Right: right,
			Span_: spanBetween(left.Span(), right.Span())}
	}
	return left
}

// --- literals & composites (GRAMMAR §10) ---

func (p *parser) basicLit() ast.Expr {
	tok := p.cur()
	switch tok.Kind {
	case lexer.NilLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitNil, Text: tok.Text, Span_: tok.Span}
	case lexer.BoolLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitBool, Text: tok.Text, Span_: tok.Span}
	case lexer.Minus:
		p.advance()
		n := p.cur()
		switch n.Kind {
		case lexer.IntLit:
			p.advance()
			return &ast.LiteralExpr{Kind: ast.LitInt, Text: n.Text, Neg: true, Span_: spanBetween(tok.Span, n.Span)}
		case lexer.FloatLit:
			p.advance()
			return &ast.LiteralExpr{Kind: ast.LitFloat, Text: n.Text, Neg: true, Span_: spanBetween(tok.Span, n.Span)}
		case lexer.ImagLit:
			p.advance()
			return &ast.LiteralExpr{Kind: ast.LitImag, Text: n.Text, Neg: true, Span_: spanBetween(tok.Span, n.Span)}
		default:
			p.errorf("expected numeric literal after '-'")
			return &ast.LiteralExpr{Kind: ast.LitInt, Neg: true, Span_: tok.Span}
		}
	case lexer.IntLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitInt, Text: tok.Text, Span_: tok.Span}
	case lexer.ImagLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitImag, Text: tok.Text, Span_: tok.Span}
	case lexer.RuneLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitRune, Text: tok.Text, Span_: tok.Span}
	case lexer.FloatLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitFloat, Text: tok.Text, Span_: tok.Span}
	case lexer.StringLit, lexer.RawStringLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitString, Text: tok.Text, Span_: tok.Span}
	case lexer.ColorLit:
		p.advance()
		return &ast.LiteralExpr{Kind: ast.LitColor, Text: tok.Text, Span_: tok.Span}
	case lexer.KwVector2, lexer.KwVector3, lexer.KwQuaternion:
		return p.vectorV()
	default:
		p.errorf("expected literal")
		return &ast.LiteralExpr{Kind: ast.LitInt, Span_: tok.Span}
	}
}

// braceTail consumes the optional trailing `, eos` before `}` (V1 braceBody).
func (p *parser) braceTail() {
	if p.at(lexer.Comma) {
		p.advance()
		p.eos()
	}
}

func (p *parser) exprList() []ast.Expr {
	var elems []ast.Expr
	for {
		elems = append(elems, p.parseExprRetry(followCommaRCurly))
		if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
			break
		}
		p.advance()
	}
	return elems
}

func (p *parser) vectorV() ast.Expr {
	head := p.advance()
	start := head.Span
	p.expect(lexer.LBrace)
	v := &ast.VectorLitExpr{Head: head.Text}
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() { v.Elems = p.exprList() })
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	v.Span_ = spanBetween(start, end)
	return v
}

func (p *parser) listV(typ *ast.DomainType) ast.Expr {
	lb := p.expect(lexer.LBrace)
	l := &ast.ListLitExpr{Type: typ}
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() { l.Elems = p.exprList() })
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	start := lb.Span
	if typ != nil {
		start = typ.Span_
	}
	l.Span_ = spanBetween(start, end)
	return l
}

func (p *parser) mapV(typ *ast.DomainType) ast.Expr {
	lb := p.expect(lexer.LBrace)
	m := &ast.MapLitExpr{Type: typ}
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() {
			for {
				istart := p.cur().Span
				key := p.parseExprRetry(followColon)
				p.expect(lexer.Colon)
				val := p.parseExprRetry(followCommaRCurly)
				m.Items = append(m.Items, ast.MapItem{Key: key, Value: val,
					Span_: spanBetween(istart, val.Span())})
				if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
					break
				}
				p.advance()
			}
		})
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	start := lb.Span
	if typ != nil {
		start = typ.Span_
	}
	m.Span_ = spanBetween(start, end)
	return m
}

func (p *parser) atTupleLiteralTypeStart() bool {
	if !isGeneralIdent(p.cur().Kind) {
		return false
	}
	if p.peek(1).Kind == lexer.LBrace {
		return true
	}
	return p.peek(1).Kind == lexer.Dot && isGeneralIdent(p.peek(2).Kind) && p.peek(3).Kind == lexer.LBrace
}

func (p *parser) tupleV() ast.Expr {
	start := p.cur().Span
	t := &ast.TupleLitExpr{}
	if p.peek(1).Kind == lexer.Dot {
		t.Qualifier = p.qualifiedIdent()
		p.advance()
	}
	t.Name = p.qualifiedIdent()
	p.expect(lexer.LBrace)
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() {
			for {
				fstart := p.cur().Span
				fname := p.qualifiedIdent()
				p.expect(lexer.Assign)
				val := p.parseExprRetry(followCommaRCurly)
				t.Fields = append(t.Fields, ast.NamedField{Name: fname, Value: val,
					Span_: spanBetween(fstart, val.Span())})
				if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
					break
				}
				p.advance()
			}
		})
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	t.Span_ = spanBetween(start, end)
	return t
}

func (p *parser) locStrV() ast.Expr {
	start := p.expect(lexer.KwLocString).Span
	p.expect(lexer.LBrace)
	text := p.parseExprRetry(followComma)
	p.expect(lexer.Comma)
	args, _ := p.listV(nil).(*ast.ListLitExpr)
	end := p.expect(lexer.RBrace).Span
	return &ast.LocStringLitExpr{Text: text, Args: args, Span_: spanBetween(start, end)}
}

func (p *parser) braceLiteral() ast.Expr {
	if n, ok := p.specExpr(func() ast.Expr { return p.listV(nil) }); ok {
		return n
	}
	if n, ok := p.specExpr(func() ast.Expr { return p.tupleV() }); ok {
		return n
	}
	if n, ok := p.specExpr(func() ast.Expr { return p.mapV(nil) }); ok {
		return n
	}
	return p.listV(nil)
}

func (p *parser) specGenericHead(base string) bool {
	return p.specBool(func() bool {
		p.genericType(base)
		return p.at(lexer.LBrace)
	})
}

func (p *parser) atBasicLitStart() bool {
	switch p.cur().Kind {
	case lexer.NilLit, lexer.BoolLit, lexer.IntLit, lexer.ImagLit, lexer.RuneLit,
		lexer.FloatLit, lexer.StringLit, lexer.RawStringLit, lexer.ColorLit,
		lexer.KwVector2, lexer.KwVector3, lexer.KwQuaternion:
		return true
	case lexer.Minus:
		n := p.peek(1).Kind
		return n == lexer.IntLit || n == lexer.FloatLit
	}
	return false
}

func (p *parser) operand() ast.Expr {
	tok := p.cur()
	switch {
	case p.at(lexer.KwTypeof):
		start := p.advance().Span
		p.expect(lexer.LParen)
		dt := p.domainType()
		end := p.expect(lexer.RParen).Span
		return &ast.TypeofExpr{Type: dt, Span_: spanBetween(start, end)}
	case p.atAny(lexer.KwThisEntity, lexer.KwGlobalEntity):
		p.advance()
		return &ast.IdentExpr{Name: tok.Text, Span_: tok.Span}
	case p.at(lexer.KwLocString):
		return p.locStrV()
	case p.at(lexer.LBrace):
		return p.braceLiteral()
	case p.at(lexer.KwList) && p.peek(1).Kind == lexer.Lt && p.specGenericHead("List"):
		dt := p.domainType()
		return p.listV(&dt)
	case p.at(lexer.KwMap) && p.peek(1).Kind == lexer.Lt && p.specGenericHead("Map"):
		dt := p.domainType()
		return p.mapV(&dt)
	case !p.noTuplePrefix && p.atTupleLiteralTypeStart():
		return p.tupleV()
	case p.atBasicLitStart():
		return p.basicLit()
	case isGeneralIdent(tok.Kind):
		name := p.qualifiedIdent()
		return &ast.IdentExpr{Name: name, Span_: tok.Span}
	default:
		p.errorf("expected expression")
		return &ast.LiteralExpr{Kind: ast.LitNil, Text: "nil", Span_: tok.Span}
	}
}

// --- expressions (GRAMMAR §8) ---

const (
	precLogicalOr  = 1
	precLogicalAnd = 2
	precCompare    = 3
	precBitOr      = 4
	precBitXor     = 5
	precBitAnd     = 6
	precShift      = 7
	precAdd        = 8
	precMul        = 9
	precUnary      = 10
	precPostfix    = 11
	precCall       = 12
	precCast       = 13
)

func (p *parser) parseExpression(minPrec int) ast.Expr {
	left := p.parsePrefix()
	for {
		if p.at(lexer.KwAs) && precCast >= minPrec {
			p.advance()
			dt := p.domainType()
			left = &ast.CastExpr{Value: left, Type: dt,
				Span_: spanBetween(left.Span(), dt.Span_)}
			continue
		}
		if p.at(lexer.LParen) && precCall >= minPrec {
			args := p.callArguments()
			end := p.prevSpan()
			left = &ast.CallExpr{Callee: left, Args: args,
				Span_: spanBetween(left.Span(), end)}
			continue
		}
		if precPostfix >= minPrec {
			if p.at(lexer.Dot) {
				p.advance()
				name := p.qualifiedIdent()
				left = &ast.MemberExpr{Object: left, Name: name,
					Span_: spanBetween(left.Span(), p.prevSpan())}
				continue
			}
			if p.at(lexer.LBracket) {
				left = p.indexExpr(left)
				continue
			}
			if p.at(lexer.Lt) && p.peek(1).Kind != lexer.Lt {
				if args, ok := p.tryGenericPostfix(); ok {
					left = &ast.GenericPostfixExpr{Object: left, Args: args,
						Span_: spanBetween(left.Span(), p.prevSpan())}
					continue
				}
			}
		}
		op, prec, isShift := p.binaryOp()
		if prec == 0 || prec < minPrec {
			break
		}
		if isShift {
			p.advance()
			p.advance()
		} else {
			p.advance()
		}
		rhs := p.parseExpression(prec + 1)
		left = &ast.BinaryExpr{Op: op, Left: left, Right: rhs,
			Span_: spanBetween(left.Span(), rhs.Span())}
	}
	return left
}

func (p *parser) binaryOp() (ast.BinaryOp, int, bool) {
	if p.at(lexer.Lt) && p.peek(1).Kind == lexer.Lt {
		return ast.OpShl, precShift, true
	}
	if p.at(lexer.Gt) && p.peek(1).Kind == lexer.Gt {
		return ast.OpShr, precShift, true
	}
	switch p.cur().Kind {
	case lexer.OrOr:
		return ast.OpOr, precLogicalOr, false
	case lexer.AndAnd:
		return ast.OpAnd, precLogicalAnd, false
	case lexer.Eq:
		return ast.OpEq, precCompare, false
	case lexer.Neq:
		return ast.OpNeq, precCompare, false
	case lexer.Lt:
		return ast.OpLt, precCompare, false
	case lexer.Lte:
		return ast.OpLte, precCompare, false
	case lexer.Gt:
		return ast.OpGt, precCompare, false
	case lexer.Gte:
		return ast.OpGte, precCompare, false
	case lexer.Pipe:
		return ast.OpBitOr, precBitOr, false
	case lexer.Caret:
		return ast.OpBitXor, precBitXor, false
	case lexer.Amp:
		return ast.OpBitAnd, precBitAnd, false
	case lexer.Plus:
		return ast.OpAdd, precAdd, false
	case lexer.Minus:
		return ast.OpSub, precAdd, false
	case lexer.Star:
		return ast.OpMul, precMul, false
	case lexer.Slash:
		return ast.OpDiv, precMul, false
	case lexer.Percent:
		return ast.OpMod, precMul, false
	}
	return 0, 0, false
}

// tryGenericPostfix speculatively parses `< Dom (, Dom)* >` (V1).
func (p *parser) tryGenericPostfix() ([]ast.DomainType, bool) {
	if !p.genericFirst {
		return nil, false
	}
	c := p.save()
	p.advance() // '<'
	var args []ast.DomainType
	ok := true
	for {
		before := len(p.diags)
		dt := p.domainType()
		if len(p.diags) != before {
			ok = false
			break
		}
		args = append(args, dt)
		if p.at(lexer.Comma) {
			p.advance()
			continue
		}
		break
	}
	if ok && p.at(lexer.Gt) {
		p.advance()
		return args, true
	}
	p.restore(c)
	return nil, false
}

func (p *parser) callArguments() []ast.Expr {
	p.expect(lexer.LParen)
	var args []ast.Expr
	p.withTupleAllowed(func() { args = p.callArgumentList() })
	p.expect(lexer.RParen)
	return args
}

func (p *parser) callArgumentList() []ast.Expr {
	var args []ast.Expr
	if !p.at(lexer.RParen) {
		for {
			args = append(args, p.callArgument())
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
			if p.at(lexer.RParen) {
				break
			}
		}
	}
	return args
}

func (p *parser) callArgument() ast.Expr {
	if p.at(lexer.KwOut) && p.peek(1).Kind == lexer.KwVar {
		start := p.cur().Span
		p.outVar()
		name := p.qualifiedIdent()
		return &ast.OutVarArgExpr{Name: name, Span_: spanBetween(start, p.prevSpan())}
	}
	return p.parseExprRetry(followCommaRParen)
}

func (p *parser) indexExpr(object ast.Expr) ast.Expr {
	p.expect(lexer.LBracket)
	var inner ast.Expr
	p.withTupleAllowed(func() { inner = p.parseExprRetry(followRBracket) })
	end := p.expect(lexer.RBracket).Span
	return &ast.IndexExpr{Object: object, Index: inner,
		Span_: spanBetween(object.Span(), end)}
}

func (p *parser) parsePrefix() ast.Expr {
	if p.atAny(lexer.Bang, lexer.Tilde, lexer.Plus, lexer.Minus) {
		if p.at(lexer.Minus) {
			switch p.peek(1).Kind {
			case lexer.IntLit, lexer.FloatLit:
				return p.parsePrimary()
			}
		}
		opTok := p.advance()
		operand := p.parseExpression(precUnary)
		var op ast.UnaryOp
		switch opTok.Kind {
		case lexer.Bang:
			op = ast.OpNot
		case lexer.Tilde:
			op = ast.OpBitNot
		case lexer.Plus:
			op = ast.OpPos
		default:
			op = ast.OpNeg
		}
		return &ast.UnaryExpr{Op: op, Value: operand,
			Span_: spanBetween(opTok.Span, operand.Span())}
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() ast.Expr {
	if p.at(lexer.LParen) {
		if p.peek(1).Kind == lexer.KwOut {
			p.advance()
			var args []ast.Expr
			for {
				args = append(args, p.callArgument())
				if !p.at(lexer.Comma) {
					break
				}
				p.advance()
			}
			p.expect(lexer.RParen)
			if len(args) == 1 {
				return args[0]
			}
			p.errorf("parenthesized out-arg tuple is not a single expression")
			if len(args) > 0 {
				return args[0]
			}
			return &ast.LiteralExpr{Kind: ast.LitNil, Text: "nil", Span_: p.cur().Span}
		}
		lp := p.advance()
		var inner ast.Expr
		p.withTupleAllowed(func() { inner = p.parseExprRetry(followRParen) })
		rp := p.expect(lexer.RParen).Span
		return &ast.ParenExpr{Value: inner, Span_: spanBetween(lp.Span, rp)}
	}
	return p.operand()
}

// --- statements (GRAMMAR §7) ---

func (p *parser) expressionStmt() ast.Expr {
	return p.parseExprRetry(followLCurly)
}

func (p *parser) codeBlock() *ast.BlockStmt {
	start := p.expect(lexer.LBrace).Span
	b := &ast.BlockStmt{Span_: start}
	if !p.at(lexer.RBrace) {
		b.Stmts = p.statementList()
	}
	end := p.expect(lexer.RBrace).Span
	b.Span_ = spanBetween(start, end)
	return b
}

func (p *parser) statementList() []ast.Stmt {
	return p.stmtListUntil(false)
}

// stmtListUntil parses statements; in a switch clause it also stops at
// CASE/DEFAULT boundaries (GRAMMAR §7.10).
func (p *parser) stmtListUntil(inClause bool) []ast.Stmt {
	var stmts []ast.Stmt
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		if inClause && p.atAny(lexer.KwCase, lexer.KwDefault) {
			break
		}
		before := p.pos
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
		}
		stmts = append(stmts, p.statement())
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	return stmts
}

func (p *parser) statement() ast.Stmt {
	switch p.cur().Kind {
	case lexer.KwVar:
		return p.localVarStmt()
	case lexer.KwReturn:
		return p.returnStmt()
	case lexer.KwBreak:
		tok := p.advance()
		return &ast.BreakStmt{Span_: tok.Span}
	case lexer.KwContinue:
		tok := p.advance()
		return &ast.ContinueStmt{Span_: tok.Span}
	case lexer.KwIf:
		return p.ifStmt()
	case lexer.KwFor:
		return p.forStmt()
	case lexer.KwWhile:
		return p.whileStmt()
	case lexer.KwSwitch:
		return p.switchStmt()
	default:
		return p.exprStatement()
	}
}

func (p *parser) canStartExpression() bool {
	switch p.cur().Kind {
	case lexer.LParen, lexer.LBrace, lexer.KwTypeof, lexer.KwThisEntity,
		lexer.KwGlobalEntity, lexer.KwLocString, lexer.Bang, lexer.Tilde,
		lexer.Plus, lexer.Minus, lexer.NilLit, lexer.BoolLit, lexer.IntLit,
		lexer.ImagLit, lexer.RuneLit, lexer.FloatLit, lexer.StringLit,
		lexer.RawStringLit, lexer.ColorLit, lexer.KwVector2, lexer.KwVector3,
		lexer.KwQuaternion:
		return true
	}
	return isGeneralIdent(p.cur().Kind)
}

func (p *parser) returnStmt() ast.Stmt {
	tok := p.advance() // return
	r := &ast.ReturnStmt{Span_: tok.Span}
	if p.canStartExpression() {
		r.Value = p.parseExprRetry(followTerm)
		r.Span_ = spanBetween(tok.Span, r.Value.Span())
	}
	return r
}

func (p *parser) localVarStmt() ast.Stmt {
	decl := p.localVarDecl()
	return &ast.VarDeclStmt{Decl: decl, Span_: decl.Span_}
}

func (p *parser) localVarDecl() *ast.VarDecl {
	start := p.expect(lexer.KwVar).Span
	d := &ast.VarDecl{Name: p.qualifiedIdent()}
	if p.at(lexer.Assign) {
		p.advance()
		d.Init = p.assignRHS()
	} else {
		dt := p.domainType()
		d.Type = &dt
		if p.at(lexer.Assign) {
			p.advance()
			d.Init = p.assignRHS()
		}
	}
	end := start
	if d.Init != nil {
		end = d.Init.Span()
	} else if d.Type != nil {
		end = d.Type.Span_
	}
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) assignRHS() ast.Expr {
	if p.atAnonFuncStart() {
		return p.anonFuncDecl()
	}
	return p.parseExprRetry(followTerm)
}

func (p *parser) anonFuncDecl() *ast.AnonFuncExpr {
	start := p.cur().Span
	async, sig := p.anonFuncHeader()
	body := p.codeBlock()
	return &ast.AnonFuncExpr{Async: async, Sig: sig, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func assignOpFor(k lexer.Kind) (ast.AssignOp, bool) {
	switch k {
	case lexer.Assign:
		return ast.AssignOpEq, true
	case lexer.PlusEq:
		return ast.AssignOpAdd, true
	case lexer.MinusEq:
		return ast.AssignOpSub, true
	case lexer.StarEq:
		return ast.AssignOpMul, true
	case lexer.SlashEq:
		return ast.AssignOpDiv, true
	case lexer.PercentEq:
		return ast.AssignOpMod, true
	case lexer.AmpEq:
		return ast.AssignOpBitAnd, true
	case lexer.PipeEq:
		return ast.AssignOpBitOr, true
	case lexer.CaretEq:
		return ast.AssignOpBitXor, true
	case lexer.ShlEq:
		return ast.AssignOpShl, true
	case lexer.ShrEq:
		return ast.AssignOpShr, true
	}
	return 0, false
}

// exprStatement parses varSelfModify/varModify/funcPointModify/
// funcCallStatement forms (V1 exprStatement, GRAMMAR §7.3/§7.4/§7.6).
func (p *parser) exprStatement() ast.Stmt {
	kind := ast.CallPlain
	hasPrefix := false
	start := p.cur().Span
	if p.atAny(lexer.KwStart, lexer.KwWait) {
		if p.at(lexer.KwStart) {
			kind = ast.CallStart
		} else {
			kind = ast.CallWait
		}
		p.advance()
		hasPrefix = true
	}
	e := p.parseExprRetry(followStatement)
	if !hasPrefix {
		if p.atAny(lexer.PlusPlus, lexer.MinusMinus) {
			incTok := p.advance()
			return &ast.SelfModifyStmt{Target: e, Inc: incTok.Kind == lexer.PlusPlus,
				Span_: spanBetween(start, incTok.Span)}
		}
		if op, ok := assignOpFor(p.cur().Kind); ok && op != ast.AssignOpEq {
			p.advance()
			val := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Op: op, Target: e, Value: val,
				Span_: spanBetween(start, val.Span())}
		}
		if p.at(lexer.Assign) {
			p.advance()
			if p.atAnonFuncStart() {
				fn := p.anonFuncDecl()
				return &ast.FuncPointAssignStmt{Target: e, Value: fn,
					Span_: spanBetween(start, fn.Span_)}
			}
			val := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Op: ast.AssignOpEq, Target: e, Value: val,
				Span_: spanBetween(start, val.Span())}
		}
	}
	if call, ok := e.(*ast.CallExpr); ok {
		return &ast.CallStmt{Kind: kind, Callee: call.Callee, Args: call.Args,
			Span_: spanBetween(start, call.Span_)}
	}
	p.errorf("expected call, assignment, or ++/-- statement")
	if hasPrefix {
		return &ast.CallStmt{Kind: kind, Callee: e, Span_: spanBetween(start, e.Span())}
	}
	return &ast.ExprStmt{Expr: e, Span_: e.Span()}
}

func (p *parser) ifStmt() ast.Stmt {
	first := p.ifBranchStmt()
	result := first
	tail := result
	for p.at(lexer.KwElse) {
		if p.peek(1).Kind == lexer.KwIf {
			p.advance() // else
			sub := p.ifBranchStmt()
			tail.Else = sub
			tail = sub
			continue
		}
		p.advance() // else
		tail.Else = p.codeBlock()
		break
	}
	result.Span_ = spanBetween(result.Span_, p.prevSpan())
	return result
}

// ifBranchStmt retries the head with tuple prefixes disallowed when
// the block '{' was eaten as a tuple literal (V1 ifBranchStmt).
func (p *parser) ifBranchStmt() *ast.IfStmt {
	c := p.save()
	ifTok := p.expect(lexer.KwIf)
	head := p.expressionStmt()
	block := p.codeBlock()
	if p.checkpointClean(c) {
		return &ast.IfStmt{Cond: head, Then: block, Span_: spanBetween(ifTok.Span, block.Span_)}
	}
	p.restore(c)
	p.noTuplePrefix = true
	ifTok = p.expect(lexer.KwIf)
	head = p.expressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return &ast.IfStmt{Cond: head, Then: block, Span_: spanBetween(ifTok.Span, block.Span_)}
}

func (p *parser) forStmt() ast.Stmt {
	c := p.save()
	forTok := p.expect(lexer.KwFor)
	head := p.forExpressionStmt()
	block := p.codeBlock()
	if p.checkpointClean(c) {
		return finishFor(forTok, head, block)
	}
	p.restore(c)
	p.noTuplePrefix = true
	forTok = p.expect(lexer.KwFor)
	head = p.forExpressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return finishFor(forTok, head, block)
}

func finishFor(forTok lexer.Token, head *forHead, block *ast.BlockStmt) ast.Stmt {
	s := &ast.ForStmt{Paren: head.paren, Range: head.rng, Clause: head.clause, Body: block,
		Span_: spanBetween(forTok.Span, block.Span_)}
	return s
}

type forHead struct {
	paren  bool
	rng    *ast.RangeClause
	clause *ast.ForClause
}

func (p *parser) forExpressionStmt() *forHead {
	if p.at(lexer.LParen) {
		p.advance()
		h := p.forExpression()
		h.paren = true
		p.expect(lexer.RParen)
		return h
	}
	return p.forExpression()
}

func (p *parser) forExpression() *forHead {
	start := p.cur().Span
	q1 := p.qualifiedIdent()
	if p.at(lexer.Comma) {
		p.advance()
		q2 := p.qualifiedIdent()
		p.expect(lexer.KwIn)
		expr := p.parseExprRetry(followLCurlyRParen)
		return &forHead{rng: &ast.RangeClause{Key: q1, Value: q2, Expr: expr,
			Span_: spanBetween(start, expr.Span())}}
	}
	p.expect(lexer.Assign)
	e1 := p.parseExprRetry(followComma)
	p.expect(lexer.Comma)
	e2 := p.parseExprRetry(followCommaLCurly)
	cl := &ast.ForClause{Var: q1, Start: e1, End: e2}
	end := e2.Span()
	if p.at(lexer.Comma) {
		p.advance()
		cl.Step = p.parseExprRetry(followLCurlyRParen)
		end = cl.Step.Span()
	}
	cl.Span_ = spanBetween(start, end)
	return &forHead{clause: cl}
}

func (p *parser) whileStmt() ast.Stmt {
	c := p.save()
	whileTok := p.expect(lexer.KwWhile)
	head := p.expressionStmt()
	block := p.codeBlock()
	if p.checkpointClean(c) {
		return &ast.WhileStmt{Cond: head, Body: block,
			Span_: spanBetween(whileTok.Span, block.Span_)}
	}
	p.restore(c)
	p.noTuplePrefix = true
	whileTok = p.expect(lexer.KwWhile)
	head = p.expressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return &ast.WhileStmt{Cond: head, Body: block,
		Span_: spanBetween(whileTok.Span, block.Span_)}
}

func (p *parser) switchStmt() ast.Stmt {
	start := p.expect(lexer.KwSwitch).Span
	// The subject head ends at the block '{' (V1 head-retry rationale):
	// disallow a tuple-literal prefix so `switch value {` does not eat
	// the block as `value{...}`. Nested contexts re-enable tuples.
	p.noTuplePrefix = true
	subject := p.expressionStmt()
	p.noTuplePrefix = false
	p.expect(lexer.LBrace)
	s := &ast.SwitchStmt{Subject: subject}
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
			continue
		}
		cl := ast.SwitchClause{Span_: p.cur().Span}
		if p.at(lexer.KwCase) {
			p.advance()
			cl.Value = p.parseExprRetry(followColon)
		} else if p.at(lexer.KwDefault) {
			p.advance()
		} else {
			p.errorf("expected case or default")
			p.advance()
			continue
		}
		p.expect(lexer.Colon)
		cl.Body = p.stmtListUntil(true)
		s.Clauses = append(s.Clauses, cl)
	}
	end := p.expect(lexer.RBrace).Span
	s.Span_ = spanBetween(start, end)
	return s
}

// --- graph members (GRAMMAR §5) ---

func (p *parser) funcDecl() ast.Decl {
	async, name, sig, start := p.funcHeader()
	body := p.codeBlock()
	return &ast.FuncDecl{Async: async, Name: name, Sig: sig, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func (p *parser) eventListenerDecl() ast.Decl {
	start := p.expect(lexer.KwEvent).Span
	var segments []string
	segments = append(segments, p.qualifiedIdent())
	for p.at(lexer.Dot) {
		p.advance()
		segments = append(segments, p.qualifiedIdent())
	}
	params := p.eventParams()
	body := p.codeBlock()
	return &ast.EventListenerDecl{Segments: segments, Params: params, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func (p *parser) propertyDecl() ast.Decl {
	decs := p.parseDecorators()
	fd := p.fieldDecl()
	fd.Decorators = decs
	if len(decs) > 0 {
		fd.Span_ = spanBetween(decs[0].Span_, fd.Span_)
	}
	return fd
}

func (p *parser) fieldDecl() *ast.FieldDecl {
	start := p.cur().Span
	d := &ast.FieldDecl{Name: p.qualifiedIdent()}
	if p.at(lexer.Assign) {
		p.advance()
		d.Init = p.fieldValue()
	} else {
		dt := p.domainType()
		d.Type = &dt
		if p.at(lexer.Assign) {
			p.advance()
			d.Init = p.fieldValue()
		}
	}
	end := start
	if d.Init != nil {
		end = d.Init.Span()
	} else if d.Type != nil {
		end = d.Type.Span_
	}
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) fieldValue() ast.Expr {
	if n, ok := p.tryIdentLiteralValue(); ok {
		return n
	}
	return p.operand()
}

func (p *parser) tryIdentLiteralValue() (ast.Expr, bool) {
	if n, ok := p.specFollow(func() ast.Expr {
		dt := p.domainType()
		if !p.at(lexer.Dot) {
			p.errorf("expected '.' in identifier literal")
			return nil
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralExpr{Type: dt, Name: name,
			Span_: spanBetween(dt.Span_, p.prevSpan())}
	}, followFieldVal); ok {
		return n, true
	}
	return p.specFollow(func() ast.Expr {
		tr := p.typeRule()
		dt := ast.DomainType{Type: tr, Span_: tr.Span_}
		if !p.at(lexer.Dot) {
			p.errorf("expected '.' in identifier literal")
			return nil
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralExpr{Type: dt, Name: name,
			Span_: spanBetween(dt.Span_, p.prevSpan())}
	}, followFieldVal)
}
