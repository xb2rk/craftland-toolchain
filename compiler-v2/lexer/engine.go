// Package lexer is the data-driven FC lexer engine. It consumes the
// declarative grammar Spec (FCGLexer.g4) with its DEFAULT/MODE1 state machine,
// longest-first operator table and literal regexes. It is pure: no I/O, no
// cache, no environment, no goroutines, no ANTLR.
package lexer

import (
	"fmt"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/grammar"
)

// Token is one lexical unit. Channel 0 carries significant tokens; channel 1
// carries whitespace/comments; virtual EOS marks NLSEMI statement boundaries.
type Token struct {
	Kind    grammar.TokenKind
	Text    string
	Span    contract.Span
	Line    uint32
	Col     uint32
	Channel uint8
	Virtual bool
}

// Engine is an immutable lexer driven by a compiled grammar Spec.
type Engine struct {
	spec *grammar.Spec
}

// New returns a lexer engine using spec.
func New(spec *grammar.Spec) (*Engine, error) {
	if spec == nil {
		return nil, fmt.Errorf("lexer: nil grammar spec")
	}
	return &Engine{spec: spec}, nil
}

// Default returns an engine using the embedded reviewed grammar spec.
func Default() (*Engine, error) {
	s, err := grammar.Default()
	if err != nil {
		return nil, err
	}
	return New(s)
}

type state struct {
	src    []byte
	pos    int
	line   uint32
	col    uint32
	lineAt int
	mode1  bool
	file   contract.FileID
	diags  *diag.Collector
	tokens []Token
}

// Tokenize turns source bytes into tokens plus structured lexical diagnostics.
func (e *Engine) Tokenize(src []byte, file contract.FileID) ([]Token, []contract.Diagnostic) {
	st := &state{src: src, line: 1, col: 1, file: file, diags: &diag.Collector{}}
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		st.error(0, 3, "UTF-8 BOM is not allowed by the FC grammar")
		return st.tokens, st.diags.Sorted()
	}
	st.run(e.spec)
	st.tokens = append(st.tokens, Token{
		Kind: grammar.TokEOF,
		Span: contract.Span{File: file, Start: uint32(st.pos), End: uint32(st.pos)},
		Line: st.line, Col: st.col,
	})
	return st.tokens, st.diags.Sorted()
}

func (st *state) error(start, end int, msg string) {
	_ = st.diags.Add(contract.Diagnostic{
		Code: contract.DiagInvalidSyntax, Severity: contract.SeverityError,
		Phase:   contract.PhaseParse,
		Span:    contract.Span{File: st.file, Start: uint32(start), End: uint32(end)},
		Message: msg,
	})
}

func (st *state) emit(kind grammar.TokenKind, start int, text string, channel uint8, virtual bool) {
	tok := Token{
		Kind: kind, Text: text,
		Span: contract.Span{File: st.file, Start: uint32(start), End: uint32(st.pos)},
		Line: st.line, Col: uint32(start - st.lineAt + 1),
		Channel: channel, Virtual: virtual,
	}
	st.tokens = append(st.tokens, tok)
}

func (st *state) advance() byte {
	b := st.src[st.pos]
	st.pos++
	if b == '\n' {
		st.line++
		st.lineAt = st.pos
		st.col = 1
	} else {
		st.col++
	}
	return b
}

func (st *state) run(spec *grammar.Spec) {
	for st.pos < len(st.src) {
		b := st.src[st.pos]
		switch {
		case b == '\n' || b == '\r':
			if b == '\r' && st.pos+1 < len(st.src) && st.src[st.pos+1] == '\n' {
				st.advance()
			}
			st.advance()
			if st.mode1 {
				start := st.pos
				st.emit(grammar.TokEOS, start, "", 0, true) // NLSEMI (G-001/G-002)
				st.mode1 = false
			}
		case b == ' ' || b == '\t' || b == '\f':
			st.advance()
		case b == '/' && st.pos+1 < len(st.src) && st.src[st.pos+1] == '/':
			for st.pos < len(st.src) && st.src[st.pos] != '\n' {
				st.advance()
			}
		case b == '/' && st.pos+1 < len(st.src) && st.src[st.pos+1] == '*':
			start := st.pos
			st.advance()
			st.advance()
			closed := false
			for st.pos < len(st.src) {
				if st.src[st.pos] == '*' && st.pos+1 < len(st.src) && st.src[st.pos+1] == '/' {
					st.advance()
					st.advance()
					closed = true
					break
				}
				st.advance()
			}
			if !closed {
				st.error(start, st.pos, "unterminated block comment")
			} else if st.mode1 {
				// In MODE1, a block comment is an EOS (FCGLexer.g4).
				st.emit(grammar.TokEOS, start, "", 0, true)
				st.mode1 = false
			}
		default:
			st.token(spec)
		}
	}
}

func (st *state) token(spec *grammar.Spec) {
	start, b := st.pos, st.src[st.pos]
	rest := st.src[start:]

	// ANTLR longest-match across operators, punctuators and literal patterns;
	// ties go to the earlier .g4 rule (G-005, G-006).
	opLen, opKind := 0, grammar.TokUnknown
	for _, p := range spec.Operators() {
		if len(p.Text) > opLen && matchAt(rest, p.Text) {
			opLen, opKind = len(p.Text), p.Kind
		}
	}
	for _, p := range spec.Punctuators() {
		if len(p.Text) > opLen && matchAt(rest, p.Text) {
			opLen, opKind = len(p.Text), p.Kind
		}
	}
	litLen, litKind := 0, grammar.TokUnknown
	for _, lp := range spec.Literals() {
		if loc := lp.Pattern.FindIndex(rest); loc != nil && loc[0] == 0 && loc[1] > litLen {
			litLen, litKind = loc[1], lp.Kind
		}
	}
	if opLen == 0 && litLen == 0 {
		st.error(start, start+1, fmt.Sprintf("unexpected byte 0x%02x", b))
		st.advance()
		return
	}
	if opLen >= litLen {
		for range opLen {
			st.advance()
		}
		st.emit(opKind, start, string(st.src[start:st.pos]), 0, false)
		st.mode1 = spec.Mode1(opKind)
		return
	}
	for range litLen {
		st.advance()
	}
	text := string(st.src[start:st.pos])
	if kw, ok := spec.Keyword(text); ok {
		litKind = kw
	}
	st.emit(litKind, start, text, 0, false)
	st.mode1 = spec.Mode1(litKind)
}

func matchAt(src []byte, prefix string) bool {
	if len(src) < len(prefix) {
		return false
	}
	for i := 0; i < len(prefix); i++ {
		if src[i] != prefix[i] {
			return false
		}
	}
	return true
}
