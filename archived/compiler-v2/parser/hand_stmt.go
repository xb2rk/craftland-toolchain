package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
)

func (p *handParser) codeBlock() *ast.Block {
	start := p.cur().Span
	p.expect(grammar.TokL_CURLY, "G-068")
	b := &ast.Block{Span: start}
	if !p.at(grammar.TokR_CURLY) {
		b.Stmts = p.statementList()
	}
	p.expect(grammar.TokR_CURLY, "G-068")
	b.Span = handSpan(start, p.toks[p.pos-1].Span)
	return b
}

func (p *handParser) statementList() []ast.Stmt {
	var out []ast.Stmt
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		if p.atAny(grammar.TokSEMI, grammar.TokEOS) {
			p.advance()
		}
		if s := p.statement(); s != nil {
			out = append(out, s)
		}
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	return out
}

func (p *handParser) statement() ast.Stmt {
	switch p.cur().Kind {
	case grammar.TokVAR:
		return p.localVarDecl()
	case grammar.TokRETURN:
		return p.returnStmt()
	case grammar.TokBREAK:
		t := p.advance()
		return &ast.BreakStmt{Span: t.Span}
	case grammar.TokCONTINUE:
		t := p.advance()
		return &ast.ContinueStmt{Span: t.Span}
	case grammar.TokIF:
		return p.ifStmt()
	case grammar.TokFOR:
		return p.forStmt()
	case grammar.TokWHILE:
		return p.whileStmt()
	default:
		return p.exprStatement()
	}
}

func (p *handParser) canStartExpression() bool {
	switch p.cur().Kind {
	case grammar.TokL_PAREN, grammar.TokL_CURLY, grammar.TokTYPEOF,
		grammar.TokTHISENTITY, grammar.TokGLOBALENTITY, grammar.TokLOC_STRING,
		grammar.TokEXCLAMATION, grammar.TokBIT_NOT, grammar.TokPLUS, grammar.TokMINUS,
		grammar.TokNIL_LIT, grammar.TokTRUE, grammar.TokFALSE,
		grammar.TokDECIMAL_LIT, grammar.TokBINARY_LIT, grammar.TokOCTAL_LIT,
		grammar.TokHEX_LIT, grammar.TokIMAGINARY_LIT, grammar.TokRUNE_LIT,
		grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT,
		grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT,
		grammar.TokCOLOR_HEX_LIT, grammar.TokVECTOR2, grammar.TokVECTOR3,
		grammar.TokQUATERNION:
		return true
	}
	return p.atGeneralIdent()
}

func (p *handParser) returnStmt() ast.Stmt {
	start := p.advance().Span
	r := &ast.ReturnStmt{Span: start}
	if p.canStartExpression() {
		e := p.parseExprRetry(followTerm)
		r.Value = &e
	}
	return r
}

func (p *handParser) localVarDecl() ast.Stmt {
	start := p.advance().Span
	nameSpan := p.cur().Span
	name := p.qualifiedIdent()
	v := &ast.VarStmt{Name: name, NameSpan: nameSpan, Span: start}
	if p.at(grammar.TokASSIGN) {
		p.advance()
		v.Init = p.assignRHS()
	} else {
		tr := p.domainType()
		v.Type = &tr
		if p.at(grammar.TokASSIGN) {
			p.advance()
			v.Init = p.assignRHS()
		}
	}
	return v
}

func (p *handParser) assignRHS() ast.Expr {
	if p.atAnonFuncStart() {
		return p.anonFuncDecl()
	}
	return p.parseExprRetry(followTerm)
}

func (p *handParser) anonFuncDecl() ast.Expr {
	start := p.cur().Span
	fn := p.anonFuncHeaderDecl()
	fnBody := p.codeBlock()
	return &ast.FuncLitExpr{
		Func: ast.FuncDecl{
			Name: "", Params: fn.Params, Result: fn.Result, Async: fn.Async,
			Body: fnBody, Span: handSpan(start, p.toks[p.pos-1].Span),
		},
		Span: handSpan(start, p.toks[p.pos-1].Span),
	}
}

func (p *handParser) exprStatement() ast.Stmt {
	start := p.cur().Span
	hasPrefix := false
	mode := ast.CallWait
	if p.atAny(grammar.TokSTART, grammar.TokWAIT) {
		hasPrefix = true
		if p.at(grammar.TokSTART) {
			mode = ast.CallStart
		}
		p.advance()
	}
	e := p.parseExprRetry(followStatement)
	if !hasPrefix {
		if p.atAny(grammar.TokPLUS_PLUS, grammar.TokMINUS_MINUS) {
			op := ast.AssignInc
			if p.at(grammar.TokMINUS_MINUS) {
				op = ast.AssignDec
			}
			tok := p.advance()
			return &ast.AssignStmt{Target: e, Op: op, Span: handSpan(start, tok.Span)}
		}
		if op, ok := compoundAssign[p.cur().Kind]; ok {
			tok := p.advance()
			rhs := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Target: e, Op: op, Value: rhs, Span: handSpan(start, tok.Span)}
		}
		if p.at(grammar.TokASSIGN) {
			tok := p.advance()
			if p.atAnonFuncStart() {
				return &ast.AssignStmt{Target: e, Op: ast.AssignSet, Value: p.anonFuncDecl(), Span: handSpan(start, tok.Span)}
			}
			rhs := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Target: e, Op: ast.AssignSet, Value: rhs, Span: handSpan(start, tok.Span)}
		}
	}
	if call, ok := e.(*ast.CallExpr); ok {
		if hasPrefix {
			return &ast.CallModeStmt{Mode: mode, Call: call, Span: handSpan(start, p.toks[p.pos-1].Span)}
		}
		return &ast.ExprStmt{Expr: call, Span: handSpan(start, p.toks[p.pos-1].Span)}
	}
	p.errorAt(p.cur(), "[G-030] expected call statement")
	return &ast.ExprStmt{Expr: e, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

var compoundAssign = map[grammar.TokenKind]ast.AssignOp{
	grammar.TokPLUS_ASSIGN:   ast.AssignAdd,
	grammar.TokMINUS_ASSIGN:  ast.AssignSub,
	grammar.TokSTAR_ASSIGN:   ast.AssignMul,
	grammar.TokDIV_ASSIGN:    ast.AssignDiv,
	grammar.TokMOD_ASSIGN:    ast.AssignMod,
	grammar.TokAND_ASSIGN:    ast.AssignAnd,
	grammar.TokXOR_ASSIGN:    ast.AssignXor,
	grammar.TokOR_ASSIGN:     ast.AssignOr,
	grammar.TokRSHIFT_ASSIGN: ast.AssignRShift,
	grammar.TokLSHIFT_ASSIGN: ast.AssignLShift,
}

func (p *handParser) ifStmt() ast.Stmt {
	start := p.cur().Span
	ifTok := p.advance()
	// G-077: '{' after the condition head belongs to codeBlock, not tupleV.
	saveNoTuple := p.noTuplePrefix
	p.noTuplePrefix = true
	cond := p.expressionStmt()
	p.noTuplePrefix = saveNoTuple
	thenBlk := p.codeBlock()
	n := &ast.IfStmt{Cond: cond, Then: thenBlk, Span: handSpan(start, ifTok.Span)}
	if p.at(grammar.TokELSE) {
		n.Span = handSpan(start, p.cur().Span)
		p.advance()
		if p.at(grammar.TokIF) {
			child := p.ifStmt().(*ast.IfStmt)
			n.Else = &ast.Block{Stmts: []ast.Stmt{child}, Span: child.Span}
		} else {
			n.Else = p.codeBlock()
		}
		n.Span = handSpan(start, p.toks[p.pos-1].Span)
	}
	return n
}

func (p *handParser) expressionStmt() ast.Expr {
	return p.parseExprRetry(followLCurly)
}

func (p *handParser) forStmt() ast.Stmt {
	start := p.advance().Span // for
	saveNoTuple := p.noTuplePrefix
	p.noTuplePrefix = true // G-077: head '{' belongs to codeBlock
	head := p.forExpressionStmt()
	p.noTuplePrefix = saveNoTuple
	body := p.codeBlock()
	return &ast.ForStmt{
		Bounds: head.Bounds, Key: head.Key, Value: head.Value, Iter: head.Iter,
		KeySpan: head.KeySpan, ValueSpan: head.ValueSpan,
		Body: body, Span: handSpan(start, p.toks[p.pos-1].Span),
	}
}

type forHead struct {
	Bounds    []ast.Expr
	Key       string
	Value     string
	KeySpan   contract.Span
	ValueSpan contract.Span
	Iter      ast.Expr
}

func (p *handParser) forExpressionStmt() forHead {
	if p.at(grammar.TokL_PAREN) {
		p.advance()
		h := p.forExpression()
		p.expect(grammar.TokR_PAREN, "G-036")
		return h
	}
	return p.forExpression()
}

func (p *handParser) forExpression() forHead {
	kSpan := p.cur().Span
	q1 := p.qualifiedIdent()
	if p.at(grammar.TokCOMMA) {
		p.advance()
		vSpan := p.cur().Span
		q2 := p.qualifiedIdent()
		p.expect(grammar.TokIN, "G-037")
		iter := p.parseExprRetry(followLCurlyRParen)
		return forHead{Key: q1, Value: q2, KeySpan: kSpan, ValueSpan: vSpan, Iter: iter}
	}
	p.expect(grammar.TokASSIGN, "G-036")
	e1 := p.parseExprRetry(followComma)
	p.expect(grammar.TokCOMMA, "G-036")
	e2 := p.parseExprRetry(followCommaLCurly)
	bounds := []ast.Expr{e1, e2}
	if p.at(grammar.TokCOMMA) {
		p.advance()
		bounds = append(bounds, p.parseExprRetry(followLCurlyRParen))
	}
	return forHead{Key: q1, KeySpan: kSpan, Bounds: bounds}
}

func (p *handParser) whileStmt() ast.Stmt {
	start := p.advance().Span
	saveNoTuple := p.noTuplePrefix
	p.noTuplePrefix = true // G-077: head '{' belongs to codeBlock
	cond := p.expressionStmt()
	p.noTuplePrefix = saveNoTuple
	body := p.codeBlock()
	return &ast.WhileStmt{Cond: cond, Body: body, Span: handSpan(start, p.toks[p.pos-1].Span)}
}
