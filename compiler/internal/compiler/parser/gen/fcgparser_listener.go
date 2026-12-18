// Code generated from FCGParser.g4 by ANTLR 4.9.3. DO NOT EDIT.

package gen // FCGParser

import "craftland/compiler/internal/compiler/parser/antlr"

// FCGParserListener is a complete listener for a parse tree produced by FCGParser.
type FCGParserListener interface {
	antlr.ParseTreeListener

	// EnterSourceFile is called when entering the sourceFile production.
	EnterSourceFile(c *SourceFileContext)

	// EnterHeaderFile is called when entering the headerFile production.
	EnterHeaderFile(c *HeaderFileContext)

	// EnterHeaderDecl is called when entering the headerDecl production.
	EnterHeaderDecl(c *HeaderDeclContext)

	// EnterDefineType is called when entering the defineType production.
	EnterDefineType(c *DefineTypeContext)

	// EnterDefineTypeHeader is called when entering the defineTypeHeader production.
	EnterDefineTypeHeader(c *DefineTypeHeaderContext)

	// EnterDefineFuncPointType is called when entering the defineFuncPointType production.
	EnterDefineFuncPointType(c *DefineFuncPointTypeContext)

	// EnterDecoratorForTypeDecl is called when entering the decoratorForTypeDecl production.
	EnterDecoratorForTypeDecl(c *DecoratorForTypeDeclContext)

	// EnterDecoratorCustomDecl is called when entering the decoratorCustomDecl production.
	EnterDecoratorCustomDecl(c *DecoratorCustomDeclContext)

	// EnterDecoratorAcceptDecl is called when entering the decoratorAcceptDecl production.
	EnterDecoratorAcceptDecl(c *DecoratorAcceptDeclContext)

	// EnterDecoratorElementDecl is called when entering the decoratorElementDecl production.
	EnterDecoratorElementDecl(c *DecoratorElementDeclContext)

	// EnterDecoratorForAliasDecl is called when entering the decoratorForAliasDecl production.
	EnterDecoratorForAliasDecl(c *DecoratorForAliasDeclContext)

	// EnterDefineAlias is called when entering the defineAlias production.
	EnterDefineAlias(c *DefineAliasContext)

	// EnterDefineAliasHeader is called when entering the defineAliasHeader production.
	EnterDefineAliasHeader(c *DefineAliasHeaderContext)

	// EnterAliasStmt is called when entering the aliasStmt production.
	EnterAliasStmt(c *AliasStmtContext)

	// EnterDecoratorForEnumDecl is called when entering the decoratorForEnumDecl production.
	EnterDecoratorForEnumDecl(c *DecoratorForEnumDeclContext)

	// EnterDefineEnum is called when entering the defineEnum production.
	EnterDefineEnum(c *DefineEnumContext)

	// EnterDefineEnumHeader is called when entering the defineEnumHeader production.
	EnterDefineEnumHeader(c *DefineEnumHeaderContext)

	// EnterEnumBlock is called when entering the enumBlock production.
	EnterEnumBlock(c *EnumBlockContext)

	// EnterDefineTuple is called when entering the defineTuple production.
	EnterDefineTuple(c *DefineTupleContext)

	// EnterTupleBlock is called when entering the tupleBlock production.
	EnterTupleBlock(c *TupleBlockContext)

	// EnterDecoratorForEnumElementDecl is called when entering the decoratorForEnumElementDecl production.
	EnterDecoratorForEnumElementDecl(c *DecoratorForEnumElementDeclContext)

	// EnterEnumStmtDecl is called when entering the enumStmtDecl production.
	EnterEnumStmtDecl(c *EnumStmtDeclContext)

	// EnterEnumStmt is called when entering the enumStmt production.
	EnterEnumStmt(c *EnumStmtContext)

	// EnterDecoratorForComponentDecl is called when entering the decoratorForComponentDecl production.
	EnterDecoratorForComponentDecl(c *DecoratorForComponentDeclContext)

	// EnterDecoratorBridgingDecl is called when entering the decoratorBridgingDecl production.
	EnterDecoratorBridgingDecl(c *DecoratorBridgingDeclContext)

	// EnterDecoratorCombineDecl is called when entering the decoratorCombineDecl production.
	EnterDecoratorCombineDecl(c *DecoratorCombineDeclContext)

	// EnterDefineComponent is called when entering the defineComponent production.
	EnterDefineComponent(c *DefineComponentContext)

	// EnterDefineComponentHeader is called when entering the defineComponentHeader production.
	EnterDefineComponentHeader(c *DefineComponentHeaderContext)

	// EnterComponentDecl is called when entering the componentDecl production.
	EnterComponentDecl(c *ComponentDeclContext)

	// EnterComponentFieldDecl is called when entering the componentFieldDecl production.
	EnterComponentFieldDecl(c *ComponentFieldDeclContext)

	// EnterComponentBlockDecl is called when entering the componentBlockDecl production.
	EnterComponentBlockDecl(c *ComponentBlockDeclContext)

	// EnterDecoratorForFuncDecl is called when entering the decoratorForFuncDecl production.
	EnterDecoratorForFuncDecl(c *DecoratorForFuncDeclContext)

	// EnterDefineFunc is called when entering the defineFunc production.
	EnterDefineFunc(c *DefineFuncContext)

	// EnterFuncHeaderDecl is called when entering the funcHeaderDecl production.
	EnterFuncHeaderDecl(c *FuncHeaderDeclContext)

	// EnterAnonFuncHeaderDecl is called when entering the anonFuncHeaderDecl production.
	EnterAnonFuncHeaderDecl(c *AnonFuncHeaderDeclContext)

	// EnterDecoratorForEventDecl is called when entering the decoratorForEventDecl production.
	EnterDecoratorForEventDecl(c *DecoratorForEventDeclContext)

	// EnterDefineEvent is called when entering the defineEvent production.
	EnterDefineEvent(c *DefineEventContext)

	// EnterEventHeaderDecl is called when entering the eventHeaderDecl production.
	EnterEventHeaderDecl(c *EventHeaderDeclContext)

	// EnterDefineGraph is called when entering the defineGraph production.
	EnterDefineGraph(c *DefineGraphContext)

	// EnterDecoratorForGraph is called when entering the decoratorForGraph production.
	EnterDecoratorForGraph(c *DecoratorForGraphContext)

	// EnterDeclareGraph is called when entering the declareGraph production.
	EnterDeclareGraph(c *DeclareGraphContext)

	// EnterDeclareGraphBlock is called when entering the declareGraphBlock production.
	EnterDeclareGraphBlock(c *DeclareGraphBlockContext)

	// EnterDeclareGraphDefProp is called when entering the declareGraphDefProp production.
	EnterDeclareGraphDefProp(c *DeclareGraphDefPropContext)

	// EnterDeclareGraphDefFunc is called when entering the declareGraphDefFunc production.
	EnterDeclareGraphDefFunc(c *DeclareGraphDefFuncContext)

	// EnterGraphFile is called when entering the graphFile production.
	EnterGraphFile(c *GraphFileContext)

	// EnterImportDecl is called when entering the importDecl production.
	EnterImportDecl(c *ImportDeclContext)

	// EnterImportFile is called when entering the importFile production.
	EnterImportFile(c *ImportFileContext)

	// EnterImportPartFile is called when entering the importPartFile production.
	EnterImportPartFile(c *ImportPartFileContext)

	// EnterGraphDecl is called when entering the graphDecl production.
	EnterGraphDecl(c *GraphDeclContext)

	// EnterGraphBlock is called when entering the graphBlock production.
	EnterGraphBlock(c *GraphBlockContext)

	// EnterGraphElementList is called when entering the graphElementList production.
	EnterGraphElementList(c *GraphElementListContext)

	// EnterDecoratorForFieldDecl is called when entering the decoratorForFieldDecl production.
	EnterDecoratorForFieldDecl(c *DecoratorForFieldDeclContext)

	// EnterDecoratorReadOnlyDecl is called when entering the decoratorReadOnlyDecl production.
	EnterDecoratorReadOnlyDecl(c *DecoratorReadOnlyDeclContext)

	// EnterPropertyDecl is called when entering the propertyDecl production.
	EnterPropertyDecl(c *PropertyDeclContext)

	// EnterFieldDecl is called when entering the fieldDecl production.
	EnterFieldDecl(c *FieldDeclContext)

	// EnterIdentLiteralValue is called when entering the identLiteralValue production.
	EnterIdentLiteralValue(c *IdentLiteralValueContext)

	// EnterAnonFuncDecl is called when entering the anonFuncDecl production.
	EnterAnonFuncDecl(c *AnonFuncDeclContext)

	// EnterFuncDecl is called when entering the funcDecl production.
	EnterFuncDecl(c *FuncDeclContext)

	// EnterEventDecl is called when entering the eventDecl production.
	EnterEventDecl(c *EventDeclContext)

	// EnterEventListenHeaderDecl is called when entering the eventListenHeaderDecl production.
	EnterEventListenHeaderDecl(c *EventListenHeaderDeclContext)

	// EnterSignature is called when entering the signature production.
	EnterSignature(c *SignatureContext)

	// EnterResult is called when entering the result production.
	EnterResult(c *ResultContext)

	// EnterParametersWithOut is called when entering the parametersWithOut production.
	EnterParametersWithOut(c *ParametersWithOutContext)

	// EnterParameterWithOutDecl is called when entering the parameterWithOutDecl production.
	EnterParameterWithOutDecl(c *ParameterWithOutDeclContext)

	// EnterOutVar is called when entering the outVar production.
	EnterOutVar(c *OutVarContext)

	// EnterParameters is called when entering the parameters production.
	EnterParameters(c *ParametersContext)

	// EnterParameterDecl is called when entering the parameterDecl production.
	EnterParameterDecl(c *ParameterDeclContext)

	// EnterCodeBlock is called when entering the codeBlock production.
	EnterCodeBlock(c *CodeBlockContext)

	// EnterStatementList is called when entering the statementList production.
	EnterStatementList(c *StatementListContext)

	// EnterStatement is called when entering the statement production.
	EnterStatement(c *StatementContext)

	// EnterReturnStmt is called when entering the returnStmt production.
	EnterReturnStmt(c *ReturnStmtContext)

	// EnterBreakStmt is called when entering the breakStmt production.
	EnterBreakStmt(c *BreakStmtContext)

	// EnterContinueStmt is called when entering the continueStmt production.
	EnterContinueStmt(c *ContinueStmtContext)

	// EnterExpressionStmt is called when entering the expressionStmt production.
	EnterExpressionStmt(c *ExpressionStmtContext)

	// EnterIfStmt is called when entering the ifStmt production.
	EnterIfStmt(c *IfStmtContext)

	// EnterIfBranchStmt is called when entering the ifBranchStmt production.
	EnterIfBranchStmt(c *IfBranchStmtContext)

	// EnterElseBranchStmt is called when entering the elseBranchStmt production.
	EnterElseBranchStmt(c *ElseBranchStmtContext)

	// EnterElseIfBranchStmt is called when entering the elseIfBranchStmt production.
	EnterElseIfBranchStmt(c *ElseIfBranchStmtContext)

	// EnterForExpression is called when entering the forExpression production.
	EnterForExpression(c *ForExpressionContext)

	// EnterForExpressionStmt is called when entering the forExpressionStmt production.
	EnterForExpressionStmt(c *ForExpressionStmtContext)

	// EnterForStmt is called when entering the forStmt production.
	EnterForStmt(c *ForStmtContext)

	// EnterForClause is called when entering the forClause production.
	EnterForClause(c *ForClauseContext)

	// EnterRangeClause is called when entering the rangeClause production.
	EnterRangeClause(c *RangeClauseContext)

	// EnterWhileStmt is called when entering the whileStmt production.
	EnterWhileStmt(c *WhileStmtContext)

	// EnterLocalVarDecl is called when entering the localVarDecl production.
	EnterLocalVarDecl(c *LocalVarDeclContext)

	// EnterVarSelfModify is called when entering the varSelfModify production.
	EnterVarSelfModify(c *VarSelfModifyContext)

	// EnterVarModify is called when entering the varModify production.
	EnterVarModify(c *VarModifyContext)

	// EnterFuncPointModify is called when entering the funcPointModify production.
	EnterFuncPointModify(c *FuncPointModifyContext)

	// EnterFuncCallStatement is called when entering the funcCallStatement production.
	EnterFuncCallStatement(c *FuncCallStatementContext)

	// EnterExpressionBitShiftOp is called when entering the expressionBitShiftOp production.
	EnterExpressionBitShiftOp(c *ExpressionBitShiftOpContext)

	// EnterExpression is called when entering the expression production.
	EnterExpression(c *ExpressionContext)

	// EnterPrimaryExpr is called when entering the primaryExpr production.
	EnterPrimaryExpr(c *PrimaryExprContext)

	// EnterIndex is called when entering the index production.
	EnterIndex(c *IndexContext)

	// EnterOutVarArgExpr is called when entering the outVarArgExpr production.
	EnterOutVarArgExpr(c *OutVarArgExprContext)

	// EnterOperand is called when entering the operand production.
	EnterOperand(c *OperandContext)

	// EnterTypeofExpr is called when entering the typeofExpr production.
	EnterTypeofExpr(c *TypeofExprContext)

	// EnterLiteralList is called when entering the literalList production.
	EnterLiteralList(c *LiteralListContext)

	// EnterColorV is called when entering the colorV production.
	EnterColorV(c *ColorVContext)

	// EnterVectorV is called when entering the vectorV production.
	EnterVectorV(c *VectorVContext)

	// EnterListV is called when entering the listV production.
	EnterListV(c *ListVContext)

	// EnterListT is called when entering the listT production.
	EnterListT(c *ListTContext)

	// EnterTupleV is called when entering the tupleV production.
	EnterTupleV(c *TupleVContext)

	// EnterTupleLiteralType is called when entering the tupleLiteralType production.
	EnterTupleLiteralType(c *TupleLiteralTypeContext)

	// EnterTupleNamedFieldList is called when entering the tupleNamedFieldList production.
	EnterTupleNamedFieldList(c *TupleNamedFieldListContext)

	// EnterTupleNamedField is called when entering the tupleNamedField production.
	EnterTupleNamedField(c *TupleNamedFieldContext)

	// EnterMapV is called when entering the mapV production.
	EnterMapV(c *MapVContext)

	// EnterMapLiteralList is called when entering the mapLiteralList production.
	EnterMapLiteralList(c *MapLiteralListContext)

	// EnterMapLiteralListItem is called when entering the mapLiteralListItem production.
	EnterMapLiteralListItem(c *MapLiteralListItemContext)

	// EnterMapT is called when entering the mapT production.
	EnterMapT(c *MapTContext)

	// EnterEntityT is called when entering the entityT production.
	EnterEntityT(c *EntityTContext)

	// EnterLocStrV is called when entering the locStrV production.
	EnterLocStrV(c *LocStrVContext)

	// EnterDomainType is called when entering the domainType production.
	EnterDomainType(c *DomainTypeContext)

	// EnterType_ is called when entering the type_ production.
	EnterType_(c *Type_Context)

	// EnterTypeReservedWord is called when entering the typeReservedWord production.
	EnterTypeReservedWord(c *TypeReservedWordContext)

	// EnterGeneral_identifier_token is called when entering the general_identifier_token production.
	EnterGeneral_identifier_token(c *General_identifier_tokenContext)

	// EnterTypeNotReservedWord is called when entering the typeNotReservedWord production.
	EnterTypeNotReservedWord(c *TypeNotReservedWordContext)

	// EnterQualifiedIdent is called when entering the qualifiedIdent production.
	EnterQualifiedIdent(c *QualifiedIdentContext)

	// EnterBasicLit is called when entering the basicLit production.
	EnterBasicLit(c *BasicLitContext)

	// EnterNil_ is called when entering the nil_ production.
	EnterNil_(c *Nil_Context)

	// EnterBoolV is called when entering the boolV production.
	EnterBoolV(c *BoolVContext)

	// EnterInteger is called when entering the integer production.
	EnterInteger(c *IntegerContext)

	// EnterFloat_ is called when entering the float_ production.
	EnterFloat_(c *Float_Context)

	// EnterString_ is called when entering the string_ production.
	EnterString_(c *String_Context)

	// EnterEos is called when entering the eos production.
	EnterEos(c *EosContext)

	// ExitSourceFile is called when exiting the sourceFile production.
	ExitSourceFile(c *SourceFileContext)

	// ExitHeaderFile is called when exiting the headerFile production.
	ExitHeaderFile(c *HeaderFileContext)

	// ExitHeaderDecl is called when exiting the headerDecl production.
	ExitHeaderDecl(c *HeaderDeclContext)

	// ExitDefineType is called when exiting the defineType production.
	ExitDefineType(c *DefineTypeContext)

	// ExitDefineTypeHeader is called when exiting the defineTypeHeader production.
	ExitDefineTypeHeader(c *DefineTypeHeaderContext)

	// ExitDefineFuncPointType is called when exiting the defineFuncPointType production.
	ExitDefineFuncPointType(c *DefineFuncPointTypeContext)

	// ExitDecoratorForTypeDecl is called when exiting the decoratorForTypeDecl production.
	ExitDecoratorForTypeDecl(c *DecoratorForTypeDeclContext)

	// ExitDecoratorCustomDecl is called when exiting the decoratorCustomDecl production.
	ExitDecoratorCustomDecl(c *DecoratorCustomDeclContext)

	// ExitDecoratorAcceptDecl is called when exiting the decoratorAcceptDecl production.
	ExitDecoratorAcceptDecl(c *DecoratorAcceptDeclContext)

	// ExitDecoratorElementDecl is called when exiting the decoratorElementDecl production.
	ExitDecoratorElementDecl(c *DecoratorElementDeclContext)

	// ExitDecoratorForAliasDecl is called when exiting the decoratorForAliasDecl production.
	ExitDecoratorForAliasDecl(c *DecoratorForAliasDeclContext)

	// ExitDefineAlias is called when exiting the defineAlias production.
	ExitDefineAlias(c *DefineAliasContext)

	// ExitDefineAliasHeader is called when exiting the defineAliasHeader production.
	ExitDefineAliasHeader(c *DefineAliasHeaderContext)

	// ExitAliasStmt is called when exiting the aliasStmt production.
	ExitAliasStmt(c *AliasStmtContext)

	// ExitDecoratorForEnumDecl is called when exiting the decoratorForEnumDecl production.
	ExitDecoratorForEnumDecl(c *DecoratorForEnumDeclContext)

	// ExitDefineEnum is called when exiting the defineEnum production.
	ExitDefineEnum(c *DefineEnumContext)

	// ExitDefineEnumHeader is called when exiting the defineEnumHeader production.
	ExitDefineEnumHeader(c *DefineEnumHeaderContext)

	// ExitEnumBlock is called when exiting the enumBlock production.
	ExitEnumBlock(c *EnumBlockContext)

	// ExitDefineTuple is called when exiting the defineTuple production.
	ExitDefineTuple(c *DefineTupleContext)

	// ExitTupleBlock is called when exiting the tupleBlock production.
	ExitTupleBlock(c *TupleBlockContext)

	// ExitDecoratorForEnumElementDecl is called when exiting the decoratorForEnumElementDecl production.
	ExitDecoratorForEnumElementDecl(c *DecoratorForEnumElementDeclContext)

	// ExitEnumStmtDecl is called when exiting the enumStmtDecl production.
	ExitEnumStmtDecl(c *EnumStmtDeclContext)

	// ExitEnumStmt is called when exiting the enumStmt production.
	ExitEnumStmt(c *EnumStmtContext)

	// ExitDecoratorForComponentDecl is called when exiting the decoratorForComponentDecl production.
	ExitDecoratorForComponentDecl(c *DecoratorForComponentDeclContext)

	// ExitDecoratorBridgingDecl is called when exiting the decoratorBridgingDecl production.
	ExitDecoratorBridgingDecl(c *DecoratorBridgingDeclContext)

	// ExitDecoratorCombineDecl is called when exiting the decoratorCombineDecl production.
	ExitDecoratorCombineDecl(c *DecoratorCombineDeclContext)

	// ExitDefineComponent is called when exiting the defineComponent production.
	ExitDefineComponent(c *DefineComponentContext)

	// ExitDefineComponentHeader is called when exiting the defineComponentHeader production.
	ExitDefineComponentHeader(c *DefineComponentHeaderContext)

	// ExitComponentDecl is called when exiting the componentDecl production.
	ExitComponentDecl(c *ComponentDeclContext)

	// ExitComponentFieldDecl is called when exiting the componentFieldDecl production.
	ExitComponentFieldDecl(c *ComponentFieldDeclContext)

	// ExitComponentBlockDecl is called when exiting the componentBlockDecl production.
	ExitComponentBlockDecl(c *ComponentBlockDeclContext)

	// ExitDecoratorForFuncDecl is called when exiting the decoratorForFuncDecl production.
	ExitDecoratorForFuncDecl(c *DecoratorForFuncDeclContext)

	// ExitDefineFunc is called when exiting the defineFunc production.
	ExitDefineFunc(c *DefineFuncContext)

	// ExitFuncHeaderDecl is called when exiting the funcHeaderDecl production.
	ExitFuncHeaderDecl(c *FuncHeaderDeclContext)

	// ExitAnonFuncHeaderDecl is called when exiting the anonFuncHeaderDecl production.
	ExitAnonFuncHeaderDecl(c *AnonFuncHeaderDeclContext)

	// ExitDecoratorForEventDecl is called when exiting the decoratorForEventDecl production.
	ExitDecoratorForEventDecl(c *DecoratorForEventDeclContext)

	// ExitDefineEvent is called when exiting the defineEvent production.
	ExitDefineEvent(c *DefineEventContext)

	// ExitEventHeaderDecl is called when exiting the eventHeaderDecl production.
	ExitEventHeaderDecl(c *EventHeaderDeclContext)

	// ExitDefineGraph is called when exiting the defineGraph production.
	ExitDefineGraph(c *DefineGraphContext)

	// ExitDecoratorForGraph is called when exiting the decoratorForGraph production.
	ExitDecoratorForGraph(c *DecoratorForGraphContext)

	// ExitDeclareGraph is called when exiting the declareGraph production.
	ExitDeclareGraph(c *DeclareGraphContext)

	// ExitDeclareGraphBlock is called when exiting the declareGraphBlock production.
	ExitDeclareGraphBlock(c *DeclareGraphBlockContext)

	// ExitDeclareGraphDefProp is called when exiting the declareGraphDefProp production.
	ExitDeclareGraphDefProp(c *DeclareGraphDefPropContext)

	// ExitDeclareGraphDefFunc is called when exiting the declareGraphDefFunc production.
	ExitDeclareGraphDefFunc(c *DeclareGraphDefFuncContext)

	// ExitGraphFile is called when exiting the graphFile production.
	ExitGraphFile(c *GraphFileContext)

	// ExitImportDecl is called when exiting the importDecl production.
	ExitImportDecl(c *ImportDeclContext)

	// ExitImportFile is called when exiting the importFile production.
	ExitImportFile(c *ImportFileContext)

	// ExitImportPartFile is called when exiting the importPartFile production.
	ExitImportPartFile(c *ImportPartFileContext)

	// ExitGraphDecl is called when exiting the graphDecl production.
	ExitGraphDecl(c *GraphDeclContext)

	// ExitGraphBlock is called when exiting the graphBlock production.
	ExitGraphBlock(c *GraphBlockContext)

	// ExitGraphElementList is called when exiting the graphElementList production.
	ExitGraphElementList(c *GraphElementListContext)

	// ExitDecoratorForFieldDecl is called when exiting the decoratorForFieldDecl production.
	ExitDecoratorForFieldDecl(c *DecoratorForFieldDeclContext)

	// ExitDecoratorReadOnlyDecl is called when exiting the decoratorReadOnlyDecl production.
	ExitDecoratorReadOnlyDecl(c *DecoratorReadOnlyDeclContext)

	// ExitPropertyDecl is called when exiting the propertyDecl production.
	ExitPropertyDecl(c *PropertyDeclContext)

	// ExitFieldDecl is called when exiting the fieldDecl production.
	ExitFieldDecl(c *FieldDeclContext)

	// ExitIdentLiteralValue is called when exiting the identLiteralValue production.
	ExitIdentLiteralValue(c *IdentLiteralValueContext)

	// ExitAnonFuncDecl is called when exiting the anonFuncDecl production.
	ExitAnonFuncDecl(c *AnonFuncDeclContext)

	// ExitFuncDecl is called when exiting the funcDecl production.
	ExitFuncDecl(c *FuncDeclContext)

	// ExitEventDecl is called when exiting the eventDecl production.
	ExitEventDecl(c *EventDeclContext)

	// ExitEventListenHeaderDecl is called when exiting the eventListenHeaderDecl production.
	ExitEventListenHeaderDecl(c *EventListenHeaderDeclContext)

	// ExitSignature is called when exiting the signature production.
	ExitSignature(c *SignatureContext)

	// ExitResult is called when exiting the result production.
	ExitResult(c *ResultContext)

	// ExitParametersWithOut is called when exiting the parametersWithOut production.
	ExitParametersWithOut(c *ParametersWithOutContext)

	// ExitParameterWithOutDecl is called when exiting the parameterWithOutDecl production.
	ExitParameterWithOutDecl(c *ParameterWithOutDeclContext)

	// ExitOutVar is called when exiting the outVar production.
	ExitOutVar(c *OutVarContext)

	// ExitParameters is called when exiting the parameters production.
	ExitParameters(c *ParametersContext)

	// ExitParameterDecl is called when exiting the parameterDecl production.
	ExitParameterDecl(c *ParameterDeclContext)

	// ExitCodeBlock is called when exiting the codeBlock production.
	ExitCodeBlock(c *CodeBlockContext)

	// ExitStatementList is called when exiting the statementList production.
	ExitStatementList(c *StatementListContext)

	// ExitStatement is called when exiting the statement production.
	ExitStatement(c *StatementContext)

	// ExitReturnStmt is called when exiting the returnStmt production.
	ExitReturnStmt(c *ReturnStmtContext)

	// ExitBreakStmt is called when exiting the breakStmt production.
	ExitBreakStmt(c *BreakStmtContext)

	// ExitContinueStmt is called when exiting the continueStmt production.
	ExitContinueStmt(c *ContinueStmtContext)

	// ExitExpressionStmt is called when exiting the expressionStmt production.
	ExitExpressionStmt(c *ExpressionStmtContext)

	// ExitIfStmt is called when exiting the ifStmt production.
	ExitIfStmt(c *IfStmtContext)

	// ExitIfBranchStmt is called when exiting the ifBranchStmt production.
	ExitIfBranchStmt(c *IfBranchStmtContext)

	// ExitElseBranchStmt is called when exiting the elseBranchStmt production.
	ExitElseBranchStmt(c *ElseBranchStmtContext)

	// ExitElseIfBranchStmt is called when exiting the elseIfBranchStmt production.
	ExitElseIfBranchStmt(c *ElseIfBranchStmtContext)

	// ExitForExpression is called when exiting the forExpression production.
	ExitForExpression(c *ForExpressionContext)

	// ExitForExpressionStmt is called when exiting the forExpressionStmt production.
	ExitForExpressionStmt(c *ForExpressionStmtContext)

	// ExitForStmt is called when exiting the forStmt production.
	ExitForStmt(c *ForStmtContext)

	// ExitForClause is called when exiting the forClause production.
	ExitForClause(c *ForClauseContext)

	// ExitRangeClause is called when exiting the rangeClause production.
	ExitRangeClause(c *RangeClauseContext)

	// ExitWhileStmt is called when exiting the whileStmt production.
	ExitWhileStmt(c *WhileStmtContext)

	// ExitLocalVarDecl is called when exiting the localVarDecl production.
	ExitLocalVarDecl(c *LocalVarDeclContext)

	// ExitVarSelfModify is called when exiting the varSelfModify production.
	ExitVarSelfModify(c *VarSelfModifyContext)

	// ExitVarModify is called when exiting the varModify production.
	ExitVarModify(c *VarModifyContext)

	// ExitFuncPointModify is called when exiting the funcPointModify production.
	ExitFuncPointModify(c *FuncPointModifyContext)

	// ExitFuncCallStatement is called when exiting the funcCallStatement production.
	ExitFuncCallStatement(c *FuncCallStatementContext)

	// ExitExpressionBitShiftOp is called when exiting the expressionBitShiftOp production.
	ExitExpressionBitShiftOp(c *ExpressionBitShiftOpContext)

	// ExitExpression is called when exiting the expression production.
	ExitExpression(c *ExpressionContext)

	// ExitPrimaryExpr is called when exiting the primaryExpr production.
	ExitPrimaryExpr(c *PrimaryExprContext)

	// ExitIndex is called when exiting the index production.
	ExitIndex(c *IndexContext)

	// ExitOutVarArgExpr is called when exiting the outVarArgExpr production.
	ExitOutVarArgExpr(c *OutVarArgExprContext)

	// ExitOperand is called when exiting the operand production.
	ExitOperand(c *OperandContext)

	// ExitTypeofExpr is called when exiting the typeofExpr production.
	ExitTypeofExpr(c *TypeofExprContext)

	// ExitLiteralList is called when exiting the literalList production.
	ExitLiteralList(c *LiteralListContext)

	// ExitColorV is called when exiting the colorV production.
	ExitColorV(c *ColorVContext)

	// ExitVectorV is called when exiting the vectorV production.
	ExitVectorV(c *VectorVContext)

	// ExitListV is called when exiting the listV production.
	ExitListV(c *ListVContext)

	// ExitListT is called when exiting the listT production.
	ExitListT(c *ListTContext)

	// ExitTupleV is called when exiting the tupleV production.
	ExitTupleV(c *TupleVContext)

	// ExitTupleLiteralType is called when exiting the tupleLiteralType production.
	ExitTupleLiteralType(c *TupleLiteralTypeContext)

	// ExitTupleNamedFieldList is called when exiting the tupleNamedFieldList production.
	ExitTupleNamedFieldList(c *TupleNamedFieldListContext)

	// ExitTupleNamedField is called when exiting the tupleNamedField production.
	ExitTupleNamedField(c *TupleNamedFieldContext)

	// ExitMapV is called when exiting the mapV production.
	ExitMapV(c *MapVContext)

	// ExitMapLiteralList is called when exiting the mapLiteralList production.
	ExitMapLiteralList(c *MapLiteralListContext)

	// ExitMapLiteralListItem is called when exiting the mapLiteralListItem production.
	ExitMapLiteralListItem(c *MapLiteralListItemContext)

	// ExitMapT is called when exiting the mapT production.
	ExitMapT(c *MapTContext)

	// ExitEntityT is called when exiting the entityT production.
	ExitEntityT(c *EntityTContext)

	// ExitLocStrV is called when exiting the locStrV production.
	ExitLocStrV(c *LocStrVContext)

	// ExitDomainType is called when exiting the domainType production.
	ExitDomainType(c *DomainTypeContext)

	// ExitType_ is called when exiting the type_ production.
	ExitType_(c *Type_Context)

	// ExitTypeReservedWord is called when exiting the typeReservedWord production.
	ExitTypeReservedWord(c *TypeReservedWordContext)

	// ExitGeneral_identifier_token is called when exiting the general_identifier_token production.
	ExitGeneral_identifier_token(c *General_identifier_tokenContext)

	// ExitTypeNotReservedWord is called when exiting the typeNotReservedWord production.
	ExitTypeNotReservedWord(c *TypeNotReservedWordContext)

	// ExitQualifiedIdent is called when exiting the qualifiedIdent production.
	ExitQualifiedIdent(c *QualifiedIdentContext)

	// ExitBasicLit is called when exiting the basicLit production.
	ExitBasicLit(c *BasicLitContext)

	// ExitNil_ is called when exiting the nil_ production.
	ExitNil_(c *Nil_Context)

	// ExitBoolV is called when exiting the boolV production.
	ExitBoolV(c *BoolVContext)

	// ExitInteger is called when exiting the integer production.
	ExitInteger(c *IntegerContext)

	// ExitFloat_ is called when exiting the float_ production.
	ExitFloat_(c *Float_Context)

	// ExitString_ is called when exiting the string_ production.
	ExitString_(c *String_Context)

	// ExitEos is called when exiting the eos production.
	ExitEos(c *EosContext)
}
