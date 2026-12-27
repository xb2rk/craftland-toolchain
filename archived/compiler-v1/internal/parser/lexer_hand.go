// Hand-written FC lexer producing the same token stream as the ANTLR
// lexer (grammar/FCGLexer.g4): two modes (DEFAULT and MODE1 with
// semicolon insertion), longest match wins, ties go to the earlier
// rule. Token type numbers mirror FCGLexer* constants exactly so the
// differential test can compare streams token for token.
package parser

import "unicode"

// tokErrorSkip is an internal sentinel: skip n input bytes as a lexer
// recognition error without emitting a token (ANTLR error recovery).
const tokErrorSkip = -2

// Token types mirror the FCGLexer vocabulary numbering.
const (
	TokEOF = -1

	TokDEFINE            = 1
	TokALIAS             = 2
	TokENUM              = 3
	TokTUPLE             = 4
	TokABSTRACT          = 5
	TokCOMPONENT         = 6
	TokSTRUCT            = 7
	TokEXPORT            = 8
	TokPARTIAL           = 9
	TokREADONLY          = 10
	TokACCEPT            = 11
	TokBRIDGING          = 12
	TokCOMBINE           = 13
	TokDECLARE           = 14
	TokELEMENT           = 15
	TokIMPORT            = 16
	TokFROM              = 17
	TokSTATIC            = 18
	TokGRAPH             = 19
	TokBIND              = 20
	TokEVENT             = 21
	TokFUNC              = 22
	TokSTART             = 23
	TokWAIT              = 24
	TokASYNC             = 25
	TokIF                = 26
	TokELSE              = 27
	TokFOR               = 28
	TokIN                = 29
	TokWHILE             = 30
	TokBREAK             = 31
	TokCONTINUE          = 32
	TokRETURN            = 33
	TokSWITCH            = 34
	TokCASE              = 35
	TokVAR               = 36
	TokAS                = 37
	TokTHISENTITY        = 38
	TokGLOBALENTITY      = 39
	TokOUT               = 40
	TokTYPEOF            = 41
	TokOBJECT            = 42
	TokTYPE              = 43
	TokBOOL              = 44
	TokINT               = 45
	TokINT64             = 46
	TokFLOAT             = 47
	TokSTRING            = 48
	TokCOLOR             = 49
	TokVECTOR2           = 50
	TokVECTOR3           = 51
	TokQUATERNION        = 52
	TokLIST              = 53
	TokMAP               = 54
	TokLOCSTRING         = 55
	TokENTITY            = 56
	TokTRUE              = 57
	TokFALSE             = 58
	TokNILLIT            = 59
	TokIDENTIFIER        = 60
	TokLPAREN            = 61
	TokRPAREN            = 62
	TokLCURLY            = 63
	TokRCURLY            = 64
	TokLBRACKET          = 65
	TokRBRACKET          = 66
	TokCOMMA             = 67
	TokSEMI              = 68
	TokCOLON             = 69
	TokDOT               = 70
	TokPLUSPLUS          = 71
	TokMINUSMINUS        = 72
	TokDECLAREASSIGN     = 73
	TokHASHTAG           = 74
	TokLOGICALOR         = 75
	TokLOGICALAND        = 76
	TokEQUALS            = 77
	TokNOTEQUALS         = 78
	TokLESS              = 79
	TokLESSOREQUALS      = 80
	TokGREATER           = 81
	TokGREATEROREQUALS   = 82
	TokASSIGN            = 83
	TokPLUSASSIGN        = 84
	TokMINUSASSIGN       = 85
	TokSTARASSIGN        = 86
	TokDIVASSIGN         = 87
	TokMODASSIGN         = 88
	TokANDASSIGN         = 89
	TokXORASSIGN         = 90
	TokORASSIGN          = 91
	TokRSHIFTASSIGN      = 92
	TokLSHIFTASSIGN      = 93
	TokOR                = 94
	TokDIV               = 95
	TokMOD               = 96
	TokAND               = 97
	TokXOR               = 98
	TokEXCLAMATION       = 99
	TokBITNOT            = 100
	TokPLUS              = 101
	TokMINUS             = 102
	TokSTAR              = 103
	TokDECIMALLIT        = 104
	TokBINARYLIT         = 105
	TokOCTALLIT          = 106
	TokHEXLIT            = 107
	TokCOLORHEX          = 108
	TokFLOATLIT          = 109
	TokDECIMALFLOATLIT   = 110
	TokHEXFLOATLIT       = 111
	TokIMAGINARYLIT      = 112
	TokRUNELIT           = 113
	TokBYTEVALUE         = 114
	TokOCTALBYTEVALUE    = 115
	TokHEXBYTEVALUE      = 116
	TokLITTLEUVALUE      = 117
	TokBIGUVALUE         = 118
	TokRAWSTRING         = 119
	TokINTERPRETEDSTRING = 120
	TokWS                = 121
	TokCOMMENT           = 122
	TokTERMINATOR        = 123
	TokLINECOMMENT       = 124
	TokWSNLSEMI          = 125
	TokCOMMENTNLSEMI     = 126
	TokLINECOMMENTNLSEMI = 127
	TokEOS               = 128
	TokOTHER             = 129
)

// HandToken is one lexer token. Line is 1-based, Col 0-based, matching
// the ANTLR token conventions.
type HandToken struct {
	Type    int
	Text    string
	Channel int
	Line    int
	Col     int
}

// keywordMode1 marks keywords whose token switches the lexer to MODE1.
var keywords = []struct {
	word  string
	typ   int
	mode1 bool
}{
	{"define", TokDEFINE, false},
	{"alias", TokALIAS, false},
	{"enum", TokENUM, false},
	{"tuple", TokTUPLE, false},
	{"abstract", TokABSTRACT, false},
	{"component", TokCOMPONENT, false},
	{"struct", TokSTRUCT, false},
	{"export", TokEXPORT, false},
	{"partial", TokPARTIAL, false},
	{"readonly", TokREADONLY, false},
	{"accept", TokACCEPT, false},
	{"bridging", TokBRIDGING, false},
	{"combine", TokCOMBINE, false},
	{"declare", TokDECLARE, false},
	{"element", TokELEMENT, false},
	{"import", TokIMPORT, false},
	{"from", TokFROM, false},
	{"static", TokSTATIC, false},
	{"graph", TokGRAPH, false},
	{"bind", TokBIND, false},
	{"event", TokEVENT, false},
	{"func", TokFUNC, false},
	{"start", TokSTART, false},
	{"wait", TokWAIT, false},
	{"async", TokASYNC, false},
	{"if", TokIF, false},
	{"else", TokELSE, false},
	{"for", TokFOR, false},
	{"in", TokIN, false},
	{"while", TokWHILE, false},
	{"break", TokBREAK, true},
	{"continue", TokCONTINUE, true},
	{"return", TokRETURN, true},
	{"switch", TokSWITCH, false},
	{"case", TokCASE, false},
	{"var", TokVAR, false},
	{"as", TokAS, false},
	{"thisEntity", TokTHISENTITY, true},
	{"globalEntity", TokGLOBALENTITY, true},
	{"out", TokOUT, false},
	{"typeof", TokTYPEOF, false},
	{"object", TokOBJECT, true},
	{"Type", TokTYPE, true},
	{"bool", TokBOOL, true},
	{"int", TokINT, true},
	{"int64", TokINT64, true},
	{"float", TokFLOAT, true},
	{"string", TokSTRING, true},
	{"Color", TokCOLOR, true},
	{"Vector2", TokVECTOR2, true},
	{"Vector3", TokVECTOR3, true},
	{"Quaternion", TokQUATERNION, true},
	{"List", TokLIST, true},
	{"Map", TokMAP, true},
	{"LocString", TokLOCSTRING, true},
	{"entity", TokENTITY, true},
	{"true", TokTRUE, true},
	{"false", TokFALSE, true},
	{"nil", TokNILLIT, true},
}

var keywordByWord = func() map[string]int {
	m := make(map[string]int, len(keywords))
	for _, k := range keywords {
		m[k.word] = k.typ
	}
	return m
}()

// punct is the longest-match operator/punctuation table for DEFAULT
// mode: text, type, switch-to-MODE1 after emitting.
type punctDef struct {
	text  string
	typ   int
	mode1 bool
}

var puncts = []punctDef{
	{">>=", TokRSHIFTASSIGN, false},
	{"<<=", TokLSHIFTASSIGN, false},
	{"++", TokPLUSPLUS, true},
	{"--", TokMINUSMINUS, true},
	{":=", TokDECLAREASSIGN, false},
	{"||", TokLOGICALOR, false},
	{"&&", TokLOGICALAND, false},
	{"==", TokEQUALS, false},
	{"!=", TokNOTEQUALS, false},
	{"<=", TokLESSOREQUALS, false},
	{">=", TokGREATEROREQUALS, false},
	{"+=", TokPLUSASSIGN, false},
	{"-=", TokMINUSASSIGN, false},
	{"*=", TokSTARASSIGN, false},
	{"/=", TokDIVASSIGN, false},
	{"%=", TokMODASSIGN, false},
	{"&=", TokANDASSIGN, false},
	{"^=", TokXORASSIGN, false},
	{"|=", TokORASSIGN, false},
	{"(", TokLPAREN, false},
	{")", TokRPAREN, true},
	{"{", TokLCURLY, false},
	{"}", TokRCURLY, true},
	{"[", TokLBRACKET, false},
	{"]", TokRBRACKET, true},
	{",", TokCOMMA, false},
	{";", TokSEMI, false},
	{":", TokCOLON, false},
	{".", TokDOT, false},
	{"#", TokHASHTAG, true},
	{">", TokGREATER, true},
	{"<", TokLESS, false},
	{"=", TokASSIGN, false},
	{"|", TokOR, false},
	{"/", TokDIV, false},
	{"%", TokMOD, false},
	{"&", TokAND, false},
	{"^", TokXOR, false},
	{"!", TokEXCLAMATION, false},
	{"~", TokBITNOT, false},
	{"+", TokPLUS, false},
	{"-", TokMINUS, false},
	{"*", TokSTAR, false},
}

type handLexer struct {
	src   string
	pos   int // byte offset
	line  int
	col   int
	mode1 bool
	errs  int
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentPart(r rune) bool  { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
func isDigitB(c byte) bool     { return c >= '0' && c <= '9' }
func isHexB(c byte) bool {
	return isDigitB(c) || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func (l *handLexer) advance(n int) {
	for _, c := range l.src[l.pos : l.pos+n] {
		if c == '\n' {
			l.line++
			l.col = 0
		} else {
			l.col++
		}
	}
	l.pos += n
}

// LexHand tokenizes src with the hand lexer and returns the full token
// stream (including hidden-channel tokens and a final EOF token) plus
// the count of token recognition errors (unmatched characters, which
// ANTLR skips after reporting).
func LexHand(src string) ([]HandToken, int) {
	l := &handLexer{src: src, line: 1}
	var toks []HandToken
	for l.pos < len(l.src) {
		tok, n := l.next()
		if tok.Type == tokErrorSkip {
			l.advance(n)
			l.errs++
			continue
		}
		if n < 0 {
			// Recognition error: ANTLR reports and skips one rune.
			_, size := runeAt(src, l.pos)
			l.advance(size)
			l.errs++
			continue
		}
		if tok.Type == TokEOF {
			break
		}
		toks = append(toks, tok)
		l.advance(n)
		if tok.mode1After() {
			l.mode1 = true
		}
		if tok.Type == TokEOS || tok.Type == TokOTHER {
			l.mode1 = false
		}
	}
	toks = append(toks, HandToken{Type: TokEOF, Text: "<EOF>", Line: l.line, Col: l.col})
	return toks, l.errs
}

func (t HandToken) mode1After() bool {
	switch t.Type {
	case TokBREAK, TokCONTINUE, TokRETURN, TokTHISENTITY, TokGLOBALENTITY,
		TokOBJECT, TokTYPE, TokBOOL, TokINT, TokINT64, TokFLOAT, TokSTRING,
		TokCOLOR, TokVECTOR2, TokVECTOR3, TokQUATERNION, TokLIST, TokMAP,
		TokLOCSTRING, TokENTITY, TokTRUE, TokFALSE, TokNILLIT, TokIDENTIFIER,
		TokRPAREN, TokRCURLY, TokRBRACKET, TokPLUSPLUS, TokMINUSMINUS,
		TokHASHTAG, TokGREATER, TokDECIMALLIT, TokBINARYLIT, TokOCTALLIT,
		TokHEXLIT, TokCOLORHEX, TokFLOATLIT, TokDECIMALFLOATLIT, TokHEXFLOATLIT,
		TokIMAGINARYLIT, TokRUNELIT, TokRAWSTRING, TokINTERPRETEDSTRING:
		return true
	}
	return false
}

func runeAt(s string, i int) (rune, int) {
	for _, r := range s[i:] {
		return r, len(string(r))
	}
	return 0, 0
}

// next returns the next token and its byte length, or n<0 on no match.
func (l *handLexer) next() (HandToken, int) {
	if l.mode1 {
		return l.nextMode1()
	}
	return l.nextDefault()
}

func (l *handLexer) nextDefault() (HandToken, int) {
	s := l.src[l.pos:]
	c := s[0]
	switch {
	case c == ' ' || c == '\t':
		n := 0
		for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
			n++
		}
		return HandToken{Type: TokWS, Text: s[:n], Channel: 1, Line: l.line, Col: l.col}, n
	case c == '\n' || c == '\r':
		n := 0
		for n < len(s) && (s[n] == '\n' || s[n] == '\r') {
			n++
		}
		return HandToken{Type: TokTERMINATOR, Text: s[:n], Channel: 1, Line: l.line, Col: l.col}, n
	case c == '/':
		if len(s) >= 2 && s[1] == '*' && blockCommentLen(s) < 0 {
			// Unterminated block comment: ANTLR consumes to EOF.
			return HandToken{Type: tokErrorSkip}, len(s)
		}
		if n := blockCommentLen(s); n > 0 {
			return HandToken{Type: TokCOMMENT, Text: s[:n], Channel: 1, Line: l.line, Col: l.col}, n
		}
		if n := lineCommentLen(s); n > 0 {
			return HandToken{Type: TokLINECOMMENT, Text: s[:n], Channel: 1, Line: l.line, Col: l.col}, n
		}
	case c == '#':
		if n := colorHexLen(s); n > 0 {
			return HandToken{Type: TokCOLORHEX, Text: s[:n], Line: l.line, Col: l.col}, n
		}
	case c == '"':
		if n, fail := interpretedStringLen(s); n > 0 {
			return HandToken{Type: TokINTERPRETEDSTRING, Text: s[:n], Line: l.line, Col: l.col}, n
		} else {
			return HandToken{Type: tokErrorSkip}, failLen(fail)
		}
	case c == '`':
		if n, fail := rawStringLen(s); n > 0 {
			return HandToken{Type: TokRAWSTRING, Text: s[:n], Line: l.line, Col: l.col}, n
		} else {
			return HandToken{Type: tokErrorSkip}, failLen(fail)
		}
	case c == '\'':
		if n, fail := runeLitLen(s); n > 0 {
			return HandToken{Type: TokRUNELIT, Text: s[:n], Line: l.line, Col: l.col}, n
		} else {
			return HandToken{Type: tokErrorSkip}, failLen(fail)
		}
	case c == '\\':
		if n, fail := byteEscapeLen(s); n > 0 {
			// ANTLR tie-breaks \x and octal escapes to BYTE_VALUE
			// (the HEX/OCTAL_BYTE_VALUE rules are unreachable duplicates).
			typ := TokBYTEVALUE
			if s[1] == 'u' {
				typ = TokLITTLEUVALUE
			} else if s[1] == 'U' {
				typ = TokBIGUVALUE
			}
			return HandToken{Type: typ, Text: s[:n], Line: l.line, Col: l.col}, n
		} else {
			return HandToken{Type: tokErrorSkip}, failLen(fail)
		}
	case isDigitB(c) || (c == '.' && len(s) > 1 && isDigitB(s[1])):
		if typ, n := numberToken(s); n > 0 {
			return HandToken{Type: typ, Text: s[:n], Line: l.line, Col: l.col}, n
		}
	case c == '_' || c >= 0x80:
		// Identifier or keyword (ASCII fast path handled by word scan).
		if typ, n := identToken(s); n > 0 {
			return HandToken{Type: typ, Text: s[:n], Line: l.line, Col: l.col}, n
		}
	case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
		if typ, n := identToken(s); n > 0 {
			return HandToken{Type: typ, Text: s[:n], Line: l.line, Col: l.col}, n
		}
	}
	// Punctuation / operators: longest literal wins.
	best := punctDef{}
	bestN := 0
	for _, p := range puncts {
		if len(p.text) > bestN && hasPrefixStr(s, p.text) {
			best, bestN = p, len(p.text)
		}
	}
	if bestN > 0 {
		return HandToken{Type: best.typ, Text: s[:bestN], Line: l.line, Col: l.col}, bestN
	}
	return HandToken{}, -1
}

func (l *handLexer) nextMode1() (HandToken, int) {
	s := l.src[l.pos:]
	type cand struct {
		typ int
		n   int
		eos bool
	}
	var cands []cand
	// WS_NLSEMI: spaces/tabs.
	if n := spaceRunLen(s); n > 0 {
		cands = append(cands, cand{TokWSNLSEMI, n, false})
	}
	// COMMENT_NLSEMI: block comment.
	if n := blockCommentLen(s); n > 0 {
		cands = append(cands, cand{TokCOMMENTNLSEMI, n, false})
	}
	// LINE_COMMENT_NLSEMI.
	if n := lineCommentLen(s); n > 0 {
		cands = append(cands, cand{TokLINECOMMENTNLSEMI, n, false})
	}
	// EOS: ';' | block comment | newline run.
	if s[0] == ';' {
		cands = append(cands, cand{TokEOS, 1, true})
	} else if n := blockCommentLen(s); n > 0 {
		cands = append(cands, cand{TokEOS, n, true})
	} else if n := newlineRunLen(s); n > 0 {
		cands = append(cands, cand{TokEOS, n, true})
	}
	best := cand{n: 0}
	for _, c := range cands {
		if c.n > best.n {
			best = c
		}
	}
	if best.n == 0 {
		// OTHER: empty match, switch back to DEFAULT_MODE.
		return HandToken{Type: TokOTHER, Text: "", Channel: 1, Line: l.line, Col: l.col}, 0
	}
	ch := 1
	if best.eos {
		ch = 0
	}
	return HandToken{Type: best.typ, Text: s[:best.n], Channel: ch, Line: l.line, Col: l.col}, best.n
}

func hasPrefixStr(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	return s[:len(prefix)] == prefix
}

func spaceRunLen(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

func newlineRunLen(s string) int {
	n := 0
	for n < len(s) && (s[n] == '\n' || s[n] == '\r') {
		n++
	}
	return n
}

func blockCommentLen(s string) int {
	if len(s) < 4 || s[0] != '/' || s[1] != '*' {
		return -1
	}
	end := indexSub(s[2:], "*/")
	if end < 0 {
		return -1
	}
	return 2 + end + 2
}

func lineCommentLen(s string) int {
	if len(s) < 2 || s[0] != '/' || s[1] != '/' {
		return -1
	}
	n := 2
	for n < len(s) && s[n] != '\n' && s[n] != '\r' {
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

func identToken(s string) (int, int) {
	n := 0
	for n < len(s) {
		r, size := runeAt(s, n)
		if n == 0 {
			if !isIdentStart(r) {
				return 0, -1
			}
		} else if !isIdentPart(r) {
			break
		}
		n += size
	}
	if n == 0 {
		return 0, -1
	}
	if typ, ok := keywordByWord[s[:n]]; ok {
		return typ, n
	}
	return TokIDENTIFIER, n
}

// failLen guarantees error-skip progress.
func failLen(n int) int {
	if n < 1 {
		return 1
	}
	return n
}

// interpretedStringLen returns the match length, or a negative marker
// plus the viable-prefix length ANTLR would consume on failure.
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
		switch s[i] {
		case '\'':
			return i + 1, 0
		case '\\':
			if i+1 >= len(s) {
				return -1, len(s)
			}
			_, size := runeAt(s, i+1)
			i += 1 + size
		case '\n', '\r':
			// ANTLR consumes the offending newline too.
			return -1, i + 1
		default:
			_, size := runeAt(s, i)
			i += size
		}
	}
	return -1, len(s)
}

// byteEscapeLen returns the match length, or a negative marker plus
// the ANTLR error-skip length: viable prefix + the dead-end char.
func byteEscapeLen(s string) (int, int) {
	if len(s) < 2 || s[0] != '\\' {
		return -1, len(s)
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
			return -1, fail
		}
		return n, 0
	default:
		if s[1] < '0' || s[1] > '7' {
			fail := 1
			if len(s) > 1 {
				fail = 2
			}
			return -1, fail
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
		return n, 0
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

// floatDigits matches [0-9] ([0-9_]* [0-9])? at s starting at i and
// returns the end offset (exclusive), or -1.
func floatDigits(s string, i int) int {
	if i >= len(s) || !isDigitB(s[i]) {
		return -1
	}
	end := i + 1
	j := i + 1
	for j < len(s) && (isDigitB(s[j]) || s[j] == '_') {
		j++
		if isDigitB(s[j-1]) {
			end = j
		}
	}
	return end
}

// hexDigitsF matches [0-9A-Fa-f] ([0-9A-Fa-f_]* [0-9A-Fa-f])?.
func hexDigitsF(s string, i int) int {
	if i >= len(s) || !isHexB(s[i]) {
		return -1
	}
	end := i + 1
	j := i + 1
	for j < len(s) && (isHexB(s[j]) || s[j] == '_') {
		j++
		if isHexB(s[j-1]) {
			end = j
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
	end := floatDigits(s, j)
	if end < 0 {
		return -1
	}
	return end
}

// digitsWithUnderscores matches the integer-literal tail:
// first digit class required, then (('_'?) digit_class)*.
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

func numberToken(s string) (int, int) {
	bestType, bestN := 0, -1
	consider := func(typ, n int) {
		if n > 0 && n > bestN {
			bestType, bestN = typ, n
		}
	}
	// DECIMAL_LIT alternatives.
	if s[0] == '0' {
		consider(TokDECIMALLIT, 1)
	}
	if s[0] >= '1' && s[0] <= '9' {
		consider(TokDECIMALLIT, 1)
		// ([1-9] | [1-9] '_') [0-9] (('_'?) [0-9])*
		j := 1
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, isDigitB); end > 0 {
			consider(TokDECIMALLIT, end)
		}
	}
	// BINARY_LIT: '0' [Bb] ('_'?) [0-1] (('_'?) [0-1])*
	if len(s) > 2 && s[0] == '0' && (s[1] == 'b' || s[1] == 'B') {
		j := 2
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, func(c byte) bool { return c == '0' || c == '1' }); end > 0 {
			consider(TokBINARYLIT, end)
		}
	}
	// OCTAL_LIT: ('0' | '0' [Oo] | ('0' | '0' [Oo]) '_') [0-7] (('_'?) [0-7])*
	if s[0] == '0' {
		j := 1
		if j < len(s) && (s[j] == 'o' || s[j] == 'O') {
			j++
		}
		k := j
		if k < len(s) && s[k] == '_' {
			k++
		}
		if end := digitTail(s, k, func(c byte) bool { return c >= '0' && c <= '7' }); end > 0 {
			consider(TokOCTALLIT, end)
		}
		_ = j
	}
	// HEX_LIT: '0' [Xx] ('_'?) hexdigit (('_'?) hexdigit)*
	if len(s) > 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		j := 2
		if j < len(s) && s[j] == '_' {
			j++
		}
		if end := digitTail(s, j, isHexB); end > 0 {
			consider(TokHEXLIT, end)
		}
	}
	// FLOAT_LIT alternatives.
	if end := floatLitLen(s); end > 0 {
		consider(TokFLOATLIT, end)
	}
	// HEX_FLOAT_LIT ('0x' lowercase only per grammar).
	if len(s) > 2 && s[0] == '0' && s[1] == 'x' {
		if end := hexFloatLen(s); end > 0 {
			consider(TokHEXFLOATLIT, end)
		}
	}
	// IMAGINARY_LIT.
	if end := imaginaryLen(s); end > 0 {
		consider(TokIMAGINARYLIT, end)
	}
	return bestType, bestN
}

func floatLitLen(s string) int {
	best := -1
	// Alt C: '.' digits exp?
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
	// Alt A: digits '.' digits? exp?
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
	// Alt B: digits exp (required).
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
	// Alt B: '0x' hexdigits pExp
	if h1 > 0 {
		if e := pExp(h1); e > 0 {
			best = max(best, e)
		}
		// Alt A: '0x' hexdigits '.' hexdigits? pExp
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
	// Alt C: '0x' '.' hexdigits pExp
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
