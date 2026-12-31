// Code generated from parser ruleNames order and gen rule indexes. DO NOT EDIT by hand; regenerate with the V2-1 generation step and keep TestKindMatchesRuleNames green.

package syntax

import "strconv"

// Kind identifies a grammar rule node. Values are the ANTLR rule indexes
// assigned by the generated parser, so a builder can convert
// GetRuleIndex() directly. KindNone (-1) marks terminal nodes and
// KindError (-2) marks nodes the builder could not classify (see Build).
type Kind int

const (
	KindNone  Kind = -1
	KindError Kind = -2
)

const (
	KindSourceFile                  Kind = 0   // sourceFile
	KindHeaderFile                  Kind = 1   // headerFile
	KindHeaderDecl                  Kind = 2   // headerDecl
	KindDefineType                  Kind = 3   // defineType
	KindDefineTypeHeader            Kind = 4   // defineTypeHeader
	KindDefineFuncPointType         Kind = 5   // defineFuncPointType
	KindDecoratorForTypeDecl        Kind = 6   // decoratorForTypeDecl
	KindDecoratorCustomDecl         Kind = 7   // decoratorCustomDecl
	KindDecoratorAcceptDecl         Kind = 8   // decoratorAcceptDecl
	KindDecoratorElementDecl        Kind = 9   // decoratorElementDecl
	KindDecoratorForAliasDecl       Kind = 10  // decoratorForAliasDecl
	KindDefineAlias                 Kind = 11  // defineAlias
	KindDefineAliasHeader           Kind = 12  // defineAliasHeader
	KindAliasStmt                   Kind = 13  // aliasStmt
	KindDecoratorForEnumDecl        Kind = 14  // decoratorForEnumDecl
	KindDefineEnum                  Kind = 15  // defineEnum
	KindDefineEnumHeader            Kind = 16  // defineEnumHeader
	KindEnumBlock                   Kind = 17  // enumBlock
	KindDefineTuple                 Kind = 18  // defineTuple
	KindTupleBlock                  Kind = 19  // tupleBlock
	KindDecoratorForEnumElementDecl Kind = 20  // decoratorForEnumElementDecl
	KindEnumStmtDecl                Kind = 21  // enumStmtDecl
	KindEnumStmt                    Kind = 22  // enumStmt
	KindDecoratorForComponentDecl   Kind = 23  // decoratorForComponentDecl
	KindDecoratorBridgingDecl       Kind = 24  // decoratorBridgingDecl
	KindDecoratorCombineDecl        Kind = 25  // decoratorCombineDecl
	KindDefineComponent             Kind = 26  // defineComponent
	KindDefineComponentHeader       Kind = 27  // defineComponentHeader
	KindComponentDecl               Kind = 28  // componentDecl
	KindComponentFieldDecl          Kind = 29  // componentFieldDecl
	KindComponentBlockDecl          Kind = 30  // componentBlockDecl
	KindDecoratorForFuncDecl        Kind = 31  // decoratorForFuncDecl
	KindDefineFunc                  Kind = 32  // defineFunc
	KindFuncHeaderDecl              Kind = 33  // funcHeaderDecl
	KindAnonFuncHeaderDecl          Kind = 34  // anonFuncHeaderDecl
	KindDecoratorForEventDecl       Kind = 35  // decoratorForEventDecl
	KindDefineEvent                 Kind = 36  // defineEvent
	KindEventHeaderDecl             Kind = 37  // eventHeaderDecl
	KindDefineGraph                 Kind = 38  // defineGraph
	KindDecoratorForGraph           Kind = 39  // decoratorForGraph
	KindDeclareGraph                Kind = 40  // declareGraph
	KindDeclareGraphBlock           Kind = 41  // declareGraphBlock
	KindDeclareGraphDefProp         Kind = 42  // declareGraphDefProp
	KindDeclareGraphDefFunc         Kind = 43  // declareGraphDefFunc
	KindGraphFile                   Kind = 44  // graphFile
	KindImportDecl                  Kind = 45  // importDecl
	KindImportFile                  Kind = 46  // importFile
	KindImportPartFile              Kind = 47  // importPartFile
	KindGraphDecl                   Kind = 48  // graphDecl
	KindGraphBlock                  Kind = 49  // graphBlock
	KindGraphElementList            Kind = 50  // graphElementList
	KindDecoratorForFieldDecl       Kind = 51  // decoratorForFieldDecl
	KindDecoratorReadOnlyDecl       Kind = 52  // decoratorReadOnlyDecl
	KindPropertyDecl                Kind = 53  // propertyDecl
	KindFieldDecl                   Kind = 54  // fieldDecl
	KindIdentLiteralValue           Kind = 55  // identLiteralValue
	KindAnonFuncDecl                Kind = 56  // anonFuncDecl
	KindFuncDecl                    Kind = 57  // funcDecl
	KindEventDecl                   Kind = 58  // eventDecl
	KindEventListenHeaderDecl       Kind = 59  // eventListenHeaderDecl
	KindSignature                   Kind = 60  // signature
	KindResult                      Kind = 61  // result
	KindParametersWithOut           Kind = 62  // parametersWithOut
	KindParameterWithOutDecl        Kind = 63  // parameterWithOutDecl
	KindOutVar                      Kind = 64  // outVar
	KindParameters                  Kind = 65  // parameters
	KindParameterDecl               Kind = 66  // parameterDecl
	KindCodeBlock                   Kind = 67  // codeBlock
	KindStatementList               Kind = 68  // statementList
	KindStatement                   Kind = 69  // statement
	KindReturnStmt                  Kind = 70  // returnStmt
	KindBreakStmt                   Kind = 71  // breakStmt
	KindContinueStmt                Kind = 72  // continueStmt
	KindExpressionStmt              Kind = 73  // expressionStmt
	KindIfStmt                      Kind = 74  // ifStmt
	KindIfBranchStmt                Kind = 75  // ifBranchStmt
	KindElseBranchStmt              Kind = 76  // elseBranchStmt
	KindElseIfBranchStmt            Kind = 77  // elseIfBranchStmt
	KindForExpression               Kind = 78  // forExpression
	KindForExpressionStmt           Kind = 79  // forExpressionStmt
	KindForStmt                     Kind = 80  // forStmt
	KindForClause                   Kind = 81  // forClause
	KindRangeClause                 Kind = 82  // rangeClause
	KindWhileStmt                   Kind = 83  // whileStmt
	KindLocalVarDecl                Kind = 84  // localVarDecl
	KindVarSelfModify               Kind = 85  // varSelfModify
	KindVarModify                   Kind = 86  // varModify
	KindFuncPointModify             Kind = 87  // funcPointModify
	KindFuncCallStatement           Kind = 88  // funcCallStatement
	KindExpressionBitShiftOp        Kind = 89  // expressionBitShiftOp
	KindExpression                  Kind = 90  // expression
	KindPrimaryExpr                 Kind = 91  // primaryExpr
	KindIndex                       Kind = 92  // index
	KindOutVarArgExpr               Kind = 93  // outVarArgExpr
	KindOperand                     Kind = 94  // operand
	KindTypeofExpr                  Kind = 95  // typeofExpr
	KindLiteralList                 Kind = 96  // literalList
	KindColorV                      Kind = 97  // colorV
	KindVectorV                     Kind = 98  // vectorV
	KindListV                       Kind = 99  // listV
	KindListT                       Kind = 100 // listT
	KindTupleV                      Kind = 101 // tupleV
	KindTupleLiteralType            Kind = 102 // tupleLiteralType
	KindTupleNamedFieldList         Kind = 103 // tupleNamedFieldList
	KindTupleNamedField             Kind = 104 // tupleNamedField
	KindMapV                        Kind = 105 // mapV
	KindMapLiteralList              Kind = 106 // mapLiteralList
	KindMapLiteralListItem          Kind = 107 // mapLiteralListItem
	KindMapT                        Kind = 108 // mapT
	KindEntityT                     Kind = 109 // entityT
	KindLocStrV                     Kind = 110 // locStrV
	KindDomainType                  Kind = 111 // domainType
	KindType                        Kind = 112 // type_
	KindTypeReservedWord            Kind = 113 // typeReservedWord
	KindGeneralIdentifierToken      Kind = 114 // general_identifier_token
	KindTypeNotReservedWord         Kind = 115 // typeNotReservedWord
	KindQualifiedIdent              Kind = 116 // qualifiedIdent
	KindBasicLit                    Kind = 117 // basicLit
	KindNil                         Kind = 118 // nil_
	KindBoolV                       Kind = 119 // boolV
	KindInteger                     Kind = 120 // integer
	KindFloat                       Kind = 121 // float_
	KindString                      Kind = 122 // string_
	KindEos                         Kind = 123 // eos
	KindCount                            = 124
)

var kindNames = []string{"sourceFile", "headerFile", "headerDecl", "defineType", "defineTypeHeader", "defineFuncPointType", "decoratorForTypeDecl", "decoratorCustomDecl", "decoratorAcceptDecl", "decoratorElementDecl", "decoratorForAliasDecl", "defineAlias", "defineAliasHeader", "aliasStmt", "decoratorForEnumDecl", "defineEnum", "defineEnumHeader", "enumBlock", "defineTuple", "tupleBlock", "decoratorForEnumElementDecl", "enumStmtDecl", "enumStmt", "decoratorForComponentDecl", "decoratorBridgingDecl", "decoratorCombineDecl", "defineComponent", "defineComponentHeader", "componentDecl", "componentFieldDecl", "componentBlockDecl", "decoratorForFuncDecl", "defineFunc", "funcHeaderDecl", "anonFuncHeaderDecl", "decoratorForEventDecl", "defineEvent", "eventHeaderDecl", "defineGraph", "decoratorForGraph", "declareGraph", "declareGraphBlock", "declareGraphDefProp", "declareGraphDefFunc", "graphFile", "importDecl", "importFile", "importPartFile", "graphDecl", "graphBlock", "graphElementList", "decoratorForFieldDecl", "decoratorReadOnlyDecl", "propertyDecl", "fieldDecl", "identLiteralValue", "anonFuncDecl", "funcDecl", "eventDecl", "eventListenHeaderDecl", "signature", "result", "parametersWithOut", "parameterWithOutDecl", "outVar", "parameters", "parameterDecl", "codeBlock", "statementList", "statement", "returnStmt", "breakStmt", "continueStmt", "expressionStmt", "ifStmt", "ifBranchStmt", "elseBranchStmt", "elseIfBranchStmt", "forExpression", "forExpressionStmt", "forStmt", "forClause", "rangeClause", "whileStmt", "localVarDecl", "varSelfModify", "varModify", "funcPointModify", "funcCallStatement", "expressionBitShiftOp", "expression", "primaryExpr", "index", "outVarArgExpr", "operand", "typeofExpr", "literalList", "colorV", "vectorV", "listV", "listT", "tupleV", "tupleLiteralType", "tupleNamedFieldList", "tupleNamedField", "mapV", "mapLiteralList", "mapLiteralListItem", "mapT", "entityT", "locStrV", "domainType", "type_", "typeReservedWord", "general_identifier_token", "typeNotReservedWord", "qualifiedIdent", "basicLit", "nil_", "boolV", "integer", "float_", "string_", "eos"}

// String returns the grammar rule name for a rule Kind, none/error
// for the sentinels, or a numeric fallback for out-of-range values.
func (k Kind) String() string {
	switch k {
	case KindNone:
		return "none"
	case KindError:
		return "error"
	}
	if k >= 0 && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "Kind(" + strconv.Itoa(int(k)) + ")"
}
