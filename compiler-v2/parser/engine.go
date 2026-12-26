package parser

import (
	"fmt"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/grammar"
	"craftland/compiler-v2/lexer"
)

// Engine is the immutable, spec-driven parser. Adding a grammar construct
// means adding data to fc.grammar.json + a builder in this package, never
// editing a scattered chain of guessed lookaheads.
type Engine struct {
	spec *grammar.Spec
	lex  *lexer.Engine
}

// New returns a parser engine over spec.
func New(spec *grammar.Spec) (*Engine, error) {
	if spec == nil {
		return nil, fmt.Errorf("parser: nil grammar spec")
	}
	lex, err := lexer.New(spec)
	if err != nil {
		return nil, err
	}
	return &Engine{spec: spec, lex: lex}, nil
}

// Default returns an engine over the embedded reviewed grammar spec.
func Default() (*Engine, error) {
	s, err := grammar.Default()
	if err != nil {
		return nil, err
	}
	return New(s)
}

// Parse parses src with the embedded reviewed grammar spec.
func Parse(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	e, err := Default()
	if err != nil {
		return &ast.File{}, []contract.Diagnostic{{
			Code: contract.DiagUnsupportedFeature, Severity: contract.SeverityError,
			Phase: contract.PhaseParse, Span: contract.Span{File: file}, Message: err.Error(),
		}}
	}
	return e.Parse(src, file)
}

type state struct {
	toks           []lexer.Token
	pos            int
	spec           *grammar.Spec
	file           contract.FileID
	diags          *diag.Collector
	allowComposite bool // G-077: false in if/while/for condition expressions
}

// Parse parses src into a typed AST and structured diagnostics.
func (e *Engine) Parse(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	toks, lexDiags := e.lex.Tokenize(src, file)
	collector := &diag.Collector{}
	for _, d := range lexDiags {
		_ = collector.Add(d)
	}
	f := &ast.File{}
	if len(lexDiags) > 0 {
		return f, collector.Sorted()
	}
	st := &state{toks: toks, spec: e.spec, file: file, diags: collector, allowComposite: true}
	f.Decls = st.parseFile()
	return f, collector.Sorted()
}

func (st *state) cur() lexer.Token {
	if st.pos >= len(st.toks) {
		return lexer.Token{Kind: grammar.TokEOF}
	}
	return st.toks[st.pos]
}

func (st *state) peek(n int) lexer.Token {
	i := st.pos + n
	if i < 0 || i >= len(st.toks) {
		return lexer.Token{Kind: grammar.TokEOF}
	}
	return st.toks[i]
}

func (st *state) advance() lexer.Token {
	t := st.cur()
	if st.pos < len(st.toks) {
		st.pos++
	}
	return t
}

func (st *state) match(kind grammar.TokenKind) bool {
	if st.cur().Kind == kind {
		st.advance()
		return true
	}
	return false
}

func (st *state) expect(kind grammar.TokenKind) (lexer.Token, bool) {
	t := st.cur()
	if t.Kind != kind {
		st.errorAt(t, contract.DiagInvalidSyntax, fmt.Sprintf("[G-xxx] expected %s, got %s", kind, t.Kind))
		return t, false
	}
	return st.advance(), true
}

func (st *state) errorAt(tok lexer.Token, code contract.DiagCode, msg string) {
	span := tok.Span
	if span.File == 0 {
		span.File = st.file
	}
	_ = st.diags.Add(contract.Diagnostic{
		Code: code, Severity: contract.SeverityError, Phase: contract.PhaseParse,
		Span: span, Message: msg,
	})
}

func (st *state) skipEOS() {
	for st.cur().Kind == grammar.TokEOS || st.cur().Kind == grammar.TokSEMI {
		st.advance()
	}
}

func (st *state) isNameToken(k grammar.TokenKind) bool {
	return k == grammar.TokIDENTIFIER || st.spec.IsGeneralType(k)
}

func (st *state) atEOS() bool {
	switch st.cur().Kind {
	case grammar.TokEOF, grammar.TokEOS, grammar.TokSEMI, grammar.TokR_CURLY:
		return true
	default:
		return false
	}
}

// recoverToFollow consumes tokens until a follow-set member (G-028).
func (st *state) recoverToFollow(follow map[grammar.TokenKind]bool) {
	for !st.atEOS() && !follow[st.cur().Kind] && st.cur().Kind != grammar.TokEOF {
		st.advance()
	}
	st.skipEOS()
}

var topLevelFollow = map[grammar.TokenKind]bool{
	grammar.TokIMPORT: true, grammar.TokDEFINE: true, grammar.TokALIAS: true,
	grammar.TokENUM: true, grammar.TokTUPLE: true, grammar.TokCOMPONENT: true,
	grammar.TokFUNC: true, grammar.TokEVENT: true, grammar.TokDECLARE: true,
	grammar.TokGRAPH: true, grammar.TokL_BRACKET: true,
}

func (st *state) parseFile() []ast.Decl {
	var decls []ast.Decl
	for {
		st.skipEOS()
		if st.cur().Kind == grammar.TokEOF {
			break
		}
		before := st.pos
		attrs := st.parseDecorators()
		// Declaration modifiers (static / abstract / partial) precede the
		// declaration keyword (G-020, G-023).
		for st.cur().Kind == grammar.TokSTATIC || st.cur().Kind == grammar.TokABSTRACT ||
			st.cur().Kind == grammar.TokPARTIAL || st.cur().Kind == grammar.TokASYNC {
			st.advance()
		}
		if builder, ok := topLevelBuilders[st.cur().Kind]; ok {
			if d := builder(st, attrs); d != nil {
				decls = append(decls, d)
			}
		} else {
			st.errorAt(st.cur(), contract.DiagUnsupportedFeature,
				fmt.Sprintf("[G-084] unsupported top-level token %s", st.cur().Kind))
			st.recoverToFollow(topLevelFollow)
		}
		if st.pos == before {
			st.advance() // guarantee forward progress
		}
	}
	return decls
}

// topLevelBuilders is the declarative dispatch table for declaration families.
var topLevelBuilders map[grammar.TokenKind]func(*state, []string) ast.Decl

func init() {
	topLevelBuilders = map[grammar.TokenKind]func(*state, []string) ast.Decl{
		grammar.TokIMPORT:    (*state).parseImport,
		grammar.TokDEFINE:    (*state).parseDefine,
		grammar.TokALIAS:     (*state).parseAlias,
		grammar.TokENUM:      (*state).parseEnum,
		grammar.TokTUPLE:     (*state).parseTuple,
		grammar.TokCOMPONENT: (*state).parseComponent,
		grammar.TokFUNC:      (*state).parseFunc,
		grammar.TokEVENT:     (*state).parseEvent,
		grammar.TokDECLARE:   (*state).parseDeclareGraph,
		grammar.TokGRAPH:     (*state).parseGraph,
	}
}

func spanFrom(first, last lexer.Token) contract.Span {
	return spanSpan(first.Span, last.Span)
}

func spanSpan(first, last contract.Span) contract.Span {
	return contract.Span{File: first.File, Start: first.Start, End: last.End}
}
