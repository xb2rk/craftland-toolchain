package lexer

import "craftland/compiler/internal/contract"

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

type keywordDef struct {
	kind Kind
	text string
}

// keywordDefs is the single source of truth for keyword spellings.
var keywordDefs = []keywordDef{
	{KwDefine, "define"},
	{KwAlias, "alias"},
	{KwEnum, "enum"},
	{KwTuple, "tuple"},
	{KwAbstract, "abstract"},
	{KwComponent, "component"},
	{KwStruct, "struct"},
	{KwExport, "export"},
	{KwPartial, "partial"},
	{KwReadonly, "readonly"},
	{KwAccept, "accept"},
	{KwBridging, "bridging"},
	{KwCombine, "combine"},
	{KwDeclare, "declare"},
	{KwElement, "element"},
	{KwImport, "import"},
	{KwFrom, "from"},
	{KwStatic, "static"},
	{KwGraph, "graph"},
	{KwBind, "bind"},
	{KwEvent, "event"},
	{KwFunc, "func"},
	{KwStart, "start"},
	{KwWait, "wait"},
	{KwAsync, "async"},
	{KwIf, "if"},
	{KwElse, "else"},
	{KwFor, "for"},
	{KwIn, "in"},
	{KwWhile, "while"},
	{KwBreak, "break"},
	{KwContinue, "continue"},
	{KwReturn, "return"},
	{KwSwitch, "switch"},
	{KwCase, "case"},
	{KwDefault, "default"},
	{KwVar, "var"},
	{KwAs, "as"},
	{KwThisEntity, "thisEntity"},
	{KwGlobalEntity, "globalEntity"},
	{KwOut, "out"},
	{KwTypeof, "typeof"},
	{KwObject, "object"},
	{KwType, "Type"},
	{KwBool, "bool"},
	{KwInt, "int"},
	{KwInt64, "int64"},
	{KwFloat, "float"},
	{KwString, "string"},
	{KwColor, "Color"},
	{KwVector2, "Vector2"},
	{KwVector3, "Vector3"},
	{KwQuaternion, "Quaternion"},
	{KwList, "List"},
	{KwMap, "Map"},
	{KwLocString, "LocString"},
	{KwEntity, "entity"},
	{KwTrue, "true"},
	{KwFalse, "false"},
	{KwNil, "nil"},
}

// kindTextDef binds a non-keyword Kind to its canonical spelling.
type kindTextDef struct {
	kind Kind
	text string
}

// nonKeywordText is the single spelling table for every non-keyword
// kind. Kind.String and nothing else reads spellings from here or
// from keywordDefs; the previous V3 layout kept a second switch in
// String() spelling the same operators again, free to drift.
var nonKeywordText = []kindTextDef{
	{Invalid, "invalid"},
	{EOF, "EOF"},
	{EOS, "EOS"},
	{Ident, "identifier"},
	{IntLit, "integer"},
	{FloatLit, "float"},
	{ImagLit, "imaginary"},
	{StringLit, "string"},
	{RawStringLit, "raw string"},
	{RuneLit, "rune"},
	{ColorLit, "color"},
	{BoolLit, "bool"},
	{NilLit, "nil"},
	{LParen, "("},
	{RParen, ")"},
	{LBrace, "{"},
	{RBrace, "}"},
	{LBracket, "["},
	{RBracket, "]"},
	{Comma, ","},
	{Semi, ";"},
	{Colon, ":"},
	{Dot, "."},
	{Hash, "#"},
	{Assign, "="},
	{Define, ":="},
	{Eq, "=="},
	{Neq, "!="},
	{Lt, "<"},
	{Lte, "<="},
	{Gt, ">"},
	{Gte, ">="},
	{Plus, "+"},
	{Minus, "-"},
	{Star, "*"},
	{Slash, "/"},
	{Percent, "%"},
	{Amp, "&"},
	{Pipe, "|"},
	{Caret, "^"},
	{Bang, "!"},
	{Tilde, "~"},
	{AndAnd, "&&"},
	{OrOr, "||"},
	{PlusPlus, "++"},
	{MinusMinus, "--"},
	{PlusEq, "+="},
	{MinusEq, "-="},
	{StarEq, "*="},
	{SlashEq, "/="},
	{PercentEq, "%="},
	{AmpEq, "&="},
	{CaretEq, "^="},
	{PipeEq, "|="},
	{ShlEq, "<<="},
	{ShrEq, ">>="},
}

// kindText is the one spelling table indexed by Kind, built once
// from keywordDefs and nonKeywordText. Kind values are dense iota
// starting at Invalid, bounded well under 256.
var kindText = func() [256]string {
	var t [256]string
	for _, d := range keywordDefs {
		t[d.kind] = d.text
	}
	for _, d := range nonKeywordText {
		t[d.kind] = d.text
	}
	return t
}()

var keywordKind = func() map[string]Kind {
	m := make(map[string]Kind, len(keywordDefs))
	for _, d := range keywordDefs {
		m[d.text] = d.kind
	}
	return m
}()

// LookupKeyword resolves an identifier spelling to a keyword kind.
func LookupKeyword(s string) (Kind, bool) {
	k, ok := keywordKind[s]
	return k, ok
}

// KeywordText returns the canonical spelling for a keyword kind.
func KeywordText(k Kind) (string, bool) {
	if !k.IsKeyword() {
		return "", false
	}
	s := kindText[k]
	return s, s != ""
}

// String returns the canonical spelling of a token kind for diagnostics.
func (k Kind) String() string {
	if int(k) < len(kindText) {
		if s := kindText[k]; s != "" {
			return s
		}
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
