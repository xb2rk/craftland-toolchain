package lexer

import "craftland/compiler-v2/contract"

// TokenKind is a closed lexical vocabulary. Keyword tokens are distinct
// kinds so the parser never compares raw text to recognize structure.
type TokenKind uint8

const (
	TokEOF TokenKind = iota
	TokNLSEMI
	TokIdent
	TokInt
	TokFloat
	TokString
	TokColor
	TokBool
	TokNil

	TokImport
	TokAs
	TokEnum
	TokDefine
	TokFunc
	TokEvent
	TokGraph
	TokStatic
	TokVar
	TokIf
	TokElse
	TokWhile
	TokFor
	TokIn
	TokReturn
	TokWait
	TokStart
	TokBreak
	TokContinue
	TokAsync
	TokTypeof

	TokLParen
	TokRParen
	TokLBrace
	TokRBrace
	TokLBracket
	TokRBracket
	TokComma
	TokDot
	TokColon
	TokSemi
	TokAssign
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokPercent
	TokPlusAssign
	TokMinusAssign
	TokStarAssign
	TokSlashAssign
	TokPlusPlus
	TokMinusMinus
	TokEq
	TokNeq
	TokLt
	TokLe
	TokGt
	TokGe
	TokAnd
	TokOr
	TokNot
	TokQuestion
	TokAt
)

var keywords = map[string]TokenKind{
	"import": TokImport, "as": TokAs, "enum": TokEnum, "define": TokDefine,
	"func": TokFunc, "event": TokEvent, "graph": TokGraph, "static": TokStatic,
	"var": TokVar, "if": TokIf, "else": TokElse, "while": TokWhile,
	"for": TokFor, "in": TokIn, "return": TokReturn, "wait": TokWait,
	"start": TokStart, "break": TokBreak, "continue": TokContinue,
	"async": TokAsync, "typeof": TokTypeof,
	"true": TokBool, "false": TokBool, "nil": TokNil,
}

// String renders the symbolic token name for golden output and diagnostics.
func (k TokenKind) String() string {
	if int(k) < len(tokenNames) {
		return tokenNames[k]
	}
	return "unknown"
}

var tokenNames = [...]string{
	"EOF", "NLSEMI", "ident", "int", "float", "string", "color", "bool", "nil",
	"import", "as", "enum", "define", "func", "event", "graph", "static", "var",
	"if", "else", "while", "for", "in", "return", "wait", "start", "break",
	"continue", "async", "typeof",
	"(", ")", "{", "}", "[", "]", ",", ".", ":", ";", "=",
	"+", "-", "*", "/", "%", "+=", "-=", "*=", "/=", "++", "--",
	"==", "!=", "<", "<=", ">", ">=", "&&", "||", "!", "?", "@",
}

// Token is one lexical unit. Span.Start/End are UTF-8 byte offsets;
// Line/Col are 1-based. Virtual marks synthesized NLSEMI.
type Token struct {
	Kind    TokenKind
	Text    string
	Span    contract.Span
	Line    uint32
	Col     uint32
	Virtual bool
}

func canEndStatement(k TokenKind) bool {
	switch k {
	case TokIdent, TokInt, TokFloat, TokString, TokColor, TokBool, TokNil,
		TokRParen, TokRBracket, TokRBrace, TokPlusPlus, TokMinusMinus, TokReturn:
		return true
	default:
		return false
	}
}
