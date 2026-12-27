package parser

import "craftland/compiler/internal/syntax"

// --- file level ---

func (p *handParser) sourceFile() *syntax.Node {
	if p.looksLikeGraphFile() {
		return ruleNode(syntax.KindSourceFile, p.graphFile())
	}
	return ruleNode(syntax.KindSourceFile, p.headerFile())
}

// looksLikeGraphFile predicts sourceFile's alternative the way ANTLR
// adaptive prediction does: skip imports, decorators and an optional
// STATIC, then check for GRAPH.
func (p *handParser) looksLikeGraphFile() bool {
	savePos := p.pos
	defer func() { p.pos = savePos }()
	for p.at(TokIMPORT) {
		p.advance()
		for !p.atAny(TokSEMI, TokEOS, TokEOF) {
			p.advance()
		}
		if p.atAny(TokSEMI, TokEOS) {
			p.advance()
		}
	}
	for {
		if p.at(TokLBRACKET) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(TokSEMI, TokEOS) {
			p.advance()
			continue
		}
		break
	}
	if p.at(TokSTATIC) {
		p.advance()
	}
	return p.at(TokGRAPH)
}

// skipBracketGroup advances past a balanced [...] group (decorator).
func (p *handParser) skipBracketGroup() {
	depth := 0
	for !p.at(TokEOF) {
		t := p.advance()
		if t.Type == TokLBRACKET {
			depth++
		}
		if t.Type == TokRBRACKET {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (p *handParser) graphFile() *syntax.Node {
	var children []*syntax.Node
	for p.at(TokIMPORT) {
		children = append(children, p.importDecl(), p.eos())
	}
	children = append(children, p.graphDecl(), p.eos(), p.expect(TokEOF))
	return ruleNode(syntax.KindGraphFile, children...)
}

func (p *handParser) headerFile() *syntax.Node {
	var children []*syntax.Node
	for p.at(TokIMPORT) {
		children = append(children, p.importFile(), p.eos())
	}
	children = append(children, p.headerDecl(), p.eos(), p.expect(TokEOF))
	return ruleNode(syntax.KindHeaderFile, children...)
}

func (p *handParser) importDecl() *syntax.Node {
	if p.peek(1).Type == TokRAWSTRING || p.peek(1).Type == TokINTERPRETEDSTRING {
		return ruleNode(syntax.KindImportDecl, p.importFile())
	}
	return ruleNode(syntax.KindImportDecl, p.importPartFile())
}

func (p *handParser) importFile() *syntax.Node {
	return ruleNode(syntax.KindImportFile, p.expect(TokIMPORT), p.stringLit(), p.expect(TokAS), p.qualifiedIdent())
}

func (p *handParser) importPartFile() *syntax.Node {
	children := []*syntax.Node{p.expect(TokIMPORT), p.expect(TokIDENTIFIER)}
	if p.at(TokAS) {
		children = append(children, termOf(p.advance()), p.qualifiedIdent())
	}
	children = append(children, p.expect(TokFROM), p.stringLit())
	return ruleNode(syntax.KindImportPartFile, children...)
}

func (p *handParser) graphDecl() *syntax.Node {
	children := p.decorators(decoratorForGraphCtx)
	if p.at(TokSTATIC) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokGRAPH), p.expect(TokIDENTIFIER), p.graphBlock())
	return ruleNode(syntax.KindGraphDecl, children...)
}

func (p *handParser) graphBlock() *syntax.Node {
	return ruleNode(syntax.KindGraphBlock, p.expect(TokLCURLY), p.graphElementList(), p.expect(TokRCURLY))
}

func (p *handParser) graphElementList() *syntax.Node {
	var children []*syntax.Node
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		var elem *syntax.Node
		switch p.cur().Type {
		case TokFUNC, TokASYNC:
			elem = p.funcDecl()
		case TokEVENT:
			elem = p.eventDecl()
		default:
			elem = p.propertyDecl()
		}
		children = append(children, elem, p.eos())
		if p.pos == before {
			p.advance()
		}
	}
	return ruleNode(syntax.KindGraphElementList, children...)
}

// --- header declarations ---

func (p *handParser) headerDecl() *syntax.Node {
	var children []*syntax.Node
	for {
		kw := p.scanHeaderKeyword()
		if kw == 0 {
			break
		}
		before := p.pos
		var decl *syntax.Node
		switch kw {
		case TokDEFINE:
			decl = p.defineTypeOrFuncPoint()
		case TokALIAS:
			decl = p.defineAlias()
		case TokENUM:
			decl = p.defineEnum()
		case TokTUPLE:
			decl = p.defineTuple()
		case TokCOMPONENT, TokABSTRACT, TokPARTIAL:
			decl = p.defineComponent()
		case TokFUNC, TokASYNC:
			decl = p.defineFunc()
		case TokEVENT:
			decl = p.defineEvent()
		case TokDECLARE:
			decl = p.defineGraph()
		default:
			decl = nil
		}
		if decl == nil {
			break
		}
		children = append(children, decl)
		// Only defineFunc/defineEvent carry their eos here; every other
		// define form ends with an internal eos in its own rule.
		if kw == TokFUNC || kw == TokASYNC || kw == TokEVENT {
			children = append(children, p.eos())
		}
		if p.pos == before {
			p.advance()
		}
	}
	return ruleNode(syntax.KindHeaderDecl, children...)
}

// scanHeaderKeyword returns the token type that starts the next
// header declaration after skipping decorator groups and separators,
// or 0 when no declaration follows.
func (p *handParser) scanHeaderKeyword() int {
	savePos := p.pos
	defer func() { p.pos = savePos }()
	for {
		if p.at(TokLBRACKET) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(TokSEMI, TokEOS) {
			p.advance()
			continue
		}
		break
	}
	switch p.cur().Type {
	case TokDEFINE, TokALIAS, TokENUM, TokTUPLE, TokCOMPONENT, TokABSTRACT,
		TokPARTIAL, TokFUNC, TokASYNC, TokEVENT, TokDECLARE:
		return p.cur().Type
	}
	return 0
}

// defineTypeOrFuncPoint dispatches defineFuncPointType vs defineType:
// a top-level COLON after the type followed by an anonymous func
// header selects the func-pointer form.
func (p *handParser) defineTypeOrFuncPoint() *syntax.Node {
	if p.at(TokDEFINE) && !p.at(TokLBRACKET) && p.defineIsFuncPoint() {
		return p.defineFuncPointType()
	}
	return p.defineType()
}

func (p *handParser) defineIsFuncPoint() bool {
	// Scan from after DEFINE for a depth-0 COLON before statement end.
	depth := 0
	for i := p.pos + 1; i < len(p.toks); i++ {
		t := p.toks[i].Type
		switch t {
		case TokLPAREN, TokLBRACKET, TokLCURLY:
			depth++
		case TokRPAREN, TokRBRACKET, TokRCURLY:
			depth--
		case TokCOLON:
			if depth == 0 {
				n := p.toks[i+1].Type
				return n == TokFUNC || (n == TokASYNC && p.toks[i+2].Type == TokFUNC)
			}
		case TokSEMI, TokEOS, TokEOF:
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

func (p *handParser) defineType() *syntax.Node {
	children := p.decorators(decoratorForType)
	children = append(children, p.defineTypeHeader())
	return ruleNode(syntax.KindDefineType, children...)
}

func (p *handParser) defineTypeHeader() *syntax.Node {
	children := []*syntax.Node{p.expect(TokDEFINE), p.typeRule()}
	if p.at(TokCOLON) {
		children = append(children, termOf(p.advance()), p.domainType())
	}
	children = append(children, p.eos())
	return ruleNode(syntax.KindDefineTypeHeader, children...)
}

func (p *handParser) defineFuncPointType() *syntax.Node {
	return ruleNode(syntax.KindDefineFuncPointType,
		p.expect(TokDEFINE), p.typeRule(), p.expect(TokCOLON), p.anonFuncHeaderDecl(), p.eos())
}

func (p *handParser) defineAlias() *syntax.Node {
	children := p.decorators(decoratorForAlias)
	children = append(children, p.defineAliasHeader())
	return ruleNode(syntax.KindDefineAlias, children...)
}

func (p *handParser) defineAliasHeader() *syntax.Node {
	return ruleNode(syntax.KindDefineAliasHeader,
		p.expect(TokALIAS), p.qualifiedIdent(), p.expect(TokASSIGN), p.aliasStmt(), p.eos())
}

func (p *handParser) defineEnum() *syntax.Node {
	children := p.decorators(decoratorForEnum)
	children = append(children, p.defineEnumHeader())
	return ruleNode(syntax.KindDefineEnum, children...)
}

func (p *handParser) defineEnumHeader() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokPARTIAL) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokENUM), p.domainType(), p.enumBlock())
	return ruleNode(syntax.KindDefineEnumHeader, children...)
}

func (p *handParser) enumBlock() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLCURLY)}
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		children = append(children, p.enumStmtDecl())
		if p.pos == before {
			p.advance()
		}
	}
	children = append(children, p.expect(TokRCURLY), p.eos())
	return ruleNode(syntax.KindEnumBlock, children...)
}

func (p *handParser) enumStmtDecl() *syntax.Node {
	children := p.decorators(decoratorForEnumElement)
	children = append(children, p.enumStmt())
	return ruleNode(syntax.KindEnumStmtDecl, children...)
}

func (p *handParser) enumStmt() *syntax.Node {
	children := []*syntax.Node{p.qualifiedIdent()}
	if p.at(TokASSIGN) {
		children = append(children, termOf(p.advance()), p.basicLit())
	}
	children = append(children, p.eos())
	return ruleNode(syntax.KindEnumStmt, children...)
}

func (p *handParser) defineTuple() *syntax.Node {
	return ruleNode(syntax.KindDefineTuple, p.expect(TokTUPLE), p.domainType(), p.tupleBlock())
}

func (p *handParser) tupleBlock() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLCURLY)}
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		children = append(children, p.fieldDecl(), p.eos())
		if p.pos == before {
			p.advance()
		}
	}
	children = append(children, p.expect(TokRCURLY), p.eos())
	return ruleNode(syntax.KindTupleBlock, children...)
}

func (p *handParser) defineComponent() *syntax.Node {
	children := p.decorators(decoratorForComponent)
	children = append(children, p.defineComponentHeader())
	return ruleNode(syntax.KindDefineComponent, children...)
}

func (p *handParser) defineComponentHeader() *syntax.Node {
	var children []*syntax.Node
	if p.atAny(TokABSTRACT, TokPARTIAL) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokCOMPONENT), p.componentDecl())
	return ruleNode(syntax.KindDefineComponentHeader, children...)
}

func (p *handParser) componentDecl() *syntax.Node {
	return ruleNode(syntax.KindComponentDecl, p.domainType(), p.componentBlockDecl())
}

func (p *handParser) componentBlockDecl() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLCURLY)}
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		var elem *syntax.Node
		elemChildren := p.decorators(decoratorForField)
		elemChildren = append(elemChildren, p.fieldDecl())
		elem = ruleNode(syntax.KindComponentFieldDecl, elemChildren...)
		children = append(children, elem, p.eos())
		if p.pos == before {
			p.advance()
		}
	}
	children = append(children, p.expect(TokRCURLY), p.eos())
	return ruleNode(syntax.KindComponentBlockDecl, children...)
}

func (p *handParser) defineFunc() *syntax.Node {
	children := p.decorators(decoratorForFunc)
	children = append(children, p.funcHeaderDecl())
	return ruleNode(syntax.KindDefineFunc, children...)
}

func (p *handParser) defineEvent() *syntax.Node {
	children := p.decorators(decoratorForEvent)
	children = append(children, p.eventHeaderDecl())
	return ruleNode(syntax.KindDefineEvent, children...)
}

func (p *handParser) eventHeaderDecl() *syntax.Node {
	return ruleNode(syntax.KindEventHeaderDecl, p.expect(TokEVENT), p.qualifiedIdent(), p.parametersRule())
}

func (p *handParser) defineGraph() *syntax.Node {
	children := p.decorators(decoratorForGraphCtx)
	children = append(children, p.declareGraph())
	return ruleNode(syntax.KindDefineGraph, children...)
}

func (p *handParser) declareGraph() *syntax.Node {
	children := []*syntax.Node{p.expect(TokDECLARE)}
	if p.at(TokSTATIC) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokGRAPH), p.expect(TokIDENTIFIER), p.declareGraphBlock())
	return ruleNode(syntax.KindDeclareGraph, children...)
}

func (p *handParser) declareGraphBlock() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLCURLY)}
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		var elem *syntax.Node
		if p.atAnonFuncStart() {
			elem = p.declareGraphDefFunc()
		} else {
			elem = p.declareGraphDefProp()
		}
		children = append(children, elem, p.eos())
		if p.pos == before {
			p.advance()
		}
	}
	children = append(children, p.expect(TokRCURLY), p.eos())
	return ruleNode(syntax.KindDeclareGraphBlock, children...)
}

func (p *handParser) declareGraphDefProp() *syntax.Node {
	return ruleNode(syntax.KindDeclareGraphDefProp, p.qualifiedIdent(), p.domainType())
}

func (p *handParser) declareGraphDefFunc() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokASYNC) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokFUNC), p.qualifiedIdent(), p.signature())
	return ruleNode(syntax.KindDeclareGraphDefFunc, children...)
}
