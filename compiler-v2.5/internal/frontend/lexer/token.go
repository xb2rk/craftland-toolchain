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

type Token struct {
	Kind Kind
	Span contract.Span
	Text string
}

func (k Kind) IsKeyword() bool { return k >= KwDefine && k <= KwNil }

func (k Kind) IsLiteral() bool {
	switch k {
	case IntLit, FloatLit, ImagLit, StringLit, RawStringLit, RuneLit, ColorLit, BoolLit, NilLit:
		return true
	default:
		return false
	}
}

// EOSCapable reports whether a token can trigger NLSEMI insertion before a newline
// (GRAMMAR §2.7).
func (k Kind) EOSCapable() bool {
	if k == Ident || k.IsLiteral() {
		return true
	}
	switch k {
	case RParen, RBracket, RBrace, PlusPlus, MinusMinus, KwBreak, KwContinue, KwReturn:
		return true
	}
	// Type/value keywords are EOS-capable per GRAMMAR §2.7 ("or a type/value keyword").
	if k.IsKeyword() {
		return true
	}
	return false
}
