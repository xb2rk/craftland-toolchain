package syntax

import "craftland/compiler-v2/internal/diag"

// TokenKind is a closed set of lexical token kinds.
// Using a typed enum (not raw strings/ints) keeps parser switches explicit and
// makes "unsupported token" failures honest.
type TokenKind uint8

const (
	TokEOF TokenKind = iota
	TokError

	TokIdent
	TokInt
	TokFloat
	TokString

	TokLBrace // {
	TokRBrace // }
	TokLParen // (
	TokRParen // )
	TokLBracket // [
	TokRBracket // ]
	TokComma  // ,
	TokDot    // .
	TokColon  // :
	TokEq     // =
	TokEqEq   // ==
	TokBangEq // !=
	TokBang   // !
	TokLt     // <
	TokLe     // <=
	TokGt     // >
	TokGe     // >=
	TokPlus   // +
	TokMinus  // -
	TokStar   // *
	TokPipe   // |
	TokAmp    // &

	// Keywords. Keeping them as distinct kinds makes the parser readable and
	// avoids string comparisons in hot paths.
	TokImport
	TokAs
	TokStatic
	TokGraph
	TokAlias
	TokComponent
	TokEnum
	TokAbstract
	TokFunc
	TokVar
	TokReturn
	TokTrue
	TokFalse
	TokNil
	TokIf
	TokElse
	TokWhile
	TokFor
	TokBreak
	TokContinue
)

func (k TokenKind) String() string {
	switch k {
	case TokEOF:
		return "EOF"
	case TokError:
		return "error"
	case TokIdent:
		return "ident"
	case TokInt:
		return "int"
	case TokFloat:
		return "float"
	case TokString:
		return "string"
	case TokLBrace:
		return "{"
	case TokRBrace:
		return "}"
	case TokLParen:
		return "("
	case TokRParen:
		return ")"
	case TokLBracket:
		return "["
	case TokRBracket:
		return "]"
	case TokComma:
		return ","
	case TokDot:
		return "."
	case TokColon:
		return ":"
	case TokEq:
		return "="
	case TokEqEq:
		return "=="
	case TokBangEq:
		return "!="
	case TokBang:
		return "!"
	case TokLt:
		return "<"
	case TokLe:
		return "<="
	case TokGt:
		return ">"
	case TokGe:
		return ">="
	case TokPlus:
		return "+"
	case TokMinus:
		return "-"
	case TokStar:
		return "*"
	case TokPipe:
		return "|"
	case TokAmp:
		return "&"
	case TokImport:
		return "import"
	case TokAs:
		return "as"
	case TokStatic:
		return "static"
	case TokGraph:
		return "graph"
	case TokAlias:
		return "alias"
	case TokComponent:
		return "component"
	case TokEnum:
		return "enum"
	case TokAbstract:
		return "abstract"
	case TokFunc:
		return "func"
	case TokVar:
		return "var"
	case TokReturn:
		return "return"
	case TokTrue:
		return "true"
	case TokFalse:
		return "false"
	case TokNil:
		return "nil"
	case TokIf:
		return "if"
	case TokElse:
		return "else"
	case TokWhile:
		return "while"
	case TokFor:
		return "for"
	case TokBreak:
		return "break"
	case TokContinue:
		return "continue"
	default:
		return "token(?)"
	}
}

// Token is a single lexical item.
// Pos carries the source identity so diagnostics never guess which file a token
// came from.
type Token struct {
	Kind TokenKind
	Text string
	Pos  diag.Pos
}

// keywords maps literal spellings to their keyword kind.
// This is the single source of truth for keyword recognition.
var keywords = map[string]TokenKind{
	"import": TokImport,
	"as":     TokAs,
	"static": TokStatic,
	"graph":     TokGraph,
	"alias":     TokAlias,
	"component": TokComponent,
	"enum":      TokEnum,
	"abstract":  TokAbstract,
	"func":   TokFunc,
	"var":    TokVar,
	"return": TokReturn,
	"true":   TokTrue,
	"false":  TokFalse,
	"nil":      TokNil,
	"if":       TokIf,
	"else":     TokElse,
	"while":    TokWhile,
	"for":      TokFor,
	"break":    TokBreak,
	"continue": TokContinue,
}
