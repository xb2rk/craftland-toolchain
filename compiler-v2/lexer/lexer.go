package lexer

import (
	"fmt"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
)

type lexer struct {
	src        []byte
	pos        int
	line       uint32
	col        uint32
	lineStart  int
	delimDepth int
	pendingNL  bool
	last       TokenKind
	file       contract.FileID
	diags      *diag.Collector
	tokens     []Token
}

// Lex tokenizes src and returns structured diagnostics for lexical errors.
// BOM is rejected by the FC grammar; multiline quoted strings and comments
// are accepted. NLSEMI follows the documented statement-boundary rules.
func Lex(src []byte, file contract.FileID) ([]Token, []contract.Diagnostic) {
	l := &lexer{src: src, line: 1, col: 1, file: file, diags: &diag.Collector{}}
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		l.error(0, 3, "UTF-8 BOM is not allowed by the FC grammar")
		return l.tokens, l.diags.Sorted()
	}
	l.run()
	return l.tokens, l.diags.Sorted()
}

func (l *lexer) error(start, end int, msg string) {
	_ = l.diags.Add(contract.Diagnostic{
		Code:     contract.DiagInvalidSyntax,
		Severity: contract.SeverityError,
		Phase:    contract.PhaseParse,
		Span:     contract.Span{File: l.file, Start: uint32(start), End: uint32(end)},
		Message:  msg,
	})
}

func (l *lexer) emit(kind TokenKind, start int, text string, virtual bool) {
	tok := Token{
		Kind: kind, Text: text,
		Span: contract.Span{File: l.file, Start: uint32(start), End: uint32(l.pos)},
		Line: l.line, Col: uint32(start - l.lineStart + 1), Virtual: virtual,
	}
	l.tokens = append(l.tokens, tok)
	if !virtual {
		l.last = kind
	}
}

func (l *lexer) flushNLSEMI(at int) {
	if l.pendingNL && l.delimDepth == 0 && canEndStatement(l.last) {
		start := l.pos
		tok := Token{
			Kind: TokNLSEMI,
			Span: contract.Span{File: l.file, Start: uint32(start), End: uint32(start)},
			Line: l.line, Col: uint32(start - l.lineStart + 1), Virtual: true,
		}
		l.tokens = append(l.tokens, tok)
	}
	l.pendingNL = false
}

func (l *lexer) advance() byte {
	b := l.src[l.pos]
	l.pos++
	if b == '\n' {
		l.line++
		l.lineStart = l.pos
		l.col = 1
	} else {
		l.col++
	}
	return b
}

func (l *lexer) run() {
	for l.pos < len(l.src) {
		b := l.src[l.pos]
		switch {
		case b == '\n' || b == '\r':
			if b == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.advance()
			}
			l.advance()
			l.pendingNL = true
		case b == ' ' || b == '\t' || b == '\f':
			l.advance()
		case b == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/':
			for l.pos < len(l.src) && l.src[l.pos] != '\n' {
				l.advance()
			}
		case b == '/' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '*':
			start := l.pos
			l.advance()
			l.advance()
			closed := false
			for l.pos < len(l.src) {
				if l.src[l.pos] == '*' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '/' {
					l.advance()
					l.advance()
					closed = true
					break
				}
				l.advance()
			}
			if !closed {
				l.error(start, l.pos, "unterminated block comment")
			}
		default:
			l.flushNLSEMI(l.pos)
			l.token()
		}
	}
	l.flushNLSEMI(l.pos)
	l.emit(TokEOF, l.pos, "", false)
}

func (l *lexer) token() {
	start := l.pos
	b := l.src[l.pos]
	switch {
	case isIdentStart(b):
		for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
			l.advance()
		}
		text := string(l.src[start:l.pos])
		kind, ok := keywords[text]
		if !ok {
			kind = TokIdent
		}
		l.emit(kind, start, text, false)
	case isDigit(b):
		l.number(start)
	case b == '"' || b == '`':
		l.string(start, b)
	case b == '#':
		l.color(start)
	default:
		l.punct(start)
	}
}

func (l *lexer) number(start int) {
	if l.src[l.pos] == '0' && l.pos+1 < len(l.src) && (l.src[l.pos+1] == 'x' || l.src[l.pos+1] == 'X') {
		l.advance()
		l.advance()
		for l.pos < len(l.src) && isHex(l.src[l.pos]) {
			l.advance()
		}
		l.emit(TokInt, start, string(l.src[start:l.pos]), false)
		return
	}
	for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
		l.advance()
	}
	isFloat := false
	if l.pos < len(l.src) && l.src[l.pos] == '.' && l.pos+1 < len(l.src) && isDigit(l.src[l.pos+1]) {
		isFloat = true
		l.advance()
		for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
			l.advance()
		}
	}
	if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
		isFloat = true
		l.advance()
		if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
			l.advance()
		}
		for l.pos < len(l.src) && isDigit(l.src[l.pos]) {
			l.advance()
		}
	}
	kind := TokInt
	if isFloat {
		kind = TokFloat
	}
	l.emit(kind, start, string(l.src[start:l.pos]), false)
}

func (l *lexer) string(start int, quote byte) {
	l.advance()
	var out []byte
	for l.pos < len(l.src) {
		ch := l.src[l.pos]
		if ch == quote {
			l.advance()
			l.emit(TokString, start, string(out), false)
			return
		}
		if quote == '"' && ch == '\\' {
			l.advance()
			if l.pos >= len(l.src) {
				break
			}
			esc := l.advance()
			switch esc {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case '\\', '"':
				out = append(out, esc)
			case 'u':
				out = append(out, 'u') // Unicode escapes stay literal text; semantic phase resolves.
			default:
				out = append(out, esc)
			}
			continue
		}
		out = append(out, l.advance())
	}
	l.error(start, l.pos, "unterminated string literal")
}

func (l *lexer) color(start int) {
	l.advance() // '#'
	for l.pos < len(l.src) && isHex(l.src[l.pos]) {
		l.advance()
	}
	text := string(l.src[start:l.pos])
	if len(text) != 7 && len(text) != 9 {
		l.error(start, l.pos, fmt.Sprintf("invalid Color literal %q", text))
		return
	}
	l.emit(TokColor, start, text, false)
}

func (l *lexer) punct(start int) {
	b := l.advance()
	if l.pos < len(l.src) {
		pair := string([]byte{b, l.src[l.pos]})
		switch pair {
		case "++":
			l.advance()
			l.emit(TokPlusPlus, start, pair, false)
			return
		case "--":
			l.advance()
			l.emit(TokMinusMinus, start, pair, false)
			return
		case "+=":
			l.advance()
			l.emit(TokPlusAssign, start, pair, false)
			return
		case "-=":
			l.advance()
			l.emit(TokMinusAssign, start, pair, false)
			return
		case "*=":
			l.advance()
			l.emit(TokStarAssign, start, pair, false)
			return
		case "/=":
			l.advance()
			l.emit(TokSlashAssign, start, pair, false)
			return
		case "==":
			l.advance()
			l.emit(TokEq, start, pair, false)
			return
		case "!=":
			l.advance()
			l.emit(TokNeq, start, pair, false)
			return
		case "<=":
			l.advance()
			l.emit(TokLe, start, pair, false)
			return
		case ">=":
			l.advance()
			l.emit(TokGe, start, pair, false)
			return
		case "&&":
			l.advance()
			l.emit(TokAnd, start, pair, false)
			return
		case "||":
			l.advance()
			l.emit(TokOr, start, pair, false)
			return
		case ":=":
			l.advance()
			l.emit(TokAssign, start, pair, false)
			return
		}
	}
	single := map[byte]TokenKind{
		'(': TokLParen, ')': TokRParen, '{': TokLBrace, '}': TokRBrace,
		'[': TokLBracket, ']': TokRBracket, ',': TokComma, '.': TokDot,
		':': TokColon, ';': TokSemi, '=': TokAssign, '+': TokPlus,
		'-': TokMinus, '*': TokStar, '/': TokSlash, '%': TokPercent,
		'<': TokLt, '>': TokGt, '!': TokNot, '?': TokQuestion, '@': TokAt,
	}
	kind, ok := single[b]
	if !ok {
		l.error(start, l.pos, fmt.Sprintf("unexpected byte 0x%02x", b))
		return
	}
	if b == '(' || b == '[' {
		l.delimDepth++
	} else if (b == ')' || b == ']') && l.delimDepth > 0 {
		l.delimDepth--
	}
	l.emit(kind, start, string([]byte{b}), false)
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool { return isIdentStart(b) || isDigit(b) }

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isHex(b byte) bool { return isDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') }
