// Package parser builds a typed ast.File from FC tokens. It is a
// rule-per-function recursive-descent parser driven by GRAMMAR.md:
// file forms are chosen by token lookahead, expressions use
// precedence climbing with ambiguity retries (generic-first,
// tuple-prefix head retry, speculative brace literals), and every
// failure is a typed contract.Diagnostic with a span. Pure: no IO.
package parser

import (
	"fmt"
	"sync"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/lexer"
	"craftland/compiler/internal/source"
)

// tokenBufPool recycles token slices across parses: the
// token array is the lexer's dominant allocation, and the
// parser never retains it past ParseFile (AST nodes carry
// copied strings and spans, not token references).
var tokenBufPool = sync.Pool{New: func() any { return make([]lexer.Token, 0, 1024) }}

// ParseFile lexes and parses one snapshot file, recording every
// diagnostic (lexical and syntactic) into bag. Diagnostics are
// accumulated locally during the parse — speculative reparsing must
// be able to rewind them — and flushed to bag once, at the end, so
// the Bag's structured dedupe still applies. bag may be nil. The
// returned tree is non-nil even for broken input (recovery nodes and
// synthetic tokens fill the gaps); bag.HasErrors() reports failure.
func ParseFile(file source.File, bag *contract.Bag) *ast.File {
	buf := tokenBufPool.Get().([]lexer.Token)
	toks, diags := lexer.Lex(file.ID, file.Path, file.Bytes, buf)
	defer tokenBufPool.Put(toks[:0])
	p := &parser{toks: toks, genericFirst: true}
	p.diags = append(p.diags, diags...)
	f := p.sourceFile(file)
	for _, d := range p.diags {
		bag.Add(d)
	}
	return f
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
	// comparison reading during expression retries.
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

// expectedError records an "expected X, got Y" diagnostic at
// the current token, so a bare "expected X" never leaves the
// reader guessing which token was actually found.
func (p *parser) expectedError(what string) {
	t := p.cur()
	text := t.Text
	if len(text) > 32 {
		text = text[:32] + "..."
	}
	p.diagf(t.Span, "expected %s, got %s %q", what, t.Kind, text)
}

// diagf is the single formatting funnel for parser diagnostics, so
// producers never format into a Diagnostic directly (contract law).
func (p *parser) diagf(span contract.Span, format string, args ...any) {
	p.diag(span, fmt.Sprintf(format, args...))
}

// reanchorDiagsFrom rewrites the spans of diagnostics
// recorded since index from to span. ANTLR anchors
// "no viable alternative" failures at the first token
// of the failing construct (the callee, the indexed
// object, the operator), not at the token where a
// hand parser gives up; the postfix/binary sites in
// parser_expr.go re-anchor their continuation failures
// accordingly. Single-token mismatches keep the
// offending token's span, as ANTLR's mismatched-input
// errors do.
func (p *parser) reanchorDiagsFrom(from int, span contract.Span) {
	for i := from; i < len(p.diags); i++ {
		p.diags[i].Span = span
	}
}

// isSyntheticNil reports whether e is the LitNil operand
// operand() substitutes after an expected-expression
// failure (no token consumed for a real sub-expression).
func isSyntheticNil(e ast.Expr) bool {
	lit, ok := e.(*ast.LiteralExpr)
	return ok && lit.Kind == ast.LitNil
}

// expect consumes the current token when it matches kind; otherwise it
// records a diagnostic and returns a synthetic token without consuming.
func (p *parser) expect(kind lexer.Kind) lexer.Token {
	t := p.cur()
	if t.Kind == kind {
		return p.advance()
	}
	p.diagf(t.Span, "expected %s, got %s %q", kind, t.Kind, t.Text)
	return lexer.Token{Kind: kind, Span: t.Span}
}

// eos consumes a statement terminator: ';'/EOS/EOF, or an empty match
// before a closing bracket.
func (p *parser) eos() bool {
	if p.atAny(lexer.Semi, lexer.EOS, lexer.EOF) {
		p.advance()
		return true
	}
	if p.at(lexer.RBrace) || p.at(lexer.RParen) {
		return true
	}
	p.expectedError("end of statement")
	return false
}

// isConstructStarter reports whether k can open a statement or a
// declaration. Recovery stops before such tokens (see syncToBoundary).
func isConstructStarter(k lexer.Kind) bool {
	switch k {
	case lexer.KwVar, lexer.KwReturn, lexer.KwBreak, lexer.KwContinue,
		lexer.KwIf, lexer.KwFor, lexer.KwWhile, lexer.KwSwitch,
		lexer.KwFunc, lexer.KwAsync, lexer.KwEvent, lexer.KwImport,
		lexer.KwDefine, lexer.KwAlias, lexer.KwEnum, lexer.KwTuple,
		lexer.KwComponent, lexer.KwAbstract, lexer.KwPartial,
		lexer.KwDeclare, lexer.KwStatic, lexer.KwExport:
		return true
	}
	return false
}

// syncToBoundary is statement/decl-level recovery: after a broken
// construct the list loops call it to skip the remainder of the
// construct instead of cascading one diagnostic per stray token.
// It stops (consuming the terminator when present) at a statement
// terminator, a switch clause head, a closing brace, or EOF, and
// skips balanced bracket groups so braces inside the broken
// construct do not end the enclosing block early.
func (p *parser) syncToBoundary() {
	depth := 0
	for {
		k := p.cur().Kind
		if depth == 0 {
			switch k {
			case lexer.EOF, lexer.RBrace, lexer.KwCase, lexer.KwDefault:
				return
			case lexer.Semi, lexer.EOS:
				p.advance()
				return
			}
			// Stop before the next construct: list loops call sync
			// after any construct that recorded diagnostics, including
			// ones whose inner recovery already resynced (a function
			// whose body recovered must not eat the following decl).
			if isConstructStarter(k) {
				return
			}
		}
		switch k {
		case lexer.LBrace, lexer.LParen, lexer.LBracket:
			depth++
		case lexer.RBrace, lexer.RParen, lexer.RBracket:
			if depth == 0 {
				if k == lexer.RBrace {
					return
				}
				// Stray closer with nothing open: skip it.
			} else {
				depth--
			}
		}
		if p.at(lexer.EOF) {
			return
		}
		p.advance()
	}
}

// listLoop drives a parser list loop: stop is checked
// before each item; item parses and appends one element and
// reports whether the list continues (false ends the loop
// immediately, with no guard — used when a scan determines
// the list is over). After each item the recovery guard
// runs: when recoverDiags is set, diagnostics recorded by
// the item resync to the next boundary, and an item that
// consumed nothing advances one token so the loop always
// progresses.
func (p *parser) listLoop(stop func() bool, recoverDiags bool, item func() bool) {
	for !stop() {
		before := p.pos
		diagsBefore := len(p.diags)
		if !item() {
			break
		}
		if recoverDiags && len(p.diags) > diagsBefore {
			p.syncToBoundary()
		}
		if p.pos == before {
			p.advance()
		}
	}
}

// --- follow sets (typed) ---

var (
	followTerm         = makeKindSet(lexer.Semi, lexer.EOS, lexer.EOF, lexer.RBrace)
	followCommaRParen  = makeKindSet(lexer.Comma, lexer.RParen)
	followCommaRCurly  = makeKindSet(lexer.Comma, lexer.RBrace)
	followRParen       = makeKindSet(lexer.RParen)
	followRBracket     = makeKindSet(lexer.RBracket)
	followColon        = makeKindSet(lexer.Colon)
	followComma        = makeKindSet(lexer.Comma)
	followLCurly       = makeKindSet(lexer.LBrace)
	followCommaLCurly  = makeKindSet(lexer.Comma, lexer.LBrace, lexer.RParen)
	followLCurlyRParen = makeKindSet(lexer.LBrace, lexer.RParen)
	followFieldVal     = makeKindSet(lexer.Semi, lexer.EOS, lexer.EOF, lexer.RBrace, lexer.Comma)
)

// kindSet is a follow set as a bitset over lexer.Kind (values are
// dense iota < 256). A fixed array keeps speculative follow checks
// allocation-free; a map would allocate per set and hash per lookup
// on the hottest parser path.
type kindSet [256]bool

func makeKindSet(ks ...lexer.Kind) kindSet {
	var s kindSet
	for _, k := range ks {
		s[k] = true
	}
	return s
}

var followStatement = func() kindSet {
	m := makeKindSet(lexer.PlusPlus, lexer.MinusMinus, lexer.Assign)
	for k := range followTerm {
		if followTerm[k] {
			m[lexer.Kind(k)] = true
		}
	}
	for k := range compoundAssignKinds {
		if compoundAssignKinds[k] {
			m[lexer.Kind(k)] = true
		}
	}
	return m
}()

var compoundAssignKinds = makeKindSet(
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
	p.expectedError("identifier")
	return ""
}

// plainIdent consumes exactly one IDENTIFIER token (graph names and
// part-import names, GRAMMAR §3.1/§3.3; not a general identifier).
func (p *parser) plainIdent() string {
	if p.at(lexer.Ident) {
		return p.advance().Text
	}
	p.expectedError("identifier")
	return ""
}

func spanBetween(first, last contract.Span) contract.Span {
	first.EndByte = last.EndByte
	return first
}

// --- speculation helpers ---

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

func (p *parser) specFollow(fn func() ast.Expr, follow kindSet) (ast.Expr, bool) {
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
// with the comparison reading.
func (p *parser) parseExprRetry(follow kindSet) ast.Expr {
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
// optional STATIC, then checks for GRAPH.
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
	if !p.at(lexer.EOF) && len(f.HeaderDecls) > 0 {
		// Graph-shaped content after header decls (a graph
		// file misclassified as header because a header
		// decl precedes the graph): stock anchors the
		// plain syntax error at the first header decl —
		// its decorator name when decorated — not at the
		// graph keyword (probes I4P14/I4P23).
		p.diag(firstDeclAnchor(f.HeaderDecls[0]), "expected end of file after header declarations")
		for !p.at(lexer.EOF) {
			p.advance()
		}
		return
	}
	p.expect(lexer.EOF)
}

// firstDeclAnchor returns the anchor span of a decl's
// first token: its first decorator's name span when
// decorated, else the decl span start.
func firstDeclAnchor(d ast.Decl) contract.Span {
	var decs []ast.Decorator
	switch h := d.(type) {
	case *ast.FuncDecl:
		decs = h.Decorators
	case *ast.FuncHeaderDecl:
		decs = h.Decorators
	case *ast.GraphDecl:
		decs = h.Decorators
	case *ast.ComponentDecl:
		decs = h.Decorators
	case *ast.TupleDecl:
		decs = h.Decorators
	case *ast.EnumDecl:
		decs = h.Decorators
	case *ast.DefineTypeDecl:
		decs = h.Decorators
	case *ast.AliasDecl:
		decs = h.Decorators
	case *ast.EventHeaderDecl:
		decs = h.Decorators
	case *ast.DeclareGraphDecl:
		decs = h.Decorators
	case *ast.FieldDecl:
		decs = h.Decorators
	}
	if len(decs) > 0 && decs[0].NameSpan.StartLine > 0 {
		return decs[0].NameSpan
	}
	return d.Span()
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
	p.expectedError("string literal")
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
