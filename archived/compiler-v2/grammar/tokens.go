package grammar

// TokenKind is the closed token vocabulary, 1:1 with FCGLexer.g4 rule names.
// Generated from the reviewed .g4; do not hand-edit names without updating the
// grammar authority and the decision table (G-003).
type TokenKind uint16

const (
	TokUnknown TokenKind = iota
	TokDEFINE
	TokALIAS
	TokENUM
	TokTUPLE
	TokABSTRACT
	TokCOMPONENT
	TokSTRUCT
	TokEXPORT
	TokPARTIAL
	TokREADONLY
	TokACCEPT
	TokBRIDGING
	TokCOMBINE
	TokDECLARE
	TokELEMENT
	TokIMPORT
	TokFROM
	TokSTATIC
	TokGRAPH
	TokBIND
	TokEVENT
	TokFUNC
	TokSTART
	TokWAIT
	TokASYNC
	TokIF
	TokELSE
	TokFOR
	TokIN
	TokWHILE
	TokBREAK
	TokCONTINUE
	TokRETURN
	TokSWITCH
	TokCASE
	TokVAR
	TokAS
	TokTHISENTITY
	TokGLOBALENTITY
	TokOUT
	TokTYPEOF
	TokOBJECT
	TokTYPE
	TokBOOL
	TokINT
	TokINT64
	TokFLOAT
	TokSTRING
	TokCOLOR
	TokVECTOR2
	TokVECTOR3
	TokQUATERNION
	TokLIST
	TokMAP
	TokLOC_STRING
	TokENTITY
	TokTRUE
	TokFALSE
	TokNIL_LIT
	TokIDENTIFIER
	TokL_PAREN
	TokR_PAREN
	TokL_CURLY
	TokR_CURLY
	TokL_BRACKET
	TokR_BRACKET
	TokCOMMA
	TokSEMI
	TokCOLON
	TokDOT
	TokPLUS_PLUS
	TokMINUS_MINUS
	TokDECLARE_ASSIGN
	TokHASHTAG
	TokLOGICAL_OR
	TokLOGICAL_AND
	TokEQUALS
	TokNOT_EQUALS
	TokLESS
	TokLESS_OR_EQUALS
	TokGREATER
	TokGREATER_OR_EQUALS
	TokASSIGN
	TokPLUS_ASSIGN
	TokMINUS_ASSIGN
	TokSTAR_ASSIGN
	TokDIV_ASSIGN
	TokMOD_ASSIGN
	TokAND_ASSIGN
	TokXOR_ASSIGN
	TokOR_ASSIGN
	TokRSHIFT_ASSIGN
	TokLSHIFT_ASSIGN
	TokOR
	TokDIV
	TokMOD
	TokAND
	TokXOR
	TokEXCLAMATION
	TokBIT_NOT
	TokPLUS
	TokMINUS
	TokSTAR
	TokDECIMAL_LIT
	TokBINARY_LIT
	TokOCTAL_LIT
	TokHEX_LIT
	TokCOLOR_HEX_LIT
	TokFLOAT_LIT
	TokDECIMAL_FLOAT_LIT
	TokHEX_FLOAT_LIT
	TokIMAGINARY_LIT
	TokRUNE_LIT
	TokBYTE_VALUE
	TokOCTAL_BYTE_VALUE
	TokHEX_BYTE_VALUE
	TokLITTLE_U_VALUE
	TokBIG_U_VALUE
	TokRAW_STRING_LIT
	TokINTERPRETED_STRING_LIT
	TokWS
	TokCOMMENT
	TokTERMINATOR
	TokLINE_COMMENT
	TokWS_NLSEMI
	TokCOMMENT_NLSEMI
	TokLINE_COMMENT_NLSEMI
	TokEOS
	TokOTHER
	TokEOF // synthesized by lexer at end of input (not an FCGLexer.g4 rule)
)

var tokenNames = [...]string{
	"unknown", "DEFINE", "ALIAS", "ENUM", "TUPLE", "ABSTRACT", "COMPONENT", "STRUCT",
	"EXPORT", "PARTIAL", "READONLY", "ACCEPT", "BRIDGING", "COMBINE", "DECLARE", "ELEMENT",
	"IMPORT", "FROM", "STATIC", "GRAPH", "BIND", "EVENT", "FUNC", "START", "WAIT", "ASYNC",
	"IF", "ELSE", "FOR", "IN", "WHILE", "BREAK", "CONTINUE", "RETURN", "SWITCH", "CASE",
	"VAR", "AS", "THISENTITY", "GLOBALENTITY", "OUT", "TYPEOF", "OBJECT", "TYPE", "BOOL",
	"INT", "INT64", "FLOAT", "STRING", "COLOR", "VECTOR2", "VECTOR3", "QUATERNION",
	"LIST", "MAP", "LOC_STRING", "ENTITY", "TRUE", "FALSE", "NIL_LIT", "IDENTIFIER",
	"L_PAREN", "R_PAREN", "L_CURLY", "R_CURLY", "L_BRACKET", "R_BRACKET", "COMMA", "SEMI",
	"COLON", "DOT", "PLUS_PLUS", "MINUS_MINUS", "DECLARE_ASSIGN", "HASHTAG", "LOGICAL_OR",
	"LOGICAL_AND", "EQUALS", "NOT_EQUALS", "LESS", "LESS_OR_EQUALS", "GREATER",
	"GREATER_OR_EQUALS", "ASSIGN", "PLUS_ASSIGN", "MINUS_ASSIGN", "STAR_ASSIGN",
	"DIV_ASSIGN", "MOD_ASSIGN", "AND_ASSIGN", "XOR_ASSIGN", "OR_ASSIGN", "RSHIFT_ASSIGN",
	"LSHIFT_ASSIGN", "OR", "DIV", "MOD", "AND", "XOR", "EXCLAMATION", "BIT_NOT",
	"PLUS", "MINUS", "STAR", "DECIMAL_LIT", "BINARY_LIT", "OCTAL_LIT", "HEX_LIT",
	"COLOR_HEX_LIT", "FLOAT_LIT", "DECIMAL_FLOAT_LIT", "HEX_FLOAT_LIT", "IMAGINARY_LIT",
	"RUNE_LIT", "BYTE_VALUE", "OCTAL_BYTE_VALUE", "HEX_BYTE_VALUE", "LITTLE_U_VALUE",
	"BIG_U_VALUE", "RAW_STRING_LIT", "INTERPRETED_STRING_LIT", "WS", "COMMENT",
	"TERMINATOR", "LINE_COMMENT", "WS_NLSEMI", "COMMENT_NLSEMI", "LINE_COMMENT_NLSEMI",
	"EOS", "OTHER", "EOF",
}

// String returns the grammar rule name of the token kind.
func (k TokenKind) String() string {
	if int(k) < len(tokenNames) {
		return tokenNames[k]
	}
	return "unknown"
}

var tokenByName = func() map[string]TokenKind {
	m := make(map[string]TokenKind, len(tokenNames))
	for i, name := range tokenNames {
		m[name] = TokenKind(i)
	}
	return m
}()

// TokenKindByName resolves an FCGLexer.g4 rule name to its typed kind.
func TokenKindByName(name string) (TokenKind, bool) {
	k, ok := tokenByName[name]
	return k, ok && k != TokUnknown
}
