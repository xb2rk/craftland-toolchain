package lexer

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"craftland/compiler/internal/contract"
)

const (
	chNUL        = 0
	chTab        = '\t'
	chLF         = '\n'
	chCR         = '\r'
	chSpace      = ' '
	chBang       = '!'
	chQuote      = '"'
	chHash       = '#'
	chSQuote     = '\''
	chStar       = '*'
	chSlash      = '/'
	chBackslash  = '\\'
	chBacktick   = '`'
	chUnderscore = '_'
	chFormFeed   = '\f'
)

// nbsp is the UTF-8 encoding of U+00A0 NO-BREAK SPACE, a whitespace
// character per GRAMMAR §2.1 (it is not a line break).
var nbsp = []byte{0xC2, 0xA0}

// bom is the UTF-8 byte-order mark. It is skipped like whitespace so
// BOM-prefixed corpus files lex cleanly (GRAMMAR §12.11 output hygiene
// removes BOMs; inputs may carry one).
var bom = []byte{0xEF, 0xBB, 0xBF}

type Lexer struct {
	fileID contract.FileID
	path   string
	src    []byte
	i      int
	line   int
	col    int

	// nlsemi is true when the previous emitted token is EOS-capable (GRAMMAR §2.7).
	nlsemi bool

	// numErrSeen caps malformed-number diagnostics at the
	// first per file: stock's scanner aborts at the first
	// bad number (probes I4P1/I4P3 report one span although
	// later lines carry more bad spellings).
	numErrSeen bool

	toks  []Token
	diags []contract.Diagnostic
}

// Lex tokenizes src into a token stream ending with EOF. Diagnostics
// are returned for recognition errors (unterminated literals/comments,
// invalid characters); lexing always completes without panicking.
//
// buf is recycled token storage (nil typical for one-shot
// callers): when its capacity covers the expected token count
// the returned slice shares its backing array, otherwise a
// fresh array is allocated. Ownership passes to the caller,
// which may return the slice (reset to len 0) for reuse after
// consumption — token strings are independent copies, so
// retaining the array never aliases the source or other files.
func Lex(fileID contract.FileID, path string, src []byte, buf []Token) ([]Token, []contract.Diagnostic) {
	if cap(buf) < len(src)/8+64 {
		buf = make([]Token, 0, len(src)/8+64)
	}
	l := &Lexer{fileID: fileID, path: path, src: src, line: 1, col: 1, toks: buf[:0]}
	l.run()
	return l.toks, l.diags
}

func (l *Lexer) run() {
	for {
		if l.skipSpacesAndComments() {
			continue
		}
		if l.i >= len(l.src) {
			l.emitToken(EOF, l.i, l.i, l.line, l.col, "")
			return
		}
		start := l.i
		startLine, startCol := l.line, l.col
		ch := l.src[l.i]

		// Newline as EOS when in nlsemi state (normally handled in skipSpacesAndComments).
		if isLineBreak(ch) {
			l.advanceLineBreak()
			if l.nlsemi {
				l.emitEOS(start, l.i, startLine, startCol)
			}
			continue
		}

		if isIdentStart(ch) {
			l.lexIdentOrKeyword()
			continue
		}
		if isDigit(ch) || (ch == '.' && l.peekDigit(1)) {
			l.lexNumberOrDot()
			continue
		}
		switch ch {
		case chQuote:
			l.lexString(chQuote, StringLit)
		case chBacktick:
			l.lexRawString()
		case chSQuote:
			l.lexString(chSQuote, RuneLit)
		case chHash:
			l.lexColor()
		case '(':
			l.simple(LParen, 1)
		case ')':
			l.simple(RParen, 1)
		case '{':
			l.simple(LBrace, 1)
		case '}':
			l.simple(RBrace, 1)
		case '[':
			l.simple(LBracket, 1)
		case ']':
			l.simple(RBracket, 1)
		case ',':
			l.simple(Comma, 1)
		case ';':
			// Explicit semicolon: emit EOS.
			l.i++
			l.col++
			l.toks = append(l.toks, Token{Kind: EOS, Span: l.span(start, l.i, startLine, startCol), Text: ";"})
			l.nlsemi = false
		case ':':
			if l.match('=') {
				l.emitToken(Define, start, l.i+2, startLine, startCol, ":=")
				l.i += 2
				l.col += 2
			} else {
				l.simple(Colon, 1)
			}
		case '.':
			l.simple(Dot, 1)
		case '+':
			l.lexPlusMinus(Plus, PlusPlus, PlusEq)
		case '-':
			l.lexPlusMinus(Minus, MinusMinus, MinusEq)
		case '*':
			l.lexEqOp(Star, StarEq)
		case '/':
			// comments handled in skipSpacesAndComments; here it's divide.
			l.lexEqOp(Slash, SlashEq)
		case '%':
			l.lexEqOp(Percent, PercentEq)
		case '^':
			l.lexEqOp(Caret, CaretEq)
		case chBang:
			l.lexEqOp(Bang, Neq)
		case '~':
			l.simple(Tilde, 1)
		case '=':
			l.lexEqOp(Assign, Eq)
		case '<':
			l.lexAngle('<', Lt, Lte, ShlEq)
		case '>':
			l.lexAngle('>', Gt, Gte, ShrEq)
		case '&':
			l.lexAmpPipe('&', Amp, AndAnd, AmpEq)
		case '|':
			l.lexAmpPipe('|', Pipe, OrOr, PipeEq)
		default:
			r, size := utf8.DecodeRune(l.src[l.i:])
			if r == utf8.RuneError && size == 1 {
				l.errorf(start, startLine, startCol, "invalid utf-8 byte")
				l.i++
				l.col++
				continue
			}
			if isIdentStartRune(r) {
				l.lexIdentOrKeyword()
				continue
			}
			l.errorf(start, startLine, startCol, fmt.Sprintf("unexpected character %q", r))
			l.i += size
			l.col++
		}
	}
}

func (l *Lexer) skipSpacesAndComments() (emittedEOS bool) {
	for l.i < len(l.src) {
		ch := l.src[l.i]
		switch {
		case ch == chSpace || ch == chTab || ch == chFormFeed:
			l.i++
			l.col++
		case ch == nbsp[0] && l.peek(1) == nbsp[1]:
			l.i += 2
			l.col++
		case ch == bom[0] && l.peek(1) == bom[1] && l.peek(2) == bom[2]:
			l.i += 3
			l.col++
		case isLineBreak(ch):
			start := l.i
			startLine, startCol := l.line, l.col
			l.advanceLineBreak()
			if l.nlsemi {
				l.emitEOS(start, l.i, startLine, startCol)
				return true
			}
		case ch == chSlash && l.peek(1) == chSlash:
			l.skipLineComment()
		case ch == chSlash && l.peek(1) == chStar:
			l.skipBlockComment()
			// skipBlockComment may emit EOS for multiline comment in nlsemi mode.
			if len(l.toks) > 0 && l.toks[len(l.toks)-1].Kind == EOS && !l.nlsemi {
				return true
			}
		default:
			return false
		}
	}
	return false
}

func (l *Lexer) skipLineComment() {
	for l.i < len(l.src) && !isLineBreak(l.src[l.i]) {
		l.i++
		l.col++
	}
	// Do not consume newline here; outer loop will see it and may emit EOS.
}

func (l *Lexer) skipBlockComment() {
	start := l.i
	startLine, startCol := l.line, l.col
	l.i += 2
	l.col += 2
	multiline := false
	for l.i < len(l.src) {
		if l.src[l.i] == chStar && l.peek(1) == chSlash {
			l.i += 2
			l.col += 2
			if multiline && l.nlsemi {
				l.emitEOS(start, l.i, startLine, startCol)
			}
			return
		}
		if isLineBreak(l.src[l.i]) {
			multiline = true
			l.advanceLineBreak()
		} else {
			l.i++
			l.col++
		}
	}
	l.errorSpan(l.span(start, l.i, startLine, startCol), "unterminated block comment")
}

func (l *Lexer) lexIdentOrKeyword() {
	start := l.i
	startLine, startCol := l.line, l.col
	for l.i < len(l.src) {
		ch := l.src[l.i]
		if isIdentContinue(ch) {
			l.i++
			l.col++
			continue
		}
		if ch >= utf8.RuneSelf {
			r, size := utf8.DecodeRune(l.src[l.i:])
			if isIdentContinueRune(r) {
				l.i += size
				l.col++
				continue
			}
		}
		break
	}
	text := string(l.src[start:l.i])
	kind, isKw := lookupKeyword(text)
	if !isKw {
		kind = Invalid
	}
	switch kind {
	case KwTrue, KwFalse:
		l.emitToken(BoolLit, start, l.i, startLine, startCol, text)
	case KwNil:
		l.emitToken(NilLit, start, l.i, startLine, startCol, text)
	default:
		if kind != Invalid {
			l.emitToken(kind, start, l.i, startLine, startCol, text)
		} else {
			l.emitToken(Ident, start, l.i, startLine, startCol, text)
		}
	}
}

func (l *Lexer) lexNumberOrDot() {
	start := l.i
	startLine, startCol := l.line, l.col
	// leading dot float?
	if l.src[l.i] == '.' {
		if !l.peekDigit(1) {
			l.simple(Dot, 1)
			return
		}
		l.lexFloatFromDot(start, startLine, startCol)
		return
	}
	if l.src[l.i] == '0' && (l.peek(1) == 'x' || l.peek(1) == 'X' || l.peek(1) == 'b' || l.peek(1) == 'B' || l.peek(1) == 'o' || l.peek(1) == 'O') {
		l.lexPrefixedInt(start, startLine, startCol)
		return
	}
	l.scanDigits()
	isFloat := false
	// Stock accepts trailing-dot floats (5., 5.e3; probes
	// 2026-12-30): a '.' after digits always joins the
	// number (int literals have no member access here).
	if l.peek(0) == '.' {
		isFloat = true
		l.i++
		l.col++
		l.scanDigits()
	}
	if e := l.peek(0); e == 'e' || e == 'E' {
		isFloat = true
		l.i++
		l.col++
		if s := l.peek(0); s == '+' || s == '-' {
			l.i++
			l.col++
		}
		l.scanDigits()
	}
	if l.peek(0) == 'i' {
		l.i++
		l.col++
		l.validateUnderscores(start, startLine, startCol, isDigit)
		l.emitToken(ImagLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
		return
	}
	l.validateUnderscores(start, startLine, startCol, isDigit)
	if isFloat {
		l.emitToken(FloatLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
		return
	}
	l.validateLeadingZeroOctal(start, startLine, startCol)
	l.emitToken(IntLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
}

func (l *Lexer) lexPrefixedInt(start, startLine, startCol int) {
	prefix := l.peek(1)
	l.i += 2
	l.col += 2
	valid := func(b byte) bool {
		switch prefix {
		case 'b', 'B':
			return b == '0' || b == '1' || b == chUnderscore
		case 'o', 'O':
			return (b >= '0' && b <= '7') || b == chUnderscore
		case 'x', 'X':
			return isHex(b) || b == chUnderscore
		default:
			return false
		}
	}
	for l.i < len(l.src) && valid(l.src[l.i]) {
		l.i++
		l.col++
	}
	digit := isDigit
	switch prefix {
	case 'b', 'B':
		digit = func(b byte) bool { return b == '0' || b == '1' }
	case 'o', 'O':
		digit = func(b byte) bool { return b >= '0' && b <= '7' }
	case 'x', 'X':
		digit = isHex
	}
	// hex float? 0x.. . .. p..
	if (prefix == 'x' || prefix == 'X') && (l.peek(0) == '.' || l.peek(0) == 'p' || l.peek(0) == 'P') {
		if l.peek(0) == '.' {
			l.i++
			l.col++
			for l.i < len(l.src) && (isHex(l.src[l.i]) || l.src[l.i] == chUnderscore) {
				l.i++
				l.col++
			}
		}
		if l.peek(0) == 'p' || l.peek(0) == 'P' {
			l.i++
			l.col++
			if s := l.peek(0); s == '+' || s == '-' {
				l.i++
				l.col++
			}
			l.scanDigits()
		}
		if l.peek(0) == 'i' {
			l.i++
			l.col++
			l.validateUnderscores(start, startLine, startCol, digit)
			l.emitToken(ImagLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
			return
		}
		l.validateUnderscores(start, startLine, startCol, digit)
		l.emitToken(FloatLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
		return
	}
	if l.peek(0) == 'i' {
		l.i++
		l.col++
		l.validateUnderscores(start, startLine, startCol, digit)
		l.emitToken(ImagLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
		return
	}
	l.validateUnderscores(start, startLine, startCol, digit)
	l.emitToken(IntLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
}

func (l *Lexer) lexFloatFromDot(start, startLine, startCol int) {
	// starts at '.'
	l.i++
	l.col++
	l.scanDigits()
	if e := l.peek(0); e == 'e' || e == 'E' {
		l.i++
		l.col++
		if s := l.peek(0); s == '+' || s == '-' {
			l.i++
			l.col++
		}
		l.scanDigits()
	}
	if l.peek(0) == 'i' {
		l.i++
		l.col++
		l.validateUnderscores(start, startLine, startCol, isDigit)
		l.emitToken(ImagLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
		return
	}
	l.validateUnderscores(start, startLine, startCol, isDigit)
	l.emitToken(FloatLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
}

// validateUnderscores reports the first underscore in the
// just-scanned number token that is not between two digits:
// stock's number grammar accepts single underscores only
// between digits (probe I4P3: 1__000, 100_ and 0x_10 all
// reject at the first offending underscore).
func (l *Lexer) validateUnderscores(start, startLine, startCol int, digit func(byte) bool) {
	if l.numErrSeen {
		return
	}
	for off := start; off < l.i; off++ {
		if l.src[off] != chUnderscore {
			continue
		}
		if off == start || !digit(l.src[off-1]) || off+1 >= l.i || !digit(l.src[off+1]) {
			l.numberDiag(l.span(off, off+1, startLine, startCol+(off-start)), "invalid underscore in numeric literal")
			return
		}
	}
}

// validateLeadingZeroOctal reports the first 8/9 digit in a
// leading-zero integer token: stock lexes such spellings as
// legacy octal (0123 = 83, probe I4P15) and rejects 8/9 at
// the digit (probe I4P1: 08 fails at the 8). Floats never
// reach here (a '.' or exponent makes the token decimal).
func (l *Lexer) validateLeadingZeroOctal(start, startLine, startCol int) {
	if l.numErrSeen {
		return
	}
	text := l.src[start:l.i]
	if len(text) <= 1 || text[0] != '0' || !isDigit(text[1]) {
		return
	}
	for off := 1; off < len(text); off++ {
		if text[off] == '8' || text[off] == '9' {
			l.numberDiag(l.span(start+off, start+off+1, startLine, startCol+off), "invalid digit in leading-zero integer literal")
			return
		}
	}
}

func (l *Lexer) numberDiag(span contract.Span, msg string) {
	if l.numErrSeen {
		return
	}
	l.numErrSeen = true
	l.errorSpan(span, msg)
}

func (l *Lexer) scanDigits() {
	for l.i < len(l.src) {
		b := l.src[l.i]
		if (b >= '0' && b <= '9') || b == chUnderscore {
			l.i++
			l.col++
			continue
		}
		break
	}
}

// advanceRune consumes one rune, counting one column (columns count
// runes, not bytes).
func (l *Lexer) advanceRune() {
	_, size := utf8.DecodeRune(l.src[l.i:])
	if size < 1 {
		size = 1
	}
	l.i += size
	l.col++
}

func (l *Lexer) lexString(quote byte, kind Kind) {
	start := l.i
	startLine, startCol := l.line, l.col
	l.i++
	l.col++
	for l.i < len(l.src) {
		ch := l.src[l.i]
		if isLineBreak(ch) {
			// Interpreted strings may span lines (any char except an
			// unescaped quote); rune literals may not (newline fails).
			if kind == StringLit {
				l.advanceLineBreak()
				continue
			}
			l.errorSpan(l.span(start, l.i, startLine, startCol), "unterminated string literal")
			return
		}
		if ch == chBackslash {
			l.i++
			l.col++
			if l.i < len(l.src) {
				if isLineBreak(l.src[l.i]) {
					l.advanceLineBreak()
				} else {
					l.advanceRune()
				}
			}
			continue
		}
		if ch == quote {
			l.i++
			l.col++
			l.emitToken(kind, start, l.i, startLine, startCol, string(l.src[start:l.i]))
			return
		}
		l.advanceRune()
	}
	l.errorSpan(l.span(start, l.i, startLine, startCol), "unterminated string literal")
}

func (l *Lexer) lexRawString() {
	start := l.i
	startLine, startCol := l.line, l.col
	l.i++ // `
	l.col++
	for l.i < len(l.src) {
		if l.src[l.i] == chBacktick {
			l.i++
			l.col++
			l.emitToken(RawStringLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
			return
		}
		if isLineBreak(l.src[l.i]) {
			l.advanceLineBreak()
		} else {
			l.advanceRune()
		}
	}
	l.errorSpan(l.span(start, l.i, startLine, startCol), "unterminated raw string literal")
}

func (l *Lexer) lexColor() {
	start := l.i
	startLine, startCol := l.line, l.col
	l.i++ // #
	l.col++
	n := 0
	for l.i < len(l.src) && isHex(l.src[l.i]) {
		l.i++
		l.col++
		n++
	}
	if n == 0 {
		l.errorSpan(l.span(start, l.i, startLine, startCol), "invalid color literal")
		return
	}
	l.emitToken(ColorLit, start, l.i, startLine, startCol, string(l.src[start:l.i]))
}

func (l *Lexer) lexPlusMinus(one, two, eq Kind) {
	start := l.i
	startLine, startCol := l.line, l.col
	ch := l.src[l.i]
	if l.peek(1) == ch { // ++ or --
		l.emitToken(two, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	if l.peek(1) == '=' {
		l.emitToken(eq, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	l.emitToken(one, start, l.i+1, startLine, startCol, string(ch))
	l.i++
	l.col++
}

func (l *Lexer) lexEqOp(one, eq Kind) {
	start := l.i
	startLine, startCol := l.line, l.col
	if l.peek(1) == '=' {
		l.emitToken(eq, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	l.emitToken(one, start, l.i+1, startLine, startCol, string(l.src[start:l.i+1]))
	l.i++
	l.col++
}

func (l *Lexer) lexAngle(ch byte, one, eq, shiftEq Kind) {
	start := l.i
	startLine, startCol := l.line, l.col
	// <<= or >>=
	if l.peek(1) == ch && l.peek(2) == '=' {
		l.emitToken(shiftEq, start, l.i+3, startLine, startCol, string(l.src[start:l.i+3]))
		l.i += 3
		l.col += 3
		return
	}
	// <= or >=
	if l.peek(1) == '=' {
		l.emitToken(eq, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	// < or > (<< and >> are NOT single tokens; parser reassociates)
	l.emitToken(one, start, l.i+1, startLine, startCol, string(l.src[start:l.i+1]))
	l.i++
	l.col++
}

func (l *Lexer) lexAmpPipe(ch byte, one, two, eq Kind) {
	start := l.i
	startLine, startCol := l.line, l.col
	if l.peek(1) == ch {
		l.emitToken(two, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	if l.peek(1) == '=' {
		l.emitToken(eq, start, l.i+2, startLine, startCol, string(l.src[start:l.i+2]))
		l.i += 2
		l.col += 2
		return
	}
	l.emitToken(one, start, l.i+1, startLine, startCol, string(l.src[start:l.i+1]))
	l.i++
	l.col++
}

func (l *Lexer) simple(kind Kind, n int) {
	start := l.i
	startLine, startCol := l.line, l.col
	l.emitToken(kind, start, l.i+n, startLine, startCol, string(l.src[start:l.i+n]))
	l.i += n
	l.col += n
}

func (l *Lexer) emitToken(kind Kind, start, end, startLine, startCol int, text string) {
	l.toks = append(l.toks, Token{Kind: kind, Span: l.span(start, end, startLine, startCol), Text: text})
	l.nlsemi = kind.eosCapable()
}

func (l *Lexer) emitEOS(start, end, startLine, startCol int) {
	l.toks = append(l.toks, Token{Kind: EOS, Span: l.span(start, end, startLine, startCol), Text: "\n"})
	l.nlsemi = false
}

func (l *Lexer) span(start, end, startLine, startCol int) contract.Span {
	return contract.Span{File: l.fileID, Path: l.path, StartByte: start, EndByte: end, StartLine: startLine, StartCol: startCol}
}

func (l *Lexer) advanceLineBreak() {
	// GRAMMAR §2.1/§2.7: line terminators are normalized for NLSEMI/line tracking.
	// Handles LF, CRLF, and CR.
	if l.src[l.i] == chCR && l.peek(1) == chLF {
		l.i += 2
	} else {
		l.i++
	}
	l.line++
	l.col = 1
}

func (l *Lexer) peek(n int) byte {
	j := l.i + n
	if j < 0 || j >= len(l.src) {
		return chNUL
	}
	return l.src[j]
}

func (l *Lexer) peekDigit(n int) bool {
	b := l.peek(n)
	return b >= '0' && b <= '9'
}

func (l *Lexer) match(ch byte) bool { return l.peek(1) == ch }

func (l *Lexer) errorf(start, startLine, startCol int, msg string) {
	l.errorSpan(l.span(start, l.i+1, startLine, startCol), msg)
}

func (l *Lexer) errorSpan(span contract.Span, msg string) {
	l.diags = append(l.diags, contract.Diagnostic{Rule: contract.RuleFrontendLexError, Severity: contract.SeverityError, Phase: contract.PhaseFrontend, Span: span, Message: msg})
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isHex(b byte) bool   { return isDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') }

// isIdentStart is the ASCII fast path only; bytes >= utf8.RuneSelf are
// dispatched through the rune path in run() so NBSP and other symbols
// are never swallowed as identifier parts (unicode.IsLetter rule).
func isIdentStart(b byte) bool {
	return b == chUnderscore || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
func isIdentContinue(b byte) bool { return isIdentStart(b) || isDigit(b) }
func isLineBreak(b byte) bool     { return b == chLF || b == chCR }

func isIdentStartRune(r rune) bool { return r == chUnderscore || unicode.IsLetter(r) }
func isIdentContinueRune(r rune) bool {
	return r == chUnderscore || unicode.IsLetter(r) || unicode.IsDigit(r)
}
