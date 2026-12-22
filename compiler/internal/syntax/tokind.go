// Code generated from gen token constants (FCGLexer.tokens vocabulary). DO NOT EDIT by hand; regenerate with the V2-1 generation step and keep TestTokKindMatchesLexerVocabulary green.

package syntax

import gen "craftland/compiler/internal/parser/gen"

// TokKind is the ANTLR token type of a terminal node. Values alias the
// generated token constants so a regenerated grammar updates this table
// by construction; named constants replace bare numeric comparisons
// (e.g. the old TokType == 60 for IDENTIFIER).
type TokKind int

const (
	TokEof                  TokKind = gen.FCGParserEOF
	TokDefine               TokKind = gen.FCGParserDEFINE
	TokAlias                TokKind = gen.FCGParserALIAS
	TokEnum                 TokKind = gen.FCGParserENUM
	TokTuple                TokKind = gen.FCGParserTUPLE
	TokAbstract             TokKind = gen.FCGParserABSTRACT
	TokComponent            TokKind = gen.FCGParserCOMPONENT
	TokStruct               TokKind = gen.FCGParserSTRUCT
	TokExport               TokKind = gen.FCGParserEXPORT
	TokPartial              TokKind = gen.FCGParserPARTIAL
	TokReadonly             TokKind = gen.FCGParserREADONLY
	TokAccept               TokKind = gen.FCGParserACCEPT
	TokBridging             TokKind = gen.FCGParserBRIDGING
	TokCombine              TokKind = gen.FCGParserCOMBINE
	TokDeclare              TokKind = gen.FCGParserDECLARE
	TokElement              TokKind = gen.FCGParserELEMENT
	TokImport               TokKind = gen.FCGParserIMPORT
	TokFrom                 TokKind = gen.FCGParserFROM
	TokStatic               TokKind = gen.FCGParserSTATIC
	TokGraph                TokKind = gen.FCGParserGRAPH
	TokBind                 TokKind = gen.FCGParserBIND
	TokEvent                TokKind = gen.FCGParserEVENT
	TokFunc                 TokKind = gen.FCGParserFUNC
	TokStart                TokKind = gen.FCGParserSTART
	TokWait                 TokKind = gen.FCGParserWAIT
	TokAsync                TokKind = gen.FCGParserASYNC
	TokIf                   TokKind = gen.FCGParserIF
	TokElse                 TokKind = gen.FCGParserELSE
	TokFor                  TokKind = gen.FCGParserFOR
	TokIn                   TokKind = gen.FCGParserIN
	TokWhile                TokKind = gen.FCGParserWHILE
	TokBreak                TokKind = gen.FCGParserBREAK
	TokContinue             TokKind = gen.FCGParserCONTINUE
	TokReturn               TokKind = gen.FCGParserRETURN
	TokSwitch               TokKind = gen.FCGParserSWITCH
	TokCase                 TokKind = gen.FCGParserCASE
	TokVar                  TokKind = gen.FCGParserVAR
	TokAs                   TokKind = gen.FCGParserAS
	TokThisentity           TokKind = gen.FCGParserTHISENTITY
	TokGlobalentity         TokKind = gen.FCGParserGLOBALENTITY
	TokOut                  TokKind = gen.FCGParserOUT
	TokTypeof               TokKind = gen.FCGParserTYPEOF
	TokObject               TokKind = gen.FCGParserOBJECT
	TokType                 TokKind = gen.FCGParserTYPE
	TokBool                 TokKind = gen.FCGParserBOOL
	TokInt                  TokKind = gen.FCGParserINT
	TokInt64                TokKind = gen.FCGParserINT64
	TokFloat                TokKind = gen.FCGParserFLOAT
	TokString               TokKind = gen.FCGParserSTRING
	TokColor                TokKind = gen.FCGParserCOLOR
	TokVector2              TokKind = gen.FCGParserVECTOR2
	TokVector3              TokKind = gen.FCGParserVECTOR3
	TokQuaternion           TokKind = gen.FCGParserQUATERNION
	TokList                 TokKind = gen.FCGParserLIST
	TokMap                  TokKind = gen.FCGParserMAP
	TokLocString            TokKind = gen.FCGParserLOC_STRING
	TokEntity               TokKind = gen.FCGParserENTITY
	TokTrue                 TokKind = gen.FCGParserTRUE
	TokFalse                TokKind = gen.FCGParserFALSE
	TokNilLit               TokKind = gen.FCGParserNIL_LIT
	TokIdentifier           TokKind = gen.FCGParserIDENTIFIER
	TokLParen               TokKind = gen.FCGParserL_PAREN
	TokRParen               TokKind = gen.FCGParserR_PAREN
	TokLCurly               TokKind = gen.FCGParserL_CURLY
	TokRCurly               TokKind = gen.FCGParserR_CURLY
	TokLBracket             TokKind = gen.FCGParserL_BRACKET
	TokRBracket             TokKind = gen.FCGParserR_BRACKET
	TokComma                TokKind = gen.FCGParserCOMMA
	TokSemi                 TokKind = gen.FCGParserSEMI
	TokColon                TokKind = gen.FCGParserCOLON
	TokDot                  TokKind = gen.FCGParserDOT
	TokPlusPlus             TokKind = gen.FCGParserPLUS_PLUS
	TokMinusMinus           TokKind = gen.FCGParserMINUS_MINUS
	TokDeclareAssign        TokKind = gen.FCGParserDECLARE_ASSIGN
	TokHashtag              TokKind = gen.FCGParserHASHTAG
	TokLogicalOr            TokKind = gen.FCGParserLOGICAL_OR
	TokLogicalAnd           TokKind = gen.FCGParserLOGICAL_AND
	TokEquals               TokKind = gen.FCGParserEQUALS
	TokNotEquals            TokKind = gen.FCGParserNOT_EQUALS
	TokLess                 TokKind = gen.FCGParserLESS
	TokLessOrEquals         TokKind = gen.FCGParserLESS_OR_EQUALS
	TokGreater              TokKind = gen.FCGParserGREATER
	TokGreaterOrEquals      TokKind = gen.FCGParserGREATER_OR_EQUALS
	TokAssign               TokKind = gen.FCGParserASSIGN
	TokPlusAssign           TokKind = gen.FCGParserPLUS_ASSIGN
	TokMinusAssign          TokKind = gen.FCGParserMINUS_ASSIGN
	TokStarAssign           TokKind = gen.FCGParserSTAR_ASSIGN
	TokDivAssign            TokKind = gen.FCGParserDIV_ASSIGN
	TokModAssign            TokKind = gen.FCGParserMOD_ASSIGN
	TokAndAssign            TokKind = gen.FCGParserAND_ASSIGN
	TokXorAssign            TokKind = gen.FCGParserXOR_ASSIGN
	TokOrAssign             TokKind = gen.FCGParserOR_ASSIGN
	TokRshiftAssign         TokKind = gen.FCGParserRSHIFT_ASSIGN
	TokLshiftAssign         TokKind = gen.FCGParserLSHIFT_ASSIGN
	TokOr                   TokKind = gen.FCGParserOR
	TokDiv                  TokKind = gen.FCGParserDIV
	TokMod                  TokKind = gen.FCGParserMOD
	TokAnd                  TokKind = gen.FCGParserAND
	TokXor                  TokKind = gen.FCGParserXOR
	TokExclamation          TokKind = gen.FCGParserEXCLAMATION
	TokBitNot               TokKind = gen.FCGParserBIT_NOT
	TokPlus                 TokKind = gen.FCGParserPLUS
	TokMinus                TokKind = gen.FCGParserMINUS
	TokStar                 TokKind = gen.FCGParserSTAR
	TokDecimalLit           TokKind = gen.FCGParserDECIMAL_LIT
	TokBinaryLit            TokKind = gen.FCGParserBINARY_LIT
	TokOctalLit             TokKind = gen.FCGParserOCTAL_LIT
	TokHexLit               TokKind = gen.FCGParserHEX_LIT
	TokColorHexLit          TokKind = gen.FCGParserCOLOR_HEX_LIT
	TokFloatLit             TokKind = gen.FCGParserFLOAT_LIT
	TokDecimalFloatLit      TokKind = gen.FCGParserDECIMAL_FLOAT_LIT
	TokHexFloatLit          TokKind = gen.FCGParserHEX_FLOAT_LIT
	TokImaginaryLit         TokKind = gen.FCGParserIMAGINARY_LIT
	TokRuneLit              TokKind = gen.FCGParserRUNE_LIT
	TokByteValue            TokKind = gen.FCGParserBYTE_VALUE
	TokOctalByteValue       TokKind = gen.FCGParserOCTAL_BYTE_VALUE
	TokHexByteValue         TokKind = gen.FCGParserHEX_BYTE_VALUE
	TokLittleUValue         TokKind = gen.FCGParserLITTLE_U_VALUE
	TokBigUValue            TokKind = gen.FCGParserBIG_U_VALUE
	TokRawStringLit         TokKind = gen.FCGParserRAW_STRING_LIT
	TokInterpretedStringLit TokKind = gen.FCGParserINTERPRETED_STRING_LIT
	TokWs                   TokKind = gen.FCGParserWS
	TokComment              TokKind = gen.FCGParserCOMMENT
	TokTerminator           TokKind = gen.FCGParserTERMINATOR
	TokLineComment          TokKind = gen.FCGParserLINE_COMMENT
	TokWsNlsemi             TokKind = gen.FCGParserWS_NLSEMI
	TokCommentNlsemi        TokKind = gen.FCGParserCOMMENT_NLSEMI
	TokLineCommentNlsemi    TokKind = gen.FCGParserLINE_COMMENT_NLSEMI
	TokEos                  TokKind = gen.FCGParserEOS
	TokOther                TokKind = gen.FCGParserOTHER
)

var tokKindByName = map[string]TokKind{
	"EOF":                    TokEof,
	"DEFINE":                 TokDefine,
	"ALIAS":                  TokAlias,
	"ENUM":                   TokEnum,
	"TUPLE":                  TokTuple,
	"ABSTRACT":               TokAbstract,
	"COMPONENT":              TokComponent,
	"STRUCT":                 TokStruct,
	"EXPORT":                 TokExport,
	"PARTIAL":                TokPartial,
	"READONLY":               TokReadonly,
	"ACCEPT":                 TokAccept,
	"BRIDGING":               TokBridging,
	"COMBINE":                TokCombine,
	"DECLARE":                TokDeclare,
	"ELEMENT":                TokElement,
	"IMPORT":                 TokImport,
	"FROM":                   TokFrom,
	"STATIC":                 TokStatic,
	"GRAPH":                  TokGraph,
	"BIND":                   TokBind,
	"EVENT":                  TokEvent,
	"FUNC":                   TokFunc,
	"START":                  TokStart,
	"WAIT":                   TokWait,
	"ASYNC":                  TokAsync,
	"IF":                     TokIf,
	"ELSE":                   TokElse,
	"FOR":                    TokFor,
	"IN":                     TokIn,
	"WHILE":                  TokWhile,
	"BREAK":                  TokBreak,
	"CONTINUE":               TokContinue,
	"RETURN":                 TokReturn,
	"SWITCH":                 TokSwitch,
	"CASE":                   TokCase,
	"VAR":                    TokVar,
	"AS":                     TokAs,
	"THISENTITY":             TokThisentity,
	"GLOBALENTITY":           TokGlobalentity,
	"OUT":                    TokOut,
	"TYPEOF":                 TokTypeof,
	"OBJECT":                 TokObject,
	"TYPE":                   TokType,
	"BOOL":                   TokBool,
	"INT":                    TokInt,
	"INT64":                  TokInt64,
	"FLOAT":                  TokFloat,
	"STRING":                 TokString,
	"COLOR":                  TokColor,
	"VECTOR2":                TokVector2,
	"VECTOR3":                TokVector3,
	"QUATERNION":             TokQuaternion,
	"LIST":                   TokList,
	"MAP":                    TokMap,
	"LOC_STRING":             TokLocString,
	"ENTITY":                 TokEntity,
	"TRUE":                   TokTrue,
	"FALSE":                  TokFalse,
	"NIL_LIT":                TokNilLit,
	"IDENTIFIER":             TokIdentifier,
	"L_PAREN":                TokLParen,
	"R_PAREN":                TokRParen,
	"L_CURLY":                TokLCurly,
	"R_CURLY":                TokRCurly,
	"L_BRACKET":              TokLBracket,
	"R_BRACKET":              TokRBracket,
	"COMMA":                  TokComma,
	"SEMI":                   TokSemi,
	"COLON":                  TokColon,
	"DOT":                    TokDot,
	"PLUS_PLUS":              TokPlusPlus,
	"MINUS_MINUS":            TokMinusMinus,
	"DECLARE_ASSIGN":         TokDeclareAssign,
	"HASHTAG":                TokHashtag,
	"LOGICAL_OR":             TokLogicalOr,
	"LOGICAL_AND":            TokLogicalAnd,
	"EQUALS":                 TokEquals,
	"NOT_EQUALS":             TokNotEquals,
	"LESS":                   TokLess,
	"LESS_OR_EQUALS":         TokLessOrEquals,
	"GREATER":                TokGreater,
	"GREATER_OR_EQUALS":      TokGreaterOrEquals,
	"ASSIGN":                 TokAssign,
	"PLUS_ASSIGN":            TokPlusAssign,
	"MINUS_ASSIGN":           TokMinusAssign,
	"STAR_ASSIGN":            TokStarAssign,
	"DIV_ASSIGN":             TokDivAssign,
	"MOD_ASSIGN":             TokModAssign,
	"AND_ASSIGN":             TokAndAssign,
	"XOR_ASSIGN":             TokXorAssign,
	"OR_ASSIGN":              TokOrAssign,
	"RSHIFT_ASSIGN":          TokRshiftAssign,
	"LSHIFT_ASSIGN":          TokLshiftAssign,
	"OR":                     TokOr,
	"DIV":                    TokDiv,
	"MOD":                    TokMod,
	"AND":                    TokAnd,
	"XOR":                    TokXor,
	"EXCLAMATION":            TokExclamation,
	"BIT_NOT":                TokBitNot,
	"PLUS":                   TokPlus,
	"MINUS":                  TokMinus,
	"STAR":                   TokStar,
	"DECIMAL_LIT":            TokDecimalLit,
	"BINARY_LIT":             TokBinaryLit,
	"OCTAL_LIT":              TokOctalLit,
	"HEX_LIT":                TokHexLit,
	"COLOR_HEX_LIT":          TokColorHexLit,
	"FLOAT_LIT":              TokFloatLit,
	"DECIMAL_FLOAT_LIT":      TokDecimalFloatLit,
	"HEX_FLOAT_LIT":          TokHexFloatLit,
	"IMAGINARY_LIT":          TokImaginaryLit,
	"RUNE_LIT":               TokRuneLit,
	"BYTE_VALUE":             TokByteValue,
	"OCTAL_BYTE_VALUE":       TokOctalByteValue,
	"HEX_BYTE_VALUE":         TokHexByteValue,
	"LITTLE_U_VALUE":         TokLittleUValue,
	"BIG_U_VALUE":            TokBigUValue,
	"RAW_STRING_LIT":         TokRawStringLit,
	"INTERPRETED_STRING_LIT": TokInterpretedStringLit,
	"WS":                     TokWs,
	"COMMENT":                TokComment,
	"TERMINATOR":             TokTerminator,
	"LINE_COMMENT":           TokLineComment,
	"WS_NLSEMI":              TokWsNlsemi,
	"COMMENT_NLSEMI":         TokCommentNlsemi,
	"LINE_COMMENT_NLSEMI":    TokLineCommentNlsemi,
	"EOS":                    TokEos,
	"OTHER":                  TokOther,
}

// TokKindByName returns the TokKind named by a lexer token name
// (the NAME form in FCGLexer.tokens, e.g. IDENTIFIER) and whether
// that name exists in the vocabulary.
func TokKindByName(name string) (TokKind, bool) {
	k, ok := tokKindByName[name]
	return k, ok
}
