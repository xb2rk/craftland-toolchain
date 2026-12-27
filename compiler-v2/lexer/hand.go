// Package lexer implements the hand-written FC lexer (Hướng 2, D-063).
//
// Why hand-written: FCGLexer.g4 has two lexical modes (DEFAULT / MODE1 with
// NLSEMI), longest-match operator and literal families, and tie-breaks that
// cannot be expressed by a generic regex table without drifting from stock.
// One function per lexical family keeps every rule readable and testable.
// Token kinds mirror FCGLexer.g4 rule order (grammar/tokens.go); no ANTLR,
// no I/O, no environment, no goroutines.
package lexer

import (
	"unicode"
	"unicode/utf8"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/grammar"
)

// Token is one lexical unit. Channel 0 carries significant tokens; channel 1
// carries whitespace/comments and the empty OTHER fallback. TokEOS is emitted
// on channel 0 by MODE1 to mark NLSEMI statement boundaries.
type Token struct {
	Kind    grammar.TokenKind
	Text    string
	Span    contract.Span
	Line    uint32
	Col     uint32
	Channel uint8
	Virtual bool
}

// Engine is the immutable hand lexer. It is retained as a type so callers do
// not couple to the internal scanning state; constructing it is allocation-free.
type Engine struct{}

// New returns the hand lexer engine over the reviewed FC token vocabulary.
func New() (*Engine, error) { return &Engine{}, nil }

// Default returns the hand lexer using the reviewed FC token vocabulary.
func Default() (*Engine, error) { return &Engine{}, nil }

// Tokenize scans src into a full token stream (including hidden-channel tokens
// and a final TokEOF) plus structured lexical diagnostics for skipped bytes.
func (e *Engine) Tokenize(src []byte, file contract.FileID) ([]Token, []contract.Diagnostic) {
	if len(src) >= 3 && src[0] == 0xEF && src[1] == 0xBB && src[2] == 0xBF {
		span := contract.Span{File: file, Start: 0, End: 3}
		return []Token{{Kind: grammar.TokEOF, Span: span}}, []contract.Diagnostic{{
			Rule: contract.RuleCompileSyntaxError, Severity: contract.SeverityError,
			Phase: contract.PhaseParse, Span: span,
			Message: "UTF-8 BOM is not allowed by the FC grammar",
		}}
	}
	full, errs := tokenizeHand(string(src), file)
	// Filter channel 1 in place to avoid a second token slice allocation.
	toks := full[:0]
	for _, tok := range full {
		if tok.Channel == 0 {
			toks = append(toks, tok)
		}
	}
	collector := &diag.Collector{}
	for _, e := range errs {
		_ = collector.Add(contract.Diagnostic{
			Rule: contract.RuleCompileSyntaxError, Severity: contract.SeverityError,
			Phase: contract.PhaseParse, Span: e.span,
			Message: "lexer recognition error",
		})
	}
	return toks, collector.Sorted()
}

type lexError struct {
	span contract.Span
}

type handLexer struct {
	src   string
	pos   int
	line  uint32
	col   uint32
	mode1 bool
	file  contract.FileID
	errs  []lexError
}

type keywordDef struct {
	word  string
	typ   grammar.TokenKind
	mode1 bool
}

// keywords is the single source of truth for keyword recognition (G-003).
// mode1 marks tokens that switch the lexer into NLSEMI mode.
var keywords = []keywordDef{
	{"define", grammar.TokDEFINE, false},
	{"alias", grammar.TokALIAS, false},
	{"enum", grammar.TokENUM, false},
	{"tuple", grammar.TokTUPLE, false},
	{"abstract", grammar.TokABSTRACT, false},
	{"component", grammar.TokCOMPONENT, false},
	{"struct", grammar.TokSTRUCT, false},
	{"export", grammar.TokEXPORT, false},
	{"partial", grammar.TokPARTIAL, false},
	{"readonly", grammar.TokREADONLY, false},
	{"accept", grammar.TokACCEPT, false},
	{"bridging", grammar.TokBRIDGING, false},
	{"combine", grammar.TokCOMBINE, false},
	{"declare", grammar.TokDECLARE, false},
	{"element", grammar.TokELEMENT, false},
	{"import", grammar.TokIMPORT, false},
	{"from", grammar.TokFROM, false},
	{"static", grammar.TokSTATIC, false},
	{"graph", grammar.TokGRAPH, false},
	{"bind", grammar.TokBIND, false},
	{"event", grammar.TokEVENT, false},
	{"func", grammar.TokFUNC, false},
	{"start", grammar.TokSTART, false},
	{"wait", grammar.TokWAIT, false},
	{"async", grammar.TokASYNC, false},
	{"if", grammar.TokIF, false},
	{"else", grammar.TokELSE, false},
	{"for", grammar.TokFOR, false},
	{"in", grammar.TokIN, false},
	{"while", grammar.TokWHILE, false},
	{"break", grammar.TokBREAK, true},
	{"continue", grammar.TokCONTINUE, true},
	{"return", grammar.TokRETURN, true},
	{"switch", grammar.TokSWITCH, false},
	{"case", grammar.TokCASE, false},
	{"var", grammar.TokVAR, false},
	{"as", grammar.TokAS, false},
	{"thisEntity", grammar.TokTHISENTITY, true},
	{"globalEntity", grammar.TokGLOBALENTITY, true},
	{"out", grammar.TokOUT, false},
	{"typeof", grammar.TokTYPEOF, false},
	{"object", grammar.TokOBJECT, true},
	{"Type", grammar.TokTYPE, true},
	{"bool", grammar.TokBOOL, true},
	{"int", grammar.TokINT, true},
	{"int64", grammar.TokINT64, true},
	{"float", grammar.TokFLOAT, true},
	{"string", grammar.TokSTRING, true},
	{"Color", grammar.TokCOLOR, true},
	{"Vector2", grammar.TokVECTOR2, true},
	{"Vector3", grammar.TokVECTOR3, true},
	{"Quaternion", grammar.TokQUATERNION, true},
	{"List", grammar.TokLIST, true},
	{"Map", grammar.TokMAP, true},
	{"LocString", grammar.TokLOC_STRING, true},
	{"entity", grammar.TokENTITY, true},
	{"true", grammar.TokTRUE, true},
	{"false", grammar.TokFALSE, true},
	{"nil", grammar.TokNIL_LIT, true},
}

var keywordByWord = func() map[string]keywordDef {
	m := make(map[string]keywordDef, len(keywords))
	for _, k := range keywords {
		m[k.word] = k
	}
	return m
}()

// punctDef is one longest-match operator/punctuation entry in DEFAULT mode.
type punctDef struct {
	text  string
	typ   grammar.TokenKind
	mode1 bool
}

var puncts = []punctDef{
	{">>=", grammar.TokRSHIFT_ASSIGN, false},
	{"<<=", grammar.TokLSHIFT_ASSIGN, false},
	{"++", grammar.TokPLUS_PLUS, true},
	{"--", grammar.TokMINUS_MINUS, true},
	{":=", grammar.TokDECLARE_ASSIGN, false},
	{"||", grammar.TokLOGICAL_OR, false},
	{"&&", grammar.TokLOGICAL_AND, false},
	{"==", grammar.TokEQUALS, false},
	{"!=", grammar.TokNOT_EQUALS, false},
	{"<=", grammar.TokLESS_OR_EQUALS, false},
	{">=", grammar.TokGREATER_OR_EQUALS, false},
	{"+=", grammar.TokPLUS_ASSIGN, false},
	{"-=", grammar.TokMINUS_ASSIGN, false},
	{"*=", grammar.TokSTAR_ASSIGN, false},
	{"/=", grammar.TokDIV_ASSIGN, false},
	{"%=", grammar.TokMOD_ASSIGN, false},
	{"&=", grammar.TokAND_ASSIGN, false},
	{"^=", grammar.TokXOR_ASSIGN, false},
	{"|=", grammar.TokOR_ASSIGN, false},
	{"(", grammar.TokL_PAREN, false},
	{")", grammar.TokR_PAREN, true},
	{"{", grammar.TokL_CURLY, false},
	{"}", grammar.TokR_CURLY, true},
	{"[", grammar.TokL_BRACKET, false},
	{"]", grammar.TokR_BRACKET, true},
	{",", grammar.TokCOMMA, false},
	{";", grammar.TokSEMI, false},
	{":", grammar.TokCOLON, false},
	{".", grammar.TokDOT, false},
	{"#", grammar.TokHASHTAG, true},
	{">", grammar.TokGREATER, true},
	{"<", grammar.TokLESS, false},
	{"=", grammar.TokASSIGN, false},
	{"|", grammar.TokOR, false},
	{"/", grammar.TokDIV, false},
	{"%", grammar.TokMOD, false},
	{"&", grammar.TokAND, false},
	{"^", grammar.TokXOR, false},
	{"!", grammar.TokEXCLAMATION, false},
	{"~", grammar.TokBIT_NOT, false},
	{"+", grammar.TokPLUS, false},
	{"-", grammar.TokMINUS, false},
	{"*", grammar.TokSTAR, false},
}

// mode1After is the exact set of tokens that enable NLSEMI (G-001).
func mode1After(k grammar.TokenKind) bool {
	switch k {
	case grammar.TokBREAK, grammar.TokCONTINUE, grammar.TokRETURN,
		grammar.TokTHISENTITY, grammar.TokGLOBALENTITY, grammar.TokOBJECT,
		grammar.TokTYPE, grammar.TokBOOL, grammar.TokINT, grammar.TokINT64,
		grammar.TokFLOAT, grammar.TokSTRING, grammar.TokCOLOR,
		grammar.TokVECTOR2, grammar.TokVECTOR3, grammar.TokQUATERNION,
		grammar.TokLIST, grammar.TokMAP, grammar.TokLOC_STRING,
		grammar.TokENTITY, grammar.TokTRUE, grammar.TokFALSE, grammar.TokNIL_LIT,
		grammar.TokIDENTIFIER, grammar.TokR_PAREN, grammar.TokR_CURLY,
		grammar.TokR_BRACKET, grammar.TokPLUS_PLUS, grammar.TokMINUS_MINUS,
		grammar.TokHASHTAG, grammar.TokGREATER, grammar.TokDECIMAL_LIT,
		grammar.TokBINARY_LIT, grammar.TokOCTAL_LIT, grammar.TokHEX_LIT,
		grammar.TokCOLOR_HEX_LIT, grammar.TokFLOAT_LIT,
		grammar.TokDECIMAL_FLOAT_LIT, grammar.TokHEX_FLOAT_LIT,
		grammar.TokIMAGINARY_LIT, grammar.TokRUNE_LIT,
		grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT:
		return true
	}
	return false
}

func tokenizeHand(src string, file contract.FileID) ([]Token, []lexError) {
	l := &handLexer{src: src, line: 1, file: file}
	// Channel 1 tokens affect MODE1 state but are never consumed by the parser;
	// filtering during scan avoids storing/growing a second token stream.
	toks := make([]Token, 0, len(src)/8)
	for l.pos < len(src) {
		startPos := l.pos
		tok, n := l.next()
		if n < 0 {
			_, size := runeAt(src, l.pos)
			if size < 1 {
				size = 1
			}
			if max := len(src) - l.pos; size > max {
				size = max
			}
			l.errs = append(l.errs, lexError{span: l.span(l.pos, l.pos+size)})
			l.advance(size)
			continue
		}
		if tok.Kind == grammar.TokEOF {
			break
		}
		l.advance(n)
		if tok.Channel == 0 {
			tok.Span = l.span(startPos, l.pos)
			toks = append(toks, tok)
		}
		if mode1After(tok.Kind) {
			l.mode1 = true
		}
		if tok.Kind == grammar.TokEOS || tok.Kind == grammar.TokOTHER {
			l.mode1 = false
		}
	}
	end := uint32(l.pos)
	toks = append(toks, Token{
		Kind: grammar.TokEOF, Text: "<EOF>",
		Span: contract.Span{File: file, Start: end, End: end},
		Line: l.line, Col: l.col + 1,
	})
	return toks, l.errs
}

func (l *handLexer) span(start, end int) contract.Span {
	return contract.Span{File: l.file, Start: uint32(start), End: uint32(end)}
}

func (l *handLexer) advance(n int) {
	for _, c := range l.src[l.pos : l.pos+n] {
		// Line counting is '\n'-only by V1/ANTLR parity: a lone '\r' is
		// newline-classified whitespace but does not advance the line.
		if c == '\n' {
			l.line++
			l.col = 0
		} else {
			l.col++
		}
	}
	l.pos += n
}

func (l *handLexer) make(kind grammar.TokenKind, text string, start int, ch uint8) Token {
	return Token{
		Kind: kind, Text: text,
		Span: l.span(start, l.pos),
		Line: l.line, Col: l.col + 1, Channel: ch,
	}
}

// next returns the next token and its byte length, or n<0 on recognition error.
func (l *handLexer) next() (Token, int) {
	if l.mode1 {
		return l.nextMode1()
	}
	return l.nextDefault()
}

func (l *handLexer) nextDefault() (Token, int) {
	start := l.pos
	s := l.src[start:]
	c := s[0]
	switch {
	case isSpaceByte(c):
		n := spaceRunLen(s)
		return l.make(grammar.TokWS, s[:n], start, 1), n
	case isNewlineByte(c):
		n := newlineRunLen(s)
		return l.make(grammar.TokTERMINATOR, s[:n], start, 1), n
	case c == '/':
		if n := blockCommentLen(s); n > 0 {
			return l.make(grammar.TokCOMMENT, s[:n], start, 1), n
		}
		if n := lineCommentLen(s); n > 0 {
			return l.make(grammar.TokLINE_COMMENT, s[:n], start, 1), n
		}
		if len(s) >= 2 && s[1] == '*' {
			// Unterminated block comment consumes to EOF (ANTLR parity).
			return Token{}, -len(s)
		}
	case c == '#':
		if n := colorHexLen(s); n > 0 {
			return l.make(grammar.TokCOLOR_HEX_LIT, s[:n], start, 0), n
		}
	case c == '"':
		if n, fail := interpretedStringLen(s); n > 0 {
			return l.make(grammar.TokINTERPRETED_STRING_LIT, s[:n], start, 0), n
		} else {
			return Token{}, -failLen(fail)
		}
	case c == '`':
		if n, fail := rawStringLen(s); n > 0 {
			return l.make(grammar.TokRAW_STRING_LIT, s[:n], start, 0), n
		} else {
			return Token{}, -failLen(fail)
		}
	case c == '\'':
		if n, fail := runeLitLen(s); n > 0 {
			return l.make(grammar.TokRUNE_LIT, s[:n], start, 0), n
		} else {
			return Token{}, -failLen(fail)
		}
	case c == '\\':
		if typ, n, fail := byteEscapeToken(s); n > 0 {
			return l.make(typ, s[:n], start, 0), n
		} else {
			return Token{}, -failLen(fail)
		}
	case isDigitB(c) || (c == '.' && len(s) > 1 && isDigitB(s[1])):
		if typ, n := numberToken(s); n > 0 {
			return l.make(typ, s[:n], start, 0), n
		}
	case isIdentStartRune(firstRune(s)):
		if typ, n := identToken(s); n > 0 {
			return l.make(typ, s[:n], start, 0), n
		}
	}
	// Longest literal punctuation/operator wins (G-006).
	best := punctDef{}
	bestN := 0
	for _, p := range puncts {
		if len(p.text) > bestN && hasPrefix(s, p.text) {
			best, bestN = p, len(p.text)
		}
	}
	if bestN > 0 {
		return l.make(best.typ, s[:bestN], start, 0), bestN
	}
	return Token{}, -1
}

func (l *handLexer) nextMode1() (Token, int) {
	start := l.pos
	s := l.src[start:]
	type cand struct {
		typ grammar.TokenKind
		n   int
		eos bool
	}
	var cands [4]cand
	nc := 0
	if n := spaceRunLen(s); n > 0 {
		cands[nc] = cand{grammar.TokWS_NLSEMI, n, false}
		nc++
	}
	if n := blockCommentLen(s); n > 0 {
		cands[nc] = cand{grammar.TokCOMMENT_NLSEMI, n, false}
		nc++
	}
	if n := lineCommentLen(s); n > 0 {
		cands[nc] = cand{grammar.TokLINE_COMMENT_NLSEMI, n, false}
		nc++
	}
	if s[0] == ';' {
		cands[nc] = cand{grammar.TokEOS, 1, true}
		nc++
	} else if n := blockCommentLen(s); n > 0 {
		cands[nc] = cand{grammar.TokEOS, n, true}
		nc++
	} else if n := newlineRunLen(s); n > 0 {
		cands[nc] = cand{grammar.TokEOS, n, true}
		nc++
	}
	best := cand{}
	for i := 0; i < nc; i++ {
		if cands[i].n > best.n {
			best = cands[i]
		}
	}
	if best.n == 0 {
		// OTHER: empty match returns to DEFAULT_MODE on hidden channel (G-002).
		return Token{Kind: grammar.TokOTHER, Span: l.span(start, start), Line: l.line, Col: l.col + 1, Channel: 1}, 0
	}
	ch := uint8(1)
	if best.eos {
		ch = 0
	}
	return l.make(best.typ, s[:best.n], start, ch), best.n
}

func hasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}

// isSpaceByte reports horizontal whitespace (GRAMMAR §2.1).
func isSpaceByte(c byte) bool { return c == ' ' || c == '\t' }

// isNewlineByte reports a line-terminator byte (GRAMMAR §2.1/§2.7):
// '\r' and '\n' any mix forms one TERMINATOR run (FCGLexer.g4:128).
func isNewlineByte(c byte) bool { return c == '\n' || c == '\r' }

func spaceRunLen(s string) int {
	n := 0
	for n < len(s) && isSpaceByte(s[n]) {
		n++
	}
	return n
}

func newlineRunLen(s string) int {
	n := 0
	for n < len(s) && isNewlineByte(s[n]) {
		n++
	}
	return n
}

func blockCommentLen(s string) int {
	if len(s) < 4 || s[0] != '/' || s[1] != '*' {
		return -1
	}
	if end := indexSub(s[2:], "*/"); end >= 0 {
		return 2 + end + 2
	}
	return -1
}

func lineCommentLen(s string) int {
	if len(s) < 2 || s[0] != '/' || s[1] != '/' {
		return -1
	}
	n := 2
	for n < len(s) && !isNewlineByte(s[n]) {
		n++
	}
	return n
}

func indexSub(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func firstRune(s string) rune {
	r, _ := runeAt(s, 0)
	return r
}
func runeAt(s string, i int) (rune, int) {
	for _, r := range s[i:] {
		return r, utf8.RuneLen(r)
	}
	return 0, 0
}
func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentPart(r rune) bool  { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
func isIdentStartRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || r >= 0x80
}
func isDigitB(c byte) bool { return c >= '0' && c <= '9' }
func isHexB(c byte) bool {
	return isDigitB(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func identToken(s string) (grammar.TokenKind, int) {
	n := 0
	for n < len(s) {
		r, size := runeAt(s, n)
		if n == 0 {
			if !isIdentStart(r) {
				return grammar.TokUnknown, -1
			}
		} else if !isIdentPart(r) {
			break
		}
		n += size
	}
	if n == 0 {
		return grammar.TokUnknown, -1
	}
	if kw, ok := keywordByWord[s[:n]]; ok {
		return kw.typ, n
	}
	return grammar.TokIDENTIFIER, n
}

func failLen(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

func interpretedStringLen(s string) (int, int) {
	i := 1
	for i < len(s) {
		switch s[i] {
		case '"':
			return i + 1, 0
		case '\\':
			if i+1 >= len(s) {
				return -1, len(s)
			}
			_, size := runeAt(s, i+1)
			i += 1 + size
		default:
			_, size := runeAt(s, i)
			i += size
		}
	}
	return -1, len(s)
}

func rawStringLen(s string) (int, int) {
	if len(s) >= 2 && s[1] == '`' {
		return 2, 0
	}
	i := 1
	for i < len(s) && s[i] != '`' {
		i++
	}
	if i >= len(s) || i == 1 {
		return -1, len(s)
	}
	return i + 1, 0
}

func runeLitLen(s string) (int, int) {
	i := 1
	for i < len(s) {
		switch {
		case s[i] == '\'':
			return i + 1, 0
		case s[i] == '\\':
			if i+1 >= len(s) {
				return -1, len(s)
			}
			_, size := runeAt(s, i+1)
			i += 1 + size
		case isNewlineByte(s[i]):
			return -1, i + 1
		default:
			_, size := runeAt(s, i)
			i += size
		}
	}
	return -1, len(s)
}

// byteEscapeToken tie-breaks \x and octal escapes to BYTE_VALUE (G-005).
func byteEscapeToken(s string) (grammar.TokenKind, int, int) {
	if len(s) < 2 || s[0] != '\\' {
		return grammar.TokUnknown, -1, len(s)
	}
	switch s[1] {
	case 'x', 'u', 'U':
		n := 2
		for n < len(s) && isHexB(s[n]) {
			n++
		}
		if n == 2 {
			fail := 2
			if len(s) > 2 {
				fail = 3
			}
			return grammar.TokUnknown, -1, fail
		}
		switch s[1] {
		case 'u':
			return grammar.TokLITTLE_U_VALUE, n, 0
		case 'U':
			return grammar.TokBIG_U_VALUE, n, 0
		default:
			return grammar.TokBYTE_VALUE, n, 0
		}
	default:
		if s[1] < '0' || s[1] > '7' {
			fail := 1
			if len(s) > 1 {
				fail = 2
			}
			return grammar.TokUnknown, -1, fail
		}
		n := 2
		for n < len(s) {
			if s[n] >= '0' && s[n] <= '7' {
				n++
				continue
			}
			if s[n] == '_' && n+1 < len(s) && s[n+1] >= '0' && s[n+1] <= '7' {
				n++
				continue
			}
			break
		}
		return grammar.TokBYTE_VALUE, n, 0
	}
}

func colorHexLen(s string) int {
	if len(s) < 2 || s[0] != '#' || !isHexB(s[1]) {
		return -1
	}
	n := 1
	for n < len(s) && isHexB(s[n]) {
		n++
	}
	return n
}

func floatDigits(s string, i int) int {
	if i >= len(s) || !isDigitB(s[i]) {
		return -1
	}
	end := i + 1
	for j := i + 1; j < len(s) && (isDigitB(s[j]) || s[j] == '_'); j++ {
		if isDigitB(s[j-1]) {
			end = j + 1
		}
	}
	return end
}

func hexDigitsF(s string, i int) int {
	if i >= len(s) || !isHexB(s[i]) {
		return -1
	}
	end := i + 1
	for j := i + 1; j < len(s) && (isHexB(s[j]) || s[j] == '_'); j++ {
		if isHexB(s[j-1]) {
			end = j + 1
		}
	}
	return end
}

func exponentLen(s string, i int) int {
	if i >= len(s) || (s[i] != 'e' && s[i] != 'E') {
		return -1
	}
	j := i + 1
	if j < len(s) && (s[j] == '+' || s[j] == '-') {
		j++
	}
	return floatDigits(s, j)
}

func digitTail(s string, i int, digit func(byte) bool) int {
	if i >= len(s) || !digit(s[i]) {
		return -1
	}
	j := i + 1
	for j < len(s) {
		if digit(s[j]) {
			j++
			continue
		}
		if s[j] == '_' && j+1 < len(s) && digit(s[j+1]) {
			j += 2
			continue
		}
		break
	}
	return j
}

// numberToken resolves DECIMAL/BINARY/OCTAL/HEX/FLOAT/HEX_FLOAT/IMAGINARY by
// longest match, ties going to the earlier FCGLexer.g4 rule (G-005).
func numberToken(s string) (grammar.TokenKind, int) {
	bestType, bestN := grammar.TokUnknown, -1
	consider := func(typ grammar.TokenKind, n int) {
		if n > 0 && n > bestN {
			bestType, bestN = typ, n
		}
	}
	if s[0] == '0' || (s[0] >= '1' && s[0] <= '9') {
		consider(grammar.TokDECIMAL_LIT, 1)
	}
	if s[0] >= '1' && s[0] <= '9' {
		j := 1
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, isDigitB); end > 0 {
			consider(grammar.TokDECIMAL_LIT, end)
		}
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		j := 2
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, func(c byte) bool { return c == '0' || c == '1' }); end > 0 {
			consider(grammar.TokBINARY_LIT, end)
		}
	}
	if s[0] == '0' {
		j := 1
		if j < len(s) && (s[j] == 'o' || s[j] == 'O') {
			j++
		}
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, func(c byte) bool { return c >= '0' && c <= '7' }); end > 0 {
			consider(grammar.TokOCTAL_LIT, end)
		}
	}
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		j := 2
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, isHexB); end > 0 {
			consider(grammar.TokHEX_LIT, end)
		}
	}
	if end := floatLitLen(s); end > 0 {
		consider(grammar.TokFLOAT_LIT, end)
	}
	if len(s) > 2 && s[0] == '0' && s[1] == 'x' {
		if end := hexFloatLen(s); end > 0 {
			consider(grammar.TokHEX_FLOAT_LIT, end)
		}
	}
	if end := imaginaryLen(s); end > 0 {
		consider(grammar.TokIMAGINARY_LIT, end)
	}
	return bestType, bestN
}

func floatLitLen(s string) int {
	best := -1
	if s[0] == '.' {
		if end := floatDigits(s, 1); end > 0 {
			n := end
			if e := exponentLen(s, end); e > 0 {
				n = e
			}
			best = max(best, n)
		}
		return best
	}
	d1 := floatDigits(s, 0)
	if d1 < 0 {
		return -1
	}
	if d1 < len(s) && s[d1] == '.' {
		n := d1 + 1
		if d2 := floatDigits(s, d1+1); d2 > 0 {
			n = d2
		}
		if e := exponentLen(s, n); e > 0 {
			n = e
		}
		best = max(best, n)
	}
	if e := exponentLen(s, d1); e > 0 {
		best = max(best, e)
	}
	return best
}

func hexFloatLen(s string) int {
	best := -1
	pExp := func(i int) int {
		if i >= len(s) || (s[i] != 'p' && s[i] != 'P') {
			return -1
		}
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		return floatDigits(s, j)
	}
	h1 := hexDigitsF(s, 2)
	if h1 > 0 {
		if e := pExp(h1); e > 0 {
			best = max(best, e)
		}
		if h1 < len(s) && s[h1] == '.' {
			n := h1 + 1
			if h2 := hexDigitsF(s, n); h2 > 0 {
				n = h2
			}
			if e := pExp(n); e > 0 {
				best = max(best, e)
			}
		}
	}
	if len(s) > 3 && s[2] == '.' {
		if h := hexDigitsF(s, 3); h > 0 {
			if e := pExp(h); e > 0 {
				best = max(best, e)
			}
		}
	}
	return best
}

func imaginaryLen(s string) int {
	best := -1
	d1 := floatDigits(s, 0)
	if d1 < 0 {
		return -1
	}
	if d1 < len(s) && s[d1] == 'i' {
		best = max(best, d1+1)
	}
	if d1 < len(s) && s[d1] == '.' {
		n := d1 + 1
		if d2 := floatDigits(s, n); d2 > 0 {
			n = d2
		}
		if e := exponentLen(s, n); e > 0 {
			n = e
		}
		if n < len(s) && s[n] == 'i' {
			best = max(best, n+1)
		}
	}
	return best
}
