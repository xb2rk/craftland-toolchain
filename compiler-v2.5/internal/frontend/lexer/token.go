package lexer

import "craftland/compiler-v2.5/internal/contract"

// Kind is a typed lexical token kind.
type Kind uint16

const (
	Invalid Kind = iota
	EOF
	EOS // statement boundary (semicolon or NLSEMI-inserted)

	Ident
	IntLit
	FloatLit
	ImagLit
	StringLit
	RawStringLit
	RuneLit
	ColorLit
	BoolLit
	NilLit

	// Keywords (canonical spellings from GRAMMAR §2.4)
	KwDefine
	KwAlias
	KwEnum
	KwTuple
	KwAbstract
	KwComponent
	KwStruct
	KwExport
	KwPartial
	KwReadonly
	KwAccept
	KwBridging
	KwCombine
	KwDeclare
	KwElement
	KwImport
	KwFrom
	KwStatic
	KwGraph
	KwBind
	KwEvent
	KwFunc
	KwStart
	KwWait
	KwAsync
	KwIf
	KwElse
	KwFor
	KwIn
	KwWhile
	KwBreak
	KwContinue
	KwReturn
	KwSwitch
	KwCase
	KwDefault
	KwVar
	KwAs
	KwThisEntity
	KwGlobalEntity
	KwOut
	KwTypeof
	KwObject
	KwType
	KwBool
	KwInt
	KwInt64
	KwFloat
	KwString
	KwColor
	KwVector2
	KwVector3
	KwQuaternion
	KwList
	KwMap
	KwLocString
	KwEntity
	KwTrue
	KwFalse
	KwNil

	// Operators / punctuators
	LParen
	RParen
	LBrace
	RBrace
	LBracket
	RBracket
	Comma
	Semi
	Colon
	Dot
	Hash

	Assign     // =
	Define     // :=
	Eq         // ==
	Neq        // !=
	Lt         // <
	Lte        // <=
	Gt         // >
	Gte        // >=
	Plus       // +
	Minus      // -
	Star       // *
	Slash      // /
	Percent    // %
	Amp        // &
	Pipe       // |
	Caret      // ^
	Bang       // !
	Tilde      // ~
	AndAnd     // &&
	OrOr       // ||
	PlusPlus   // ++
	MinusMinus // --
	PlusEq     // +=
	MinusEq    // -=
	StarEq     // *=
	SlashEq    // /=
	PercentEq  // %=
	AmpEq      // &=
	CaretEq    // ^=
	PipeEq     // |=
	ShlEq      // <<=
	ShrEq      // >>=
)

// Token is one lexical unit with its source span and exact spelling.
type Token struct {
	Kind Kind
	Span contract.Span
	Text string
}

// String returns the canonical spelling of a token kind for diagnostics.
func (k Kind) String() string {
	switch k {
	case Invalid:
		return "invalid"
	case EOF:
		return "EOF"
	case EOS:
		return "EOS"
	case Ident:
		return "identifier"
	case IntLit:
		return "integer"
	case FloatLit:
		return "float"
	case ImagLit:
		return "imaginary"
	case StringLit:
		return "string"
	case RawStringLit:
		return "raw string"
	case RuneLit:
		return "rune"
	case ColorLit:
		return "color"
	case BoolLit:
		return "bool"
	case NilLit:
		return "nil"
	case KwDefine:
		return "define"
	case KwAlias:
		return "alias"
	case KwEnum:
		return "enum"
	case KwTuple:
		return "tuple"
	case KwAbstract:
		return "abstract"
	case KwComponent:
		return "component"
	case KwStruct:
		return "struct"
	case KwExport:
		return "export"
	case KwPartial:
		return "partial"
	case KwReadonly:
		return "readonly"
	case KwAccept:
		return "accept"
	case KwBridging:
		return "bridging"
	case KwCombine:
		return "combine"
	case KwDeclare:
		return "declare"
	case KwElement:
		return "element"
	case KwImport:
		return "import"
	case KwFrom:
		return "from"
	case KwStatic:
		return "static"
	case KwGraph:
		return "graph"
	case KwBind:
		return "bind"
	case KwEvent:
		return "event"
	case KwFunc:
		return "func"
	case KwStart:
		return "start"
	case KwWait:
		return "wait"
	case KwAsync:
		return "async"
	case KwIf:
		return "if"
	case KwElse:
		return "else"
	case KwFor:
		return "for"
	case KwIn:
		return "in"
	case KwWhile:
		return "while"
	case KwBreak:
		return "break"
	case KwContinue:
		return "continue"
	case KwReturn:
		return "return"
	case KwSwitch:
		return "switch"
	case KwCase:
		return "case"
	case KwDefault:
		return "default"
	case KwVar:
		return "var"
	case KwAs:
		return "as"
	case KwThisEntity:
		return "thisEntity"
	case KwGlobalEntity:
		return "globalEntity"
	case KwOut:
		return "out"
	case KwTypeof:
		return "typeof"
	case KwObject:
		return "object"
	case KwType:
		return "Type"
	case KwBool:
		return "bool"
	case KwInt:
		return "int"
	case KwInt64:
		return "int64"
	case KwFloat:
		return "float"
	case KwString:
		return "string"
	case KwColor:
		return "Color"
	case KwVector2:
		return "Vector2"
	case KwVector3:
		return "Vector3"
	case KwQuaternion:
		return "Quaternion"
	case KwList:
		return "List"
	case KwMap:
		return "Map"
	case KwLocString:
		return "LocString"
	case KwEntity:
		return "entity"
	case KwTrue:
		return "true"
	case KwFalse:
		return "false"
	case KwNil:
		return "nil"
	case LParen:
		return "("
	case RParen:
		return ")"
	case LBrace:
		return "{"
	case RBrace:
		return "}"
	case LBracket:
		return "["
	case RBracket:
		return "]"
	case Comma:
		return ","
	case Semi:
		return ";"
	case Colon:
		return ":"
	case Dot:
		return "."
	case Hash:
		return "#"
	case Assign:
		return "="
	case Define:
		return ":="
	case Eq:
		return "=="
	case Neq:
		return "!="
	case Lt:
		return "<"
	case Lte:
		return "<="
	case Gt:
		return ">"
	case Gte:
		return ">="
	case Plus:
		return "+"
	case Minus:
		return "-"
	case Star:
		return "*"
	case Slash:
		return "/"
	case Percent:
		return "%"
	case Amp:
		return "&"
	case Pipe:
		return "|"
	case Caret:
		return "^"
	case Bang:
		return "!"
	case Tilde:
		return "~"
	case AndAnd:
		return "&&"
	case OrOr:
		return "||"
	case PlusPlus:
		return "++"
	case MinusMinus:
		return "--"
	case PlusEq:
		return "+="
	case MinusEq:
		return "-="
	case StarEq:
		return "*="
	case SlashEq:
		return "/="
	case PercentEq:
		return "%="
	case AmpEq:
		return "&="
	case CaretEq:
		return "^="
	case PipeEq:
		return "|="
	case ShlEq:
		return "<<="
	case ShrEq:
		return ">>="
	}
	return "unknown token"
}

func (k Kind) IsKeyword() bool { return k >= KwDefine && k <= KwNil }

// IsLiteral reports whether k is an atomic literal token kind.
func (k Kind) IsLiteral() bool {
	switch k {
	case IntLit, FloatLit, ImagLit, StringLit, RawStringLit, RuneLit, ColorLit, BoolLit, NilLit:
		return true
	default:
		return false
	}
}

// EOSCapable reports whether emitting this token arms NLSEMI insertion
// before a following line terminator (GRAMMAR §2.7). The set mirrors the
// V1 hand lexer's MODE1-after table (lexer_hand.go mode1After): break,
// continue, return, thisEntity/globalEntity, the type/value keywords,
// identifiers, literals, `)`, `]`, `}`, `++`, `--`, and `>` (the V1
// asymmetry: `<` does not arm, `>` does). Other keywords and operators
// do not arm, so a newline after them is plain whitespace.
func (k Kind) EOSCapable() bool {
	if k == Ident || k.IsLiteral() {
		return true
	}
	switch k {
	case RParen, RBracket, RBrace, PlusPlus, MinusMinus, Gt,
		KwBreak, KwContinue, KwReturn, KwThisEntity, KwGlobalEntity,
		KwObject, KwType, KwBool, KwInt, KwInt64, KwFloat, KwString,
		KwColor, KwVector2, KwVector3, KwQuaternion, KwList, KwMap,
		KwLocString, KwEntity:
		return true
	}
	return false
}
