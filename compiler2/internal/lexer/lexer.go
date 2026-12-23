// Package lexer tokenizes FC source into a flat token stream with
// spans. It is deliberately thin: keywords are not special tokens
// (the parser matches identifier text contextually, which is how the
// stock grammar treats most of them), and operators/punctuation are
// Symbol tokens matched by text. The one piece of lexer-level
// intelligence is number/string/color literal shapes.
package lexer

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"craftland/compiler2/internal/contract"
)

// Kind classifies tokens. Punctuation and operators are KindSymbol
// distinguished by Text; everything else has a dedicated kind.
type Kind int

const (
	EOF Kind = iota
	Ident
	IntLit
	FloatLit
	StringLit
	RawStringLit
	ColorLit
	Symbol
)

func (k Kind) String() string {
	switch k {
	case EOF:
		return "EOF"
	case Ident:
		return "Ident"
	case IntLit:
		return "IntLit"
	case FloatLit:
		return "FloatLit"
	case StringLit:
		return "StringLit"
	case RawStringLit:
		return "RawStringLit"
	case ColorLit:
		return "ColorLit"
	case Symbol:
		return "Symbol"
	}
	return "?"
}

// Token is one lexed token. Text is the exact source slice (strings
// keep their quotes/escapes; decoding happens in later stages).
type Token struct {
	Kind Kind
	Text string
	Span contract.Span
	// NLBefore reports that a newline (or a block comment/body
	// containing one) preceded this token. The stock grammar treats
	// newlines as statement terminators (EOS tokens): the parser
	// uses this flag to stop postfix continuations such as calls
	// from swallowing the next statement. Inside brackets it is
	// ignored.
	NLBefore bool
}

func isIdentStart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func isIdentPart(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isHexDigit(c byte) bool {
	return isDigit(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

var multiSymbols = []string{
	"<<=", ">>=",
	"++", "--", "+=", "-=", "*=", "/=", "%=", "|=", "&=", "^=",
	"==", "!=", "<=", ">=", "&&", "||", "<<", ">>", "::", "->",
}

// Lex tokenizes src. Diagnostics reference file (slash path) for
// handler display; scanning always makes progress and ends with an
// EOF token, even after errors.
func Lex(file, src string) ([]Token, []contract.Diagnostic) {
	l := &lexer{src: src, file: file}
	l.run()
	return l.toks, l.diags
}

type lexer struct {
	src  string
	file string
	i    int // byte offset
	line int // 1-based
	col  int // 1-based byte column in current line

	pendingNL bool // a newline was skipped since the last token
	toks      []Token
	diags     []contract.Diagnostic
}

// emit appends a token, stamping the pending-newline flag.
func (l *lexer) emit(kind Kind, text string, span contract.Span) {
	l.toks = append(l.toks, Token{Kind: kind, Text: text, Span: span, NLBefore: l.pendingNL})
	l.pendingNL = false
}

func (l *lexer) span() contract.Span { return contract.Span{Line: l.line, Col: l.col} }

func (l *lexer) errorf(at contract.Span, format string, args ...any) {
	l.diags = append(l.diags, contract.Diagnostic{
		Severity: "error",
		File:     l.file,
		Span:     at,
		Code:     "lex-error",
		Message:  fmt.Sprintf(format, args...),
	})
}

func (l *lexer) peekByte(off int) byte {
	if l.i+off >= len(l.src) {
		return 0
	}
	return l.src[l.i+off]
}

func (l *lexer) advanceByte() byte {
	if l.i >= len(l.src) {
		return 0
	}
	c := l.src[l.i]
	l.i++
	if c == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return c
}

func (l *lexer) advanceRune() rune {
	if l.i >= len(l.src) {
		return 0
	}
	r, size := utf8.DecodeRuneInString(l.src[l.i:])
	for k := 0; k < size; k++ {
		l.advanceByte()
	}
	return r
}

func (l *lexer) run() {
	l.line = 1
	l.col = 1
	for l.i < len(l.src) {
		c := l.src[l.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			if c == '\n' {
				l.pendingNL = true
			}
			l.advanceByte()
		case c == '/' && l.peekByte(1) == '/':
			l.skipLineComment()
		case c == '/' && l.peekByte(1) == '*':
			l.skipBlockComment()
		case c == '"':
			l.lexQuoted()
		case c == '`':
			l.lexRaw()
		case c == '#':
			l.lexColor()
		case isDigit(c) || (c == '.' && isDigit(l.peekByte(1))):
			l.lexNumber()
		default:
			// Identifiers may start with a non-ASCII letter; peek
			// one rune to decide without consuming ASCII symbols.
			r, _ := utf8.DecodeRuneInString(l.src[l.i:])
			if isIdentStart(r) {
				l.lexIdent()
			} else {
				l.lexSymbolOrError()
			}
		}
	}
	l.emit(EOF, "", l.span())
}

func (l *lexer) skipLineComment() {
	for l.i < len(l.src) && l.src[l.i] != '\n' {
		l.advanceByte()
	}
}

func (l *lexer) skipBlockComment() {
	start := l.span()
	l.advanceByte() // /
	l.advanceByte() // *
	for l.i < len(l.src) {
		if l.src[l.i] == '*' && l.peekByte(1) == '/' {
			l.advanceByte()
			l.advanceByte()
			return
		}
		if l.src[l.i] == '\n' {
			l.pendingNL = true
		}
		l.advanceByte()
	}
	l.errorf(start, "unterminated block comment")
}

func (l *lexer) lexIdent() {
	start := l.span()
	begin := l.i
	for l.i < len(l.src) {
		r, _ := utf8.DecodeRuneInString(l.src[l.i:])
		if !isIdentPart(r) {
			break
		}
		l.advanceRune()
	}
	l.emit(Ident, l.src[begin:l.i], start)
}

func (l *lexer) lexNumber() {
	start := l.span()
	begin := l.i
	isFloat := false
	// Hex integer.
	if l.src[l.i] == '0' && (l.peekByte(1) == 'x' || l.peekByte(1) == 'X') {
		l.advanceByte()
		l.advanceByte()
		for l.i < len(l.src) && (isHexDigit(l.src[l.i]) || l.src[l.i] == '_') {
			l.advanceByte()
		}
		l.emit(IntLit, l.src[begin:l.i], start)
		return
	}
	for l.i < len(l.src) && (isDigit(l.src[l.i]) || l.src[l.i] == '_') {
		l.advanceByte()
	}
	if l.i < len(l.src) && l.src[l.i] == '.' && isDigit(l.peekByte(1)) {
		isFloat = true
		l.advanceByte()
		for l.i < len(l.src) && (isDigit(l.src[l.i]) || l.src[l.i] == '_') {
			l.advanceByte()
		}
	}
	if l.i < len(l.src) && (l.src[l.i] == 'e' || l.src[l.i] == 'E') {
		next := l.peekByte(1)
		next2 := l.peekByte(2)
		if isDigit(next) || ((next == '+' || next == '-') && isDigit(next2)) {
			isFloat = true
			l.advanceByte()
			if l.i < len(l.src) && (l.src[l.i] == '+' || l.src[l.i] == '-') {
				l.advanceByte()
			}
			for l.i < len(l.src) && isDigit(l.src[l.i]) {
				l.advanceByte()
			}
		}
	}
	kind := IntLit
	if isFloat {
		kind = FloatLit
	}
	l.emit(kind, l.src[begin:l.i], start)
}

func (l *lexer) lexQuoted() {
	start := l.span()
	begin := l.i
	l.advanceByte() // opening quote
	for l.i < len(l.src) {
		c := l.src[l.i]
		if c == '\\' {
			l.advanceByte()
			if l.i < len(l.src) {
				l.advanceByte()
			}
			continue
		}
		if c == '"' {
			l.advanceByte()
			break
		}
		// Raw newlines are legal in FC strings (multi-line literal
		// corpus); advanceByte tracks the line for us.
		l.advanceByte()
	}
	text := l.src[begin:l.i]
	if len(text) < 2 || text[len(text)-1] != '"' {
		l.errorf(start, "unterminated string literal")
	}
	l.emit(StringLit, text, start)
}

func (l *lexer) lexRaw() {
	start := l.span()
	begin := l.i
	l.advanceByte() // backtick
	for l.i < len(l.src) {
		if l.src[l.i] == '`' {
			l.advanceByte()
			break
		}
		l.advanceByte()
	}
	text := l.src[begin:l.i]
	if len(text) < 2 || text[len(text)-1] != '`' {
		l.errorf(start, "unterminated raw string literal")
	}
	l.emit(RawStringLit, text, start)
}

func (l *lexer) lexColor() {
	start := l.span()
	if !isHexDigit(l.peekByte(1)) {
		l.errorf(start, "invalid character %q", '#')
		l.advanceByte()
		return
	}
	begin := l.i
	l.advanceByte() // #
	for l.i < len(l.src) && isHexDigit(l.src[l.i]) {
		l.advanceByte()
	}
	l.emit(ColorLit, l.src[begin:l.i], start)
}

func (l *lexer) lexSymbolOrError() {
	start := l.span()
	rest := l.src[l.i:]
	for _, sym := range multiSymbols {
		if strings.HasPrefix(rest, sym) {
			for range sym {
				l.advanceByte()
			}
			l.emit(Symbol, sym, start)
			return
		}
	}
	c := rest[0]
	if isSymbolChar(c) {
		l.advanceByte()
		l.emit(Symbol, string(c), start)
		return
	}
	r := l.advanceRune()
	l.errorf(start, "invalid character %q", r)
}

func isSymbolChar(c byte) bool {
	switch c {
	case '+', '-', '*', '/', '%', '=', '<', '>', '!', '&', '|', '^', '~', '?', ':',
		'.', ',', ';', '(', ')', '[', ']', '{', '}':
		return true
	}
	return false
}
