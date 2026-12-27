// Package parser implements the explicit hand-written FC recursive-descent
// parser (Hướng 2, D-063).
//
// Why rule-per-function: each FCGParser.g4 rule maps to one named Go function,
// with expression precedence in one explicit Pratt table and ambiguity
// resolved by bounded follow-set retries (G-075..G-082). No CST, no generic
// table-driven engine, no ANTLR in production. Diagnostics are typed
// (contract.Diagnostic) with [G-xxx] rule identifiers, never scraped strings.
package parser

import (
	"fmt"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/grammar"
	"craftland/compiler-v2/lexer"
)

type eventHeaderData struct {
	Name   string
	Params []ast.Param
}

type signatureData struct {
	Params []ast.Param
	Result *ast.TypeRef
}

type handParser struct {
	toks          []lexer.Token
	pos           int
	file          contract.FileID
	diags         []contract.Diagnostic
	genericFirst  bool
	noTuplePrefix bool
}

func parseHand(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	e, err := lexer.Default()
	if err != nil {
		return &ast.File{}, []contract.Diagnostic{{
			Rule: contract.RuleNotSupportFeature, Severity: contract.SeverityError,
			Phase: contract.PhaseParse, Span: contract.Span{File: file}, Message: err.Error(),
		}}
	}
	toks, lexDiags := e.Tokenize(src, file)
	ch0 := toks // Tokenize returns channel-0 tokens only
	if len(ch0) == 0 || ch0[len(ch0)-1].Kind != grammar.TokEOF {
		ch0 = append(ch0, lexer.Token{Kind: grammar.TokEOF, Text: "<EOF>", Span: contract.Span{File: file}})
	}
	p := &handParser{toks: ch0, file: file, diags: append([]contract.Diagnostic(nil), lexDiags...), genericFirst: true}
	f := p.sourceFile()
	collector := &diag.Collector{}
	for _, d := range p.diags {
		_ = collector.Add(d)
	}
	return f, collector.Sorted()
}

func (p *handParser) cur() lexer.Token {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}

func (p *handParser) peek(n int) lexer.Token {
	i := p.pos + n
	if i < 0 || i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

func (p *handParser) at(k grammar.TokenKind) bool { return p.cur().Kind == k }

func (p *handParser) atAny(ks ...grammar.TokenKind) bool {
	for _, k := range ks {
		if p.cur().Kind == k {
			return true
		}
	}
	return false
}

func (p *handParser) advance() lexer.Token {
	t := p.cur()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *handParser) expect(k grammar.TokenKind, rule string) (lexer.Token, bool) {
	t := p.cur()
	if t.Kind == k {
		return p.advance(), true
	}
	p.errorAt(t, fmt.Sprintf("[%s] expected %s, got %s", rule, k, t.Kind))
	return t, false
}

func (p *handParser) errorAt(tok lexer.Token, msg string) {
	span := tok.Span
	if span.File == 0 {
		span.File = p.file
	}
	p.diags = append(p.diags, contract.Diagnostic{
		Rule: contract.RuleCompileSyntaxError, Severity: contract.SeverityError,
		Phase: contract.PhaseParse, Span: span, Message: msg,
	})
}

func (p *handParser) unsupported(tok lexer.Token, rule string) {
	p.errorAt(tok, fmt.Sprintf("[G-084] unsupported %s token %s", rule, tok.Kind))
}

// Follow sets derived from the grammar contexts that consume each expression
// (G-028, G-075..G-082).
var (
	followTerm         = boolSet(grammar.TokSEMI, grammar.TokEOS, grammar.TokEOF, grammar.TokR_CURLY)
	followCommaRParen  = boolSet(grammar.TokCOMMA, grammar.TokR_PAREN)
	followCommaRCurly  = boolSet(grammar.TokCOMMA, grammar.TokR_CURLY)
	followRParen       = boolSet(grammar.TokR_PAREN)
	followRBracket     = boolSet(grammar.TokR_BRACKET)
	followColon        = boolSet(grammar.TokCOLON)
	followComma        = boolSet(grammar.TokCOMMA)
	followLCurly       = boolSet(grammar.TokL_CURLY)
	followCommaLCurly  = boolSet(grammar.TokCOMMA, grammar.TokL_CURLY, grammar.TokR_PAREN)
	followLCurlyRParen = boolSet(grammar.TokL_CURLY, grammar.TokR_PAREN)
	followFieldValue   = boolSet(grammar.TokSEMI, grammar.TokEOS, grammar.TokEOF, grammar.TokR_CURLY, grammar.TokCOMMA)
	followStatement    = func() map[grammar.TokenKind]bool {
		m := boolSet(grammar.TokPLUS_PLUS, grammar.TokMINUS_MINUS, grammar.TokASSIGN)
		for k := range followTerm {
			m[k] = true
		}
		for k := range compoundAssignKinds {
			m[k] = true
		}
		return m
	}()
)

func boolSet(ks ...grammar.TokenKind) map[grammar.TokenKind]bool {
	m := make(map[grammar.TokenKind]bool, len(ks))
	for _, k := range ks {
		m[k] = true
	}
	return m
}

var compoundAssignKinds = map[grammar.TokenKind]bool{
	grammar.TokPLUS_ASSIGN: true, grammar.TokMINUS_ASSIGN: true,
	grammar.TokSTAR_ASSIGN: true, grammar.TokDIV_ASSIGN: true,
	grammar.TokMOD_ASSIGN: true, grammar.TokAND_ASSIGN: true,
	grammar.TokXOR_ASSIGN: true, grammar.TokOR_ASSIGN: true,
	grammar.TokRSHIFT_ASSIGN: true, grammar.TokLSHIFT_ASSIGN: true,
}

var generalIdentTypes = map[grammar.TokenKind]bool{
	grammar.TokELEMENT: true, grammar.TokFROM: true, grammar.TokTYPE: true,
	grammar.TokCOLOR: true, grammar.TokLIST: true, grammar.TokMAP: true,
	grammar.TokENTITY: true, grammar.TokIDENTIFIER: true,
}

var reservedTypeWords = map[grammar.TokenKind]bool{
	grammar.TokOBJECT: true, grammar.TokBOOL: true, grammar.TokINT: true,
	grammar.TokINT64: true, grammar.TokFLOAT: true, grammar.TokSTRING: true,
	grammar.TokVECTOR2: true, grammar.TokVECTOR3: true,
	grammar.TokQUATERNION: true, grammar.TokLOC_STRING: true,
	grammar.TokSTRUCT: true, grammar.TokEXPORT: true,
}

func (p *handParser) atGeneralIdent() bool { return generalIdentTypes[p.cur().Kind] }
func (p *handParser) atAnonFuncStart() bool {
	return p.at(grammar.TokFUNC) || (p.at(grammar.TokASYNC) && p.peek(1).Kind == grammar.TokFUNC)
}
func (p *handParser) atDomainTypeStart() bool {
	k := p.cur().Kind
	return reservedTypeWords[k] || k == grammar.TokENTITY || k == grammar.TokLIST ||
		k == grammar.TokMAP || k == grammar.TokASYNC || k == grammar.TokFUNC ||
		generalIdentTypes[k]
}

func (p *handParser) atEOS() bool {
	return p.atAny(grammar.TokSEMI, grammar.TokEOS, grammar.TokEOF)
}

// eos consumes SEMI | EOF | EOS, or matches empty before a closing bracket or
// the next member on the same line (FCGParser.g4:144 closingBracket predicate;
// follow-set recovery reports genuinely malformed statements).
func (p *handParser) eos() {
	if p.atAny(grammar.TokSEMI, grammar.TokEOS) {
		p.advance()
	}
}

// skipEOS consumes an optional terminator between same-line members.
func (p *handParser) skipEOS() { p.eos() }

func (p *handParser) withTupleAllowed(fn func()) {
	save := p.noTuplePrefix
	p.noTuplePrefix = false
	fn()
	p.noTuplePrefix = save
}

// parseExprRetry is the uniform ambiguity procedure (G-076/G-077): try the
// generic-postfix reading of '<' first (ANTLR alternative order), rewind and
// retry with the comparison reading if the parse does not land on a follow token.
func (p *handParser) parseExprRetry(follow map[grammar.TokenKind]bool) ast.Expr {
	savePos, saveErrs := p.pos, len(p.diags)
	p.genericFirst = true
	n := p.parseExpression(0)
	if len(p.diags) == saveErrs && follow[p.cur().Kind] {
		return n
	}
	p.pos, p.diags = savePos, p.diags[:saveErrs]
	p.genericFirst = false
	n = p.parseExpression(0)
	p.genericFirst = true
	return n
}

func (p *handParser) specNode(fn func() (ast.Expr, bool)) (ast.Expr, bool) {
	savePos, saveErrs := p.pos, len(p.diags)
	n, ok := fn()
	if ok && len(p.diags) == saveErrs {
		return n, true
	}
	p.pos, p.diags = savePos, p.diags[:saveErrs]
	return nil, false
}

func (p *handParser) specNodeFollow(fn func() (ast.Expr, bool), follow map[grammar.TokenKind]bool) (ast.Expr, bool) {
	savePos, saveErrs := p.pos, len(p.diags)
	n, ok := fn()
	if ok && len(p.diags) == saveErrs && follow[p.cur().Kind] {
		return n, true
	}
	p.pos, p.diags = savePos, p.diags[:saveErrs]
	return nil, false
}

func (p *handParser) specSucceeds(fn func() bool) bool {
	savePos, saveErrs := p.pos, len(p.diags)
	ok := fn() && len(p.diags) == saveErrs
	p.pos, p.diags = savePos, p.diags[:saveErrs]
	return ok
}
