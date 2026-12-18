// Code generated from FCGParser.g4 by ANTLR 4.9.3. DO NOT EDIT.

package gen // FCGParser

import "craftland/compiler/internal/compiler/parser/antlr"

// BaseFCGParserListener is a complete listener for a parse tree produced by FCGParser.
type BaseFCGParserListener struct{}

var _ FCGParserListener = &BaseFCGParserListener{}

// VisitTerminal is called when a terminal node is visited.
func (s *BaseFCGParserListener) VisitTerminal(node antlr.TerminalNode) {}

// VisitErrorNode is called when an error node is visited.
func (s *BaseFCGParserListener) VisitErrorNode(node antlr.ErrorNode) {}

// EnterEveryRule is called when any rule is entered.
func (s *BaseFCGParserListener) EnterEveryRule(ctx antlr.ParserRuleContext) {}

// ExitEveryRule is called when any rule is exited.
func (s *BaseFCGParserListener) ExitEveryRule(ctx antlr.ParserRuleContext) {}

// EnterSourceFile is called when production sourceFile is entered.
func (s *BaseFCGParserListener) EnterSourceFile(ctx *SourceFileContext) {}

// ExitSourceFile is called when production sourceFile is exited.
func (s *BaseFCGParserListener) ExitSourceFile(ctx *SourceFileContext) {}

// EnterHeaderFile is called when production headerFile is entered.
func (s *BaseFCGParserListener) EnterHeaderFile(ctx *HeaderFileContext) {}

// ExitHeaderFile is called when production headerFile is exited.
func (s *BaseFCGParserListener) ExitHeaderFile(ctx *HeaderFileContext) {}

// EnterHeaderDecl is called when production headerDecl is entered.
func (s *BaseFCGParserListener) EnterHeaderDecl(ctx *HeaderDeclContext) {}

// ExitHeaderDecl is called when production headerDecl is exited.
func (s *BaseFCGParserListener) ExitHeaderDecl(ctx *HeaderDeclContext) {}

// EnterDefineType is called when production defineType is entered.
func (s *BaseFCGParserListener) EnterDefineType(ctx *DefineTypeContext) {}

// ExitDefineType is called when production defineType is exited.
func (s *BaseFCGParserListener) ExitDefineType(ctx *DefineTypeContext) {}

// EnterDefineTypeHeader is called when production defineTypeHeader is entered.
func (s *BaseFCGParserListener) EnterDefineTypeHeader(ctx *DefineTypeHeaderContext) {}

// ExitDefineTypeHeader is called when production defineTypeHeader is exited.
func (s *BaseFCGParserListener) ExitDefineTypeHeader(ctx *DefineTypeHeaderContext) {}

// EnterDefineFuncPointType is called when production defineFuncPointType is entered.
func (s *BaseFCGParserListener) EnterDefineFuncPointType(ctx *DefineFuncPointTypeContext) {}

// ExitDefineFuncPointType is called when production defineFuncPointType is exited.
func (s *BaseFCGParserListener) ExitDefineFuncPointType(ctx *DefineFuncPointTypeContext) {}

// EnterDecoratorForTypeDecl is called when production decoratorForTypeDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForTypeDecl(ctx *DecoratorForTypeDeclContext) {}

// ExitDecoratorForTypeDecl is called when production decoratorForTypeDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForTypeDecl(ctx *DecoratorForTypeDeclContext) {}

// EnterDecoratorCustomDecl is called when production decoratorCustomDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorCustomDecl(ctx *DecoratorCustomDeclContext) {}

// ExitDecoratorCustomDecl is called when production decoratorCustomDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorCustomDecl(ctx *DecoratorCustomDeclContext) {}

// EnterDecoratorAcceptDecl is called when production decoratorAcceptDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorAcceptDecl(ctx *DecoratorAcceptDeclContext) {}

// ExitDecoratorAcceptDecl is called when production decoratorAcceptDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorAcceptDecl(ctx *DecoratorAcceptDeclContext) {}

// EnterDecoratorElementDecl is called when production decoratorElementDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorElementDecl(ctx *DecoratorElementDeclContext) {}

// ExitDecoratorElementDecl is called when production decoratorElementDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorElementDecl(ctx *DecoratorElementDeclContext) {}

// EnterDecoratorForAliasDecl is called when production decoratorForAliasDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForAliasDecl(ctx *DecoratorForAliasDeclContext) {}

// ExitDecoratorForAliasDecl is called when production decoratorForAliasDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForAliasDecl(ctx *DecoratorForAliasDeclContext) {}

// EnterDefineAlias is called when production defineAlias is entered.
func (s *BaseFCGParserListener) EnterDefineAlias(ctx *DefineAliasContext) {}

// ExitDefineAlias is called when production defineAlias is exited.
func (s *BaseFCGParserListener) ExitDefineAlias(ctx *DefineAliasContext) {}

// EnterDefineAliasHeader is called when production defineAliasHeader is entered.
func (s *BaseFCGParserListener) EnterDefineAliasHeader(ctx *DefineAliasHeaderContext) {}

// ExitDefineAliasHeader is called when production defineAliasHeader is exited.
func (s *BaseFCGParserListener) ExitDefineAliasHeader(ctx *DefineAliasHeaderContext) {}

// EnterAliasStmt is called when production aliasStmt is entered.
func (s *BaseFCGParserListener) EnterAliasStmt(ctx *AliasStmtContext) {}

// ExitAliasStmt is called when production aliasStmt is exited.
func (s *BaseFCGParserListener) ExitAliasStmt(ctx *AliasStmtContext) {}

// EnterDecoratorForEnumDecl is called when production decoratorForEnumDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForEnumDecl(ctx *DecoratorForEnumDeclContext) {}

// ExitDecoratorForEnumDecl is called when production decoratorForEnumDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForEnumDecl(ctx *DecoratorForEnumDeclContext) {}

// EnterDefineEnum is called when production defineEnum is entered.
func (s *BaseFCGParserListener) EnterDefineEnum(ctx *DefineEnumContext) {}

// ExitDefineEnum is called when production defineEnum is exited.
func (s *BaseFCGParserListener) ExitDefineEnum(ctx *DefineEnumContext) {}

// EnterDefineEnumHeader is called when production defineEnumHeader is entered.
func (s *BaseFCGParserListener) EnterDefineEnumHeader(ctx *DefineEnumHeaderContext) {}

// ExitDefineEnumHeader is called when production defineEnumHeader is exited.
func (s *BaseFCGParserListener) ExitDefineEnumHeader(ctx *DefineEnumHeaderContext) {}

// EnterEnumBlock is called when production enumBlock is entered.
func (s *BaseFCGParserListener) EnterEnumBlock(ctx *EnumBlockContext) {}

// ExitEnumBlock is called when production enumBlock is exited.
func (s *BaseFCGParserListener) ExitEnumBlock(ctx *EnumBlockContext) {}

// EnterDefineTuple is called when production defineTuple is entered.
func (s *BaseFCGParserListener) EnterDefineTuple(ctx *DefineTupleContext) {}

// ExitDefineTuple is called when production defineTuple is exited.
func (s *BaseFCGParserListener) ExitDefineTuple(ctx *DefineTupleContext) {}

// EnterTupleBlock is called when production tupleBlock is entered.
func (s *BaseFCGParserListener) EnterTupleBlock(ctx *TupleBlockContext) {}

// ExitTupleBlock is called when production tupleBlock is exited.
func (s *BaseFCGParserListener) ExitTupleBlock(ctx *TupleBlockContext) {}

// EnterDecoratorForEnumElementDecl is called when production decoratorForEnumElementDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForEnumElementDecl(ctx *DecoratorForEnumElementDeclContext) {
}

// ExitDecoratorForEnumElementDecl is called when production decoratorForEnumElementDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForEnumElementDecl(ctx *DecoratorForEnumElementDeclContext) {
}

// EnterEnumStmtDecl is called when production enumStmtDecl is entered.
func (s *BaseFCGParserListener) EnterEnumStmtDecl(ctx *EnumStmtDeclContext) {}

// ExitEnumStmtDecl is called when production enumStmtDecl is exited.
func (s *BaseFCGParserListener) ExitEnumStmtDecl(ctx *EnumStmtDeclContext) {}

// EnterEnumStmt is called when production enumStmt is entered.
func (s *BaseFCGParserListener) EnterEnumStmt(ctx *EnumStmtContext) {}

// ExitEnumStmt is called when production enumStmt is exited.
func (s *BaseFCGParserListener) ExitEnumStmt(ctx *EnumStmtContext) {}

// EnterDecoratorForComponentDecl is called when production decoratorForComponentDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForComponentDecl(ctx *DecoratorForComponentDeclContext) {
}

// ExitDecoratorForComponentDecl is called when production decoratorForComponentDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForComponentDecl(ctx *DecoratorForComponentDeclContext) {
}

// EnterDecoratorBridgingDecl is called when production decoratorBridgingDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorBridgingDecl(ctx *DecoratorBridgingDeclContext) {}

// ExitDecoratorBridgingDecl is called when production decoratorBridgingDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorBridgingDecl(ctx *DecoratorBridgingDeclContext) {}

// EnterDecoratorCombineDecl is called when production decoratorCombineDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorCombineDecl(ctx *DecoratorCombineDeclContext) {}

// ExitDecoratorCombineDecl is called when production decoratorCombineDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorCombineDecl(ctx *DecoratorCombineDeclContext) {}

// EnterDefineComponent is called when production defineComponent is entered.
func (s *BaseFCGParserListener) EnterDefineComponent(ctx *DefineComponentContext) {}

// ExitDefineComponent is called when production defineComponent is exited.
func (s *BaseFCGParserListener) ExitDefineComponent(ctx *DefineComponentContext) {}

// EnterDefineComponentHeader is called when production defineComponentHeader is entered.
func (s *BaseFCGParserListener) EnterDefineComponentHeader(ctx *DefineComponentHeaderContext) {}

// ExitDefineComponentHeader is called when production defineComponentHeader is exited.
func (s *BaseFCGParserListener) ExitDefineComponentHeader(ctx *DefineComponentHeaderContext) {}

// EnterComponentDecl is called when production componentDecl is entered.
func (s *BaseFCGParserListener) EnterComponentDecl(ctx *ComponentDeclContext) {}

// ExitComponentDecl is called when production componentDecl is exited.
func (s *BaseFCGParserListener) ExitComponentDecl(ctx *ComponentDeclContext) {}

// EnterComponentFieldDecl is called when production componentFieldDecl is entered.
func (s *BaseFCGParserListener) EnterComponentFieldDecl(ctx *ComponentFieldDeclContext) {}

// ExitComponentFieldDecl is called when production componentFieldDecl is exited.
func (s *BaseFCGParserListener) ExitComponentFieldDecl(ctx *ComponentFieldDeclContext) {}

// EnterComponentBlockDecl is called when production componentBlockDecl is entered.
func (s *BaseFCGParserListener) EnterComponentBlockDecl(ctx *ComponentBlockDeclContext) {}

// ExitComponentBlockDecl is called when production componentBlockDecl is exited.
func (s *BaseFCGParserListener) ExitComponentBlockDecl(ctx *ComponentBlockDeclContext) {}

// EnterDecoratorForFuncDecl is called when production decoratorForFuncDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForFuncDecl(ctx *DecoratorForFuncDeclContext) {}

// ExitDecoratorForFuncDecl is called when production decoratorForFuncDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForFuncDecl(ctx *DecoratorForFuncDeclContext) {}

// EnterDefineFunc is called when production defineFunc is entered.
func (s *BaseFCGParserListener) EnterDefineFunc(ctx *DefineFuncContext) {}

// ExitDefineFunc is called when production defineFunc is exited.
func (s *BaseFCGParserListener) ExitDefineFunc(ctx *DefineFuncContext) {}

// EnterFuncHeaderDecl is called when production funcHeaderDecl is entered.
func (s *BaseFCGParserListener) EnterFuncHeaderDecl(ctx *FuncHeaderDeclContext) {}

// ExitFuncHeaderDecl is called when production funcHeaderDecl is exited.
func (s *BaseFCGParserListener) ExitFuncHeaderDecl(ctx *FuncHeaderDeclContext) {}

// EnterAnonFuncHeaderDecl is called when production anonFuncHeaderDecl is entered.
func (s *BaseFCGParserListener) EnterAnonFuncHeaderDecl(ctx *AnonFuncHeaderDeclContext) {}

// ExitAnonFuncHeaderDecl is called when production anonFuncHeaderDecl is exited.
func (s *BaseFCGParserListener) ExitAnonFuncHeaderDecl(ctx *AnonFuncHeaderDeclContext) {}

// EnterDecoratorForEventDecl is called when production decoratorForEventDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForEventDecl(ctx *DecoratorForEventDeclContext) {}

// ExitDecoratorForEventDecl is called when production decoratorForEventDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForEventDecl(ctx *DecoratorForEventDeclContext) {}

// EnterDefineEvent is called when production defineEvent is entered.
func (s *BaseFCGParserListener) EnterDefineEvent(ctx *DefineEventContext) {}

// ExitDefineEvent is called when production defineEvent is exited.
func (s *BaseFCGParserListener) ExitDefineEvent(ctx *DefineEventContext) {}

// EnterEventHeaderDecl is called when production eventHeaderDecl is entered.
func (s *BaseFCGParserListener) EnterEventHeaderDecl(ctx *EventHeaderDeclContext) {}

// ExitEventHeaderDecl is called when production eventHeaderDecl is exited.
func (s *BaseFCGParserListener) ExitEventHeaderDecl(ctx *EventHeaderDeclContext) {}

// EnterDefineGraph is called when production defineGraph is entered.
func (s *BaseFCGParserListener) EnterDefineGraph(ctx *DefineGraphContext) {}

// ExitDefineGraph is called when production defineGraph is exited.
func (s *BaseFCGParserListener) ExitDefineGraph(ctx *DefineGraphContext) {}

// EnterDecoratorForGraph is called when production decoratorForGraph is entered.
func (s *BaseFCGParserListener) EnterDecoratorForGraph(ctx *DecoratorForGraphContext) {}

// ExitDecoratorForGraph is called when production decoratorForGraph is exited.
func (s *BaseFCGParserListener) ExitDecoratorForGraph(ctx *DecoratorForGraphContext) {}

// EnterDeclareGraph is called when production declareGraph is entered.
func (s *BaseFCGParserListener) EnterDeclareGraph(ctx *DeclareGraphContext) {}

// ExitDeclareGraph is called when production declareGraph is exited.
func (s *BaseFCGParserListener) ExitDeclareGraph(ctx *DeclareGraphContext) {}

// EnterDeclareGraphBlock is called when production declareGraphBlock is entered.
func (s *BaseFCGParserListener) EnterDeclareGraphBlock(ctx *DeclareGraphBlockContext) {}

// ExitDeclareGraphBlock is called when production declareGraphBlock is exited.
func (s *BaseFCGParserListener) ExitDeclareGraphBlock(ctx *DeclareGraphBlockContext) {}

// EnterDeclareGraphDefProp is called when production declareGraphDefProp is entered.
func (s *BaseFCGParserListener) EnterDeclareGraphDefProp(ctx *DeclareGraphDefPropContext) {}

// ExitDeclareGraphDefProp is called when production declareGraphDefProp is exited.
func (s *BaseFCGParserListener) ExitDeclareGraphDefProp(ctx *DeclareGraphDefPropContext) {}

// EnterDeclareGraphDefFunc is called when production declareGraphDefFunc is entered.
func (s *BaseFCGParserListener) EnterDeclareGraphDefFunc(ctx *DeclareGraphDefFuncContext) {}

// ExitDeclareGraphDefFunc is called when production declareGraphDefFunc is exited.
func (s *BaseFCGParserListener) ExitDeclareGraphDefFunc(ctx *DeclareGraphDefFuncContext) {}

// EnterGraphFile is called when production graphFile is entered.
func (s *BaseFCGParserListener) EnterGraphFile(ctx *GraphFileContext) {}

// ExitGraphFile is called when production graphFile is exited.
func (s *BaseFCGParserListener) ExitGraphFile(ctx *GraphFileContext) {}

// EnterImportDecl is called when production importDecl is entered.
func (s *BaseFCGParserListener) EnterImportDecl(ctx *ImportDeclContext) {}

// ExitImportDecl is called when production importDecl is exited.
func (s *BaseFCGParserListener) ExitImportDecl(ctx *ImportDeclContext) {}

// EnterImportFile is called when production importFile is entered.
func (s *BaseFCGParserListener) EnterImportFile(ctx *ImportFileContext) {}

// ExitImportFile is called when production importFile is exited.
func (s *BaseFCGParserListener) ExitImportFile(ctx *ImportFileContext) {}

// EnterImportPartFile is called when production importPartFile is entered.
func (s *BaseFCGParserListener) EnterImportPartFile(ctx *ImportPartFileContext) {}

// ExitImportPartFile is called when production importPartFile is exited.
func (s *BaseFCGParserListener) ExitImportPartFile(ctx *ImportPartFileContext) {}

// EnterGraphDecl is called when production graphDecl is entered.
func (s *BaseFCGParserListener) EnterGraphDecl(ctx *GraphDeclContext) {}

// ExitGraphDecl is called when production graphDecl is exited.
func (s *BaseFCGParserListener) ExitGraphDecl(ctx *GraphDeclContext) {}

// EnterGraphBlock is called when production graphBlock is entered.
func (s *BaseFCGParserListener) EnterGraphBlock(ctx *GraphBlockContext) {}

// ExitGraphBlock is called when production graphBlock is exited.
func (s *BaseFCGParserListener) ExitGraphBlock(ctx *GraphBlockContext) {}

// EnterGraphElementList is called when production graphElementList is entered.
func (s *BaseFCGParserListener) EnterGraphElementList(ctx *GraphElementListContext) {}

// ExitGraphElementList is called when production graphElementList is exited.
func (s *BaseFCGParserListener) ExitGraphElementList(ctx *GraphElementListContext) {}

// EnterDecoratorForFieldDecl is called when production decoratorForFieldDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorForFieldDecl(ctx *DecoratorForFieldDeclContext) {}

// ExitDecoratorForFieldDecl is called when production decoratorForFieldDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorForFieldDecl(ctx *DecoratorForFieldDeclContext) {}

// EnterDecoratorReadOnlyDecl is called when production decoratorReadOnlyDecl is entered.
func (s *BaseFCGParserListener) EnterDecoratorReadOnlyDecl(ctx *DecoratorReadOnlyDeclContext) {}

// ExitDecoratorReadOnlyDecl is called when production decoratorReadOnlyDecl is exited.
func (s *BaseFCGParserListener) ExitDecoratorReadOnlyDecl(ctx *DecoratorReadOnlyDeclContext) {}

// EnterPropertyDecl is called when production propertyDecl is entered.
func (s *BaseFCGParserListener) EnterPropertyDecl(ctx *PropertyDeclContext) {}

// ExitPropertyDecl is called when production propertyDecl is exited.
func (s *BaseFCGParserListener) ExitPropertyDecl(ctx *PropertyDeclContext) {}

// EnterFieldDecl is called when production fieldDecl is entered.
func (s *BaseFCGParserListener) EnterFieldDecl(ctx *FieldDeclContext) {}

// ExitFieldDecl is called when production fieldDecl is exited.
func (s *BaseFCGParserListener) ExitFieldDecl(ctx *FieldDeclContext) {}

// EnterIdentLiteralValue is called when production identLiteralValue is entered.
func (s *BaseFCGParserListener) EnterIdentLiteralValue(ctx *IdentLiteralValueContext) {}

// ExitIdentLiteralValue is called when production identLiteralValue is exited.
func (s *BaseFCGParserListener) ExitIdentLiteralValue(ctx *IdentLiteralValueContext) {}

// EnterAnonFuncDecl is called when production anonFuncDecl is entered.
func (s *BaseFCGParserListener) EnterAnonFuncDecl(ctx *AnonFuncDeclContext) {}

// ExitAnonFuncDecl is called when production anonFuncDecl is exited.
func (s *BaseFCGParserListener) ExitAnonFuncDecl(ctx *AnonFuncDeclContext) {}

// EnterFuncDecl is called when production funcDecl is entered.
func (s *BaseFCGParserListener) EnterFuncDecl(ctx *FuncDeclContext) {}

// ExitFuncDecl is called when production funcDecl is exited.
func (s *BaseFCGParserListener) ExitFuncDecl(ctx *FuncDeclContext) {}

// EnterEventDecl is called when production eventDecl is entered.
func (s *BaseFCGParserListener) EnterEventDecl(ctx *EventDeclContext) {}

// ExitEventDecl is called when production eventDecl is exited.
func (s *BaseFCGParserListener) ExitEventDecl(ctx *EventDeclContext) {}

// EnterEventListenHeaderDecl is called when production eventListenHeaderDecl is entered.
func (s *BaseFCGParserListener) EnterEventListenHeaderDecl(ctx *EventListenHeaderDeclContext) {}

// ExitEventListenHeaderDecl is called when production eventListenHeaderDecl is exited.
func (s *BaseFCGParserListener) ExitEventListenHeaderDecl(ctx *EventListenHeaderDeclContext) {}

// EnterSignature is called when production signature is entered.
func (s *BaseFCGParserListener) EnterSignature(ctx *SignatureContext) {}

// ExitSignature is called when production signature is exited.
func (s *BaseFCGParserListener) ExitSignature(ctx *SignatureContext) {}

// EnterResult is called when production result is entered.
func (s *BaseFCGParserListener) EnterResult(ctx *ResultContext) {}

// ExitResult is called when production result is exited.
func (s *BaseFCGParserListener) ExitResult(ctx *ResultContext) {}

// EnterParametersWithOut is called when production parametersWithOut is entered.
func (s *BaseFCGParserListener) EnterParametersWithOut(ctx *ParametersWithOutContext) {}

// ExitParametersWithOut is called when production parametersWithOut is exited.
func (s *BaseFCGParserListener) ExitParametersWithOut(ctx *ParametersWithOutContext) {}

// EnterParameterWithOutDecl is called when production parameterWithOutDecl is entered.
func (s *BaseFCGParserListener) EnterParameterWithOutDecl(ctx *ParameterWithOutDeclContext) {}

// ExitParameterWithOutDecl is called when production parameterWithOutDecl is exited.
func (s *BaseFCGParserListener) ExitParameterWithOutDecl(ctx *ParameterWithOutDeclContext) {}

// EnterOutVar is called when production outVar is entered.
func (s *BaseFCGParserListener) EnterOutVar(ctx *OutVarContext) {}

// ExitOutVar is called when production outVar is exited.
func (s *BaseFCGParserListener) ExitOutVar(ctx *OutVarContext) {}

// EnterParameters is called when production parameters is entered.
func (s *BaseFCGParserListener) EnterParameters(ctx *ParametersContext) {}

// ExitParameters is called when production parameters is exited.
func (s *BaseFCGParserListener) ExitParameters(ctx *ParametersContext) {}

// EnterParameterDecl is called when production parameterDecl is entered.
func (s *BaseFCGParserListener) EnterParameterDecl(ctx *ParameterDeclContext) {}

// ExitParameterDecl is called when production parameterDecl is exited.
func (s *BaseFCGParserListener) ExitParameterDecl(ctx *ParameterDeclContext) {}

// EnterCodeBlock is called when production codeBlock is entered.
func (s *BaseFCGParserListener) EnterCodeBlock(ctx *CodeBlockContext) {}

// ExitCodeBlock is called when production codeBlock is exited.
func (s *BaseFCGParserListener) ExitCodeBlock(ctx *CodeBlockContext) {}

// EnterStatementList is called when production statementList is entered.
func (s *BaseFCGParserListener) EnterStatementList(ctx *StatementListContext) {}

// ExitStatementList is called when production statementList is exited.
func (s *BaseFCGParserListener) ExitStatementList(ctx *StatementListContext) {}

// EnterStatement is called when production statement is entered.
func (s *BaseFCGParserListener) EnterStatement(ctx *StatementContext) {}

// ExitStatement is called when production statement is exited.
func (s *BaseFCGParserListener) ExitStatement(ctx *StatementContext) {}

// EnterReturnStmt is called when production returnStmt is entered.
func (s *BaseFCGParserListener) EnterReturnStmt(ctx *ReturnStmtContext) {}

// ExitReturnStmt is called when production returnStmt is exited.
func (s *BaseFCGParserListener) ExitReturnStmt(ctx *ReturnStmtContext) {}

// EnterBreakStmt is called when production breakStmt is entered.
func (s *BaseFCGParserListener) EnterBreakStmt(ctx *BreakStmtContext) {}

// ExitBreakStmt is called when production breakStmt is exited.
func (s *BaseFCGParserListener) ExitBreakStmt(ctx *BreakStmtContext) {}

// EnterContinueStmt is called when production continueStmt is entered.
func (s *BaseFCGParserListener) EnterContinueStmt(ctx *ContinueStmtContext) {}

// ExitContinueStmt is called when production continueStmt is exited.
func (s *BaseFCGParserListener) ExitContinueStmt(ctx *ContinueStmtContext) {}

// EnterExpressionStmt is called when production expressionStmt is entered.
func (s *BaseFCGParserListener) EnterExpressionStmt(ctx *ExpressionStmtContext) {}

// ExitExpressionStmt is called when production expressionStmt is exited.
func (s *BaseFCGParserListener) ExitExpressionStmt(ctx *ExpressionStmtContext) {}

// EnterIfStmt is called when production ifStmt is entered.
func (s *BaseFCGParserListener) EnterIfStmt(ctx *IfStmtContext) {}

// ExitIfStmt is called when production ifStmt is exited.
func (s *BaseFCGParserListener) ExitIfStmt(ctx *IfStmtContext) {}

// EnterIfBranchStmt is called when production ifBranchStmt is entered.
func (s *BaseFCGParserListener) EnterIfBranchStmt(ctx *IfBranchStmtContext) {}

// ExitIfBranchStmt is called when production ifBranchStmt is exited.
func (s *BaseFCGParserListener) ExitIfBranchStmt(ctx *IfBranchStmtContext) {}

// EnterElseBranchStmt is called when production elseBranchStmt is entered.
func (s *BaseFCGParserListener) EnterElseBranchStmt(ctx *ElseBranchStmtContext) {}

// ExitElseBranchStmt is called when production elseBranchStmt is exited.
func (s *BaseFCGParserListener) ExitElseBranchStmt(ctx *ElseBranchStmtContext) {}

// EnterElseIfBranchStmt is called when production elseIfBranchStmt is entered.
func (s *BaseFCGParserListener) EnterElseIfBranchStmt(ctx *ElseIfBranchStmtContext) {}

// ExitElseIfBranchStmt is called when production elseIfBranchStmt is exited.
func (s *BaseFCGParserListener) ExitElseIfBranchStmt(ctx *ElseIfBranchStmtContext) {}

// EnterForExpression is called when production forExpression is entered.
func (s *BaseFCGParserListener) EnterForExpression(ctx *ForExpressionContext) {}

// ExitForExpression is called when production forExpression is exited.
func (s *BaseFCGParserListener) ExitForExpression(ctx *ForExpressionContext) {}

// EnterForExpressionStmt is called when production forExpressionStmt is entered.
func (s *BaseFCGParserListener) EnterForExpressionStmt(ctx *ForExpressionStmtContext) {}

// ExitForExpressionStmt is called when production forExpressionStmt is exited.
func (s *BaseFCGParserListener) ExitForExpressionStmt(ctx *ForExpressionStmtContext) {}

// EnterForStmt is called when production forStmt is entered.
func (s *BaseFCGParserListener) EnterForStmt(ctx *ForStmtContext) {}

// ExitForStmt is called when production forStmt is exited.
func (s *BaseFCGParserListener) ExitForStmt(ctx *ForStmtContext) {}

// EnterForClause is called when production forClause is entered.
func (s *BaseFCGParserListener) EnterForClause(ctx *ForClauseContext) {}

// ExitForClause is called when production forClause is exited.
func (s *BaseFCGParserListener) ExitForClause(ctx *ForClauseContext) {}

// EnterRangeClause is called when production rangeClause is entered.
func (s *BaseFCGParserListener) EnterRangeClause(ctx *RangeClauseContext) {}

// ExitRangeClause is called when production rangeClause is exited.
func (s *BaseFCGParserListener) ExitRangeClause(ctx *RangeClauseContext) {}

// EnterWhileStmt is called when production whileStmt is entered.
func (s *BaseFCGParserListener) EnterWhileStmt(ctx *WhileStmtContext) {}

// ExitWhileStmt is called when production whileStmt is exited.
func (s *BaseFCGParserListener) ExitWhileStmt(ctx *WhileStmtContext) {}

// EnterLocalVarDecl is called when production localVarDecl is entered.
func (s *BaseFCGParserListener) EnterLocalVarDecl(ctx *LocalVarDeclContext) {}

// ExitLocalVarDecl is called when production localVarDecl is exited.
func (s *BaseFCGParserListener) ExitLocalVarDecl(ctx *LocalVarDeclContext) {}

// EnterVarSelfModify is called when production varSelfModify is entered.
func (s *BaseFCGParserListener) EnterVarSelfModify(ctx *VarSelfModifyContext) {}

// ExitVarSelfModify is called when production varSelfModify is exited.
func (s *BaseFCGParserListener) ExitVarSelfModify(ctx *VarSelfModifyContext) {}

// EnterVarModify is called when production varModify is entered.
func (s *BaseFCGParserListener) EnterVarModify(ctx *VarModifyContext) {}

// ExitVarModify is called when production varModify is exited.
func (s *BaseFCGParserListener) ExitVarModify(ctx *VarModifyContext) {}

// EnterFuncPointModify is called when production funcPointModify is entered.
func (s *BaseFCGParserListener) EnterFuncPointModify(ctx *FuncPointModifyContext) {}

// ExitFuncPointModify is called when production funcPointModify is exited.
func (s *BaseFCGParserListener) ExitFuncPointModify(ctx *FuncPointModifyContext) {}

// EnterFuncCallStatement is called when production funcCallStatement is entered.
func (s *BaseFCGParserListener) EnterFuncCallStatement(ctx *FuncCallStatementContext) {}

// ExitFuncCallStatement is called when production funcCallStatement is exited.
func (s *BaseFCGParserListener) ExitFuncCallStatement(ctx *FuncCallStatementContext) {}

// EnterExpressionBitShiftOp is called when production expressionBitShiftOp is entered.
func (s *BaseFCGParserListener) EnterExpressionBitShiftOp(ctx *ExpressionBitShiftOpContext) {}

// ExitExpressionBitShiftOp is called when production expressionBitShiftOp is exited.
func (s *BaseFCGParserListener) ExitExpressionBitShiftOp(ctx *ExpressionBitShiftOpContext) {}

// EnterExpression is called when production expression is entered.
func (s *BaseFCGParserListener) EnterExpression(ctx *ExpressionContext) {}

// ExitExpression is called when production expression is exited.
func (s *BaseFCGParserListener) ExitExpression(ctx *ExpressionContext) {}

// EnterPrimaryExpr is called when production primaryExpr is entered.
func (s *BaseFCGParserListener) EnterPrimaryExpr(ctx *PrimaryExprContext) {}

// ExitPrimaryExpr is called when production primaryExpr is exited.
func (s *BaseFCGParserListener) ExitPrimaryExpr(ctx *PrimaryExprContext) {}

// EnterIndex is called when production index is entered.
func (s *BaseFCGParserListener) EnterIndex(ctx *IndexContext) {}

// ExitIndex is called when production index is exited.
func (s *BaseFCGParserListener) ExitIndex(ctx *IndexContext) {}

// EnterOutVarArgExpr is called when production outVarArgExpr is entered.
func (s *BaseFCGParserListener) EnterOutVarArgExpr(ctx *OutVarArgExprContext) {}

// ExitOutVarArgExpr is called when production outVarArgExpr is exited.
func (s *BaseFCGParserListener) ExitOutVarArgExpr(ctx *OutVarArgExprContext) {}

// EnterOperand is called when production operand is entered.
func (s *BaseFCGParserListener) EnterOperand(ctx *OperandContext) {}

// ExitOperand is called when production operand is exited.
func (s *BaseFCGParserListener) ExitOperand(ctx *OperandContext) {}

// EnterTypeofExpr is called when production typeofExpr is entered.
func (s *BaseFCGParserListener) EnterTypeofExpr(ctx *TypeofExprContext) {}

// ExitTypeofExpr is called when production typeofExpr is exited.
func (s *BaseFCGParserListener) ExitTypeofExpr(ctx *TypeofExprContext) {}

// EnterLiteralList is called when production literalList is entered.
func (s *BaseFCGParserListener) EnterLiteralList(ctx *LiteralListContext) {}

// ExitLiteralList is called when production literalList is exited.
func (s *BaseFCGParserListener) ExitLiteralList(ctx *LiteralListContext) {}

// EnterColorV is called when production colorV is entered.
func (s *BaseFCGParserListener) EnterColorV(ctx *ColorVContext) {}

// ExitColorV is called when production colorV is exited.
func (s *BaseFCGParserListener) ExitColorV(ctx *ColorVContext) {}

// EnterVectorV is called when production vectorV is entered.
func (s *BaseFCGParserListener) EnterVectorV(ctx *VectorVContext) {}

// ExitVectorV is called when production vectorV is exited.
func (s *BaseFCGParserListener) ExitVectorV(ctx *VectorVContext) {}

// EnterListV is called when production listV is entered.
func (s *BaseFCGParserListener) EnterListV(ctx *ListVContext) {}

// ExitListV is called when production listV is exited.
func (s *BaseFCGParserListener) ExitListV(ctx *ListVContext) {}

// EnterListT is called when production listT is entered.
func (s *BaseFCGParserListener) EnterListT(ctx *ListTContext) {}

// ExitListT is called when production listT is exited.
func (s *BaseFCGParserListener) ExitListT(ctx *ListTContext) {}

// EnterTupleV is called when production tupleV is entered.
func (s *BaseFCGParserListener) EnterTupleV(ctx *TupleVContext) {}

// ExitTupleV is called when production tupleV is exited.
func (s *BaseFCGParserListener) ExitTupleV(ctx *TupleVContext) {}

// EnterTupleLiteralType is called when production tupleLiteralType is entered.
func (s *BaseFCGParserListener) EnterTupleLiteralType(ctx *TupleLiteralTypeContext) {}

// ExitTupleLiteralType is called when production tupleLiteralType is exited.
func (s *BaseFCGParserListener) ExitTupleLiteralType(ctx *TupleLiteralTypeContext) {}

// EnterTupleNamedFieldList is called when production tupleNamedFieldList is entered.
func (s *BaseFCGParserListener) EnterTupleNamedFieldList(ctx *TupleNamedFieldListContext) {}

// ExitTupleNamedFieldList is called when production tupleNamedFieldList is exited.
func (s *BaseFCGParserListener) ExitTupleNamedFieldList(ctx *TupleNamedFieldListContext) {}

// EnterTupleNamedField is called when production tupleNamedField is entered.
func (s *BaseFCGParserListener) EnterTupleNamedField(ctx *TupleNamedFieldContext) {}

// ExitTupleNamedField is called when production tupleNamedField is exited.
func (s *BaseFCGParserListener) ExitTupleNamedField(ctx *TupleNamedFieldContext) {}

// EnterMapV is called when production mapV is entered.
func (s *BaseFCGParserListener) EnterMapV(ctx *MapVContext) {}

// ExitMapV is called when production mapV is exited.
func (s *BaseFCGParserListener) ExitMapV(ctx *MapVContext) {}

// EnterMapLiteralList is called when production mapLiteralList is entered.
func (s *BaseFCGParserListener) EnterMapLiteralList(ctx *MapLiteralListContext) {}

// ExitMapLiteralList is called when production mapLiteralList is exited.
func (s *BaseFCGParserListener) ExitMapLiteralList(ctx *MapLiteralListContext) {}

// EnterMapLiteralListItem is called when production mapLiteralListItem is entered.
func (s *BaseFCGParserListener) EnterMapLiteralListItem(ctx *MapLiteralListItemContext) {}

// ExitMapLiteralListItem is called when production mapLiteralListItem is exited.
func (s *BaseFCGParserListener) ExitMapLiteralListItem(ctx *MapLiteralListItemContext) {}

// EnterMapT is called when production mapT is entered.
func (s *BaseFCGParserListener) EnterMapT(ctx *MapTContext) {}

// ExitMapT is called when production mapT is exited.
func (s *BaseFCGParserListener) ExitMapT(ctx *MapTContext) {}

// EnterEntityT is called when production entityT is entered.
func (s *BaseFCGParserListener) EnterEntityT(ctx *EntityTContext) {}

// ExitEntityT is called when production entityT is exited.
func (s *BaseFCGParserListener) ExitEntityT(ctx *EntityTContext) {}

// EnterLocStrV is called when production locStrV is entered.
func (s *BaseFCGParserListener) EnterLocStrV(ctx *LocStrVContext) {}

// ExitLocStrV is called when production locStrV is exited.
func (s *BaseFCGParserListener) ExitLocStrV(ctx *LocStrVContext) {}

// EnterDomainType is called when production domainType is entered.
func (s *BaseFCGParserListener) EnterDomainType(ctx *DomainTypeContext) {}

// ExitDomainType is called when production domainType is exited.
func (s *BaseFCGParserListener) ExitDomainType(ctx *DomainTypeContext) {}

// EnterType_ is called when production type_ is entered.
func (s *BaseFCGParserListener) EnterType_(ctx *Type_Context) {}

// ExitType_ is called when production type_ is exited.
func (s *BaseFCGParserListener) ExitType_(ctx *Type_Context) {}

// EnterTypeReservedWord is called when production typeReservedWord is entered.
func (s *BaseFCGParserListener) EnterTypeReservedWord(ctx *TypeReservedWordContext) {}

// ExitTypeReservedWord is called when production typeReservedWord is exited.
func (s *BaseFCGParserListener) ExitTypeReservedWord(ctx *TypeReservedWordContext) {}

// EnterGeneral_identifier_token is called when production general_identifier_token is entered.
func (s *BaseFCGParserListener) EnterGeneral_identifier_token(ctx *General_identifier_tokenContext) {}

// ExitGeneral_identifier_token is called when production general_identifier_token is exited.
func (s *BaseFCGParserListener) ExitGeneral_identifier_token(ctx *General_identifier_tokenContext) {}

// EnterTypeNotReservedWord is called when production typeNotReservedWord is entered.
func (s *BaseFCGParserListener) EnterTypeNotReservedWord(ctx *TypeNotReservedWordContext) {}

// ExitTypeNotReservedWord is called when production typeNotReservedWord is exited.
func (s *BaseFCGParserListener) ExitTypeNotReservedWord(ctx *TypeNotReservedWordContext) {}

// EnterQualifiedIdent is called when production qualifiedIdent is entered.
func (s *BaseFCGParserListener) EnterQualifiedIdent(ctx *QualifiedIdentContext) {}

// ExitQualifiedIdent is called when production qualifiedIdent is exited.
func (s *BaseFCGParserListener) ExitQualifiedIdent(ctx *QualifiedIdentContext) {}

// EnterBasicLit is called when production basicLit is entered.
func (s *BaseFCGParserListener) EnterBasicLit(ctx *BasicLitContext) {}

// ExitBasicLit is called when production basicLit is exited.
func (s *BaseFCGParserListener) ExitBasicLit(ctx *BasicLitContext) {}

// EnterNil_ is called when production nil_ is entered.
func (s *BaseFCGParserListener) EnterNil_(ctx *Nil_Context) {}

// ExitNil_ is called when production nil_ is exited.
func (s *BaseFCGParserListener) ExitNil_(ctx *Nil_Context) {}

// EnterBoolV is called when production boolV is entered.
func (s *BaseFCGParserListener) EnterBoolV(ctx *BoolVContext) {}

// ExitBoolV is called when production boolV is exited.
func (s *BaseFCGParserListener) ExitBoolV(ctx *BoolVContext) {}

// EnterInteger is called when production integer is entered.
func (s *BaseFCGParserListener) EnterInteger(ctx *IntegerContext) {}

// ExitInteger is called when production integer is exited.
func (s *BaseFCGParserListener) ExitInteger(ctx *IntegerContext) {}

// EnterFloat_ is called when production float_ is entered.
func (s *BaseFCGParserListener) EnterFloat_(ctx *Float_Context) {}

// ExitFloat_ is called when production float_ is exited.
func (s *BaseFCGParserListener) ExitFloat_(ctx *Float_Context) {}

// EnterString_ is called when production string_ is entered.
func (s *BaseFCGParserListener) EnterString_(ctx *String_Context) {}

// ExitString_ is called when production string_ is exited.
func (s *BaseFCGParserListener) ExitString_(ctx *String_Context) {}

// EnterEos is called when production eos is entered.
func (s *BaseFCGParserListener) EnterEos(ctx *EosContext) {}

// ExitEos is called when production eos is exited.
func (s *BaseFCGParserListener) ExitEos(ctx *EosContext) {}
