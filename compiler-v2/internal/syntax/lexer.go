package syntax

import (
	"unicode"
	"unicode/utf8"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/source"
)

// Lexer turns a source snapshot into a token stream.
//
// It is deliberately hand-written (no generated lexer) so the supported subset
// is explicit and easy to extend one construct at a time. Unknown characters
// produce TokError tokens with a position, which lets the parser report a clear
// diagnostic instead of guessing.
type Lexer struct {
	src   source.File
	input string
	pos   int
	line  uint32
	col   uint32
}

// NewLexer creates a lexer over a read-once source snapshot.
func NewLexer(file source.File) *Lexer {
	return &Lexer{
		src:   file,
		input: string(file.Content),
		line:  1,
		col:   1,
	}
}

// Next returns the next token. It always returns TokEOF at end of input.
func (l *Lexer) Next() Token {
	l.skipSpaceAndComments()

	if l.pos >= len(l.input) {
		return l.make(TokEOF, "")
	}

	ch, size := l.peek()
	startPos := l.currentPos()

	switch {
	case isIdentStart(ch):
		return l.scanIdent()
	case unicode.IsDigit(ch):
		return l.scanInt()
	case ch == '"':
		return l.scanString()
	}

	// Punctuation / operators.
	l.advance(ch, size)
	switch ch {
	case '{':
		return Token{Kind: TokLBrace, Text: "{", Pos: startPos}
	case '}':
		return Token{Kind: TokRBrace, Text: "}", Pos: startPos}
	case '(':
		return Token{Kind: TokLParen, Text: "(", Pos: startPos}
	case ')':
		return Token{Kind: TokRParen, Text: ")", Pos: startPos}
	case '[':
		return Token{Kind: TokLBracket, Text: "[", Pos: startPos}
	case ']':
		return Token{Kind: TokRBracket, Text: "]", Pos: startPos}
	case ',':
		return Token{Kind: TokComma, Text: ",", Pos: startPos}
	case '.':
		return Token{Kind: TokDot, Text: ".", Pos: startPos}
	case ':':
		return Token{Kind: TokColon, Text: ":", Pos: startPos}
	case '+':
		return Token{Kind: TokPlus, Text: "+", Pos: startPos}
	case '-':
		return Token{Kind: TokMinus, Text: "-", Pos: startPos}
	case '*':
		return Token{Kind: TokStar, Text: "*", Pos: startPos}
	case '|':
		return Token{Kind: TokPipe, Text: "|", Pos: startPos}
	case '&':
		return Token{Kind: TokAmp, Text: "&", Pos: startPos}
	case '=':
		if l.match('=') {
			return Token{Kind: TokEqEq, Text: "==", Pos: startPos}
		}
		return Token{Kind: TokEq, Text: "=", Pos: startPos}
	case '!':
		if l.match('=') {
			return Token{Kind: TokBangEq, Text: "!=", Pos: startPos}
		}
		return Token{Kind: TokBang, Text: "!", Pos: startPos}
	case '<':
		if l.match('=') {
			return Token{Kind: TokLe, Text: "<=", Pos: startPos}
		}
		return Token{Kind: TokLt, Text: "<", Pos: startPos}
	case '>':
		if l.match('=') {
			return Token{Kind: TokGe, Text: ">=", Pos: startPos}
		}
		return Token{Kind: TokGt, Text: ">", Pos: startPos}
	default:
		return Token{Kind: TokError, Text: string(ch), Pos: startPos}
	}
}

func (l *Lexer) skipSpaceAndComments() {
	for l.pos < len(l.input) {
		ch, size := l.peek()
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.advance(ch, size)
			continue
		}
		// Line comment: // ...
		if ch == '/' && l.peekNext() == '/' {
			for l.pos < len(l.input) {
				c, s := l.peek()
				l.advance(c, s)
				if c == '\n' {
					break
				}
			}
			continue
		}
		return
	}
}

func (l *Lexer) scanIdent() Token {
	startPos := l.currentPos()
	start := l.pos
	for l.pos < len(l.input) {
		ch, size := l.peek()
		if !isIdentPart(ch) {
			break
		}
		l.advance(ch, size)
	}
	text := l.input[start:l.pos]
	if kw, ok := keywords[text]; ok {
		return Token{Kind: kw, Text: text, Pos: startPos}
	}
	return Token{Kind: TokIdent, Text: text, Pos: startPos}
}

func (l *Lexer) scanInt() Token {
	startPos := l.currentPos()
	start := l.pos
	for l.pos < len(l.input) {
		ch, size := l.peek()
		if !unicode.IsDigit(ch) {
			break
		}
		l.advance(ch, size)
	}
	kind := TokInt
	// float: digits '.' digits
	if l.pos < len(l.input) {
		ch, size := l.peek()
		if ch == '.' {
			// lookahead: only consume if next is digit (avoid member access cases)
			nextPos := l.pos + size
			if nextPos < len(l.input) {
				nr, _ := utf8.DecodeRuneInString(l.input[nextPos:])
				if unicode.IsDigit(nr) {
					l.advance(ch, size)
					kind = TokFloat
					for l.pos < len(l.input) {
						c2, s2 := l.peek()
						if !unicode.IsDigit(c2) { break }
						l.advance(c2, s2)
					}
				}
			}
		}
	}
	return Token{Kind: kind, Text: l.input[start:l.pos], Pos: startPos}
}

func (l *Lexer) scanString() Token {
	startPos := l.currentPos()
	// consume opening quote
	quote, size := l.peek()
	l.advance(quote, size)

	var out []rune
	for l.pos < len(l.input) {
		ch, sz := l.peek()
		if ch == '"' {
			l.advance(ch, sz)
			return Token{Kind: TokString, Text: string(out), Pos: startPos}
		}
		if ch == '\n' || ch == '\r' {
			// Unterminated string: fail closed at the line break.
			return Token{Kind: TokError, Text: "unterminated string", Pos: startPos}
		}
		if ch == '\\' {
			l.advance(ch, sz)
			if l.pos >= len(l.input) {
				return Token{Kind: TokError, Text: "unterminated string escape", Pos: startPos}
			}
			esc, esz := l.peek()
			l.advance(esc, esz)
			switch esc {
			case 'n':
				out = append(out, '\n')
			case 't':
				out = append(out, '\t')
			case '\\':
				out = append(out, '\\')
			case '"':
				out = append(out, '"')
			default:
				// Unknown escape: keep it explicit rather than silently changing meaning.
				out = append(out, '\\', esc)
			}
			continue
		}
		out = append(out, ch)
		l.advance(ch, sz)
	}

	return Token{Kind: TokError, Text: "unterminated string", Pos: startPos}
}

func (l *Lexer) peek() (rune, int) {
	if l.pos >= len(l.input) {
		return 0, 0
	}
	r, size := utf8.DecodeRuneInString(l.input[l.pos:])
	if r == utf8.RuneError && size == 1 {
		// Invalid UTF-8 byte: surface as a rune so we can report it.
		return rune(l.input[l.pos]), 1
	}
	return r, size
}

func (l *Lexer) peekNext() rune {
	_, size := l.peek()
	if size == 0 || l.pos+size >= len(l.input) {
		return 0
	}
	r, _ := utf8.DecodeRuneInString(l.input[l.pos+size:])
	return r
}

func (l *Lexer) advance(ch rune, size int) {
	l.pos += size
	if ch == '\n' {
		l.line++
		l.col = 1
		return
	}
	l.col++
}

func (l *Lexer) match(ch rune) bool {
	if l.pos >= len(l.input) {
		return false
	}
	r, size := l.peek()
	if r != ch {
		return false
	}
	l.advance(r, size)
	return true
}

func (l *Lexer) currentPos() diag.Pos {
	return diag.Pos{Source: l.src.ID, Line: l.line, Col: l.col}
}

func (l *Lexer) make(kind TokenKind, text string) Token {
	return Token{Kind: kind, Text: text, Pos: l.currentPos()}
}

func isIdentStart(ch rune) bool {
	return ch == '_' || unicode.IsLetter(ch)
}

func isIdentPart(ch rune) bool {
	return ch == '_' || unicode.IsLetter(ch) || unicode.IsDigit(ch)
}
