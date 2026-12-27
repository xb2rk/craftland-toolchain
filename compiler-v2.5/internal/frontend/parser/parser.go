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

// maxParseDepth bounds recursive-descent nesting (expressions, types,
// blocks). Real corpus files nest far shallower; the bound turns
// adversarial deep input into a diagnostic instead of stack exhaustion.
const maxParseDepth = 512

type parser struct {
	toks  []lexer.Token
	pos   int
	diags []contract.Diagnostic
	// depth counts live recursive-descent frames (parseExpression and
	// domainType entries); depthDiagged keeps the guard diagnostic
	// to one emission per file.
	depth        int
	depthDiagged bool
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

// enterDepth records one recursive-descent frame. It reports false
// (and emits one diagnostic per file) past maxParseDepth so callers
// can substitute a recovery node instead of recursing further.
func (p *parser) enterDepth() bool {
	p.depth++
	if p.depth > maxParseDepth {
		if !p.depthDiagged {
			p.depthDiagged = true
			p.errorf("maximum nesting depth exceeded")
		}
		return false
	}
	return true
}

func (p *parser) exitDepth() { p.depth-- }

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
// part-import names, GRAMMAR §3.1/§3.3; not a general identifier).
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
