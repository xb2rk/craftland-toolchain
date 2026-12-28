package parser

import (
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/lexer"
)

// --- statements (GRAMMAR §7) ---

func (p *parser) expressionStmt() ast.Expr {
	return p.parseExprRetry(followLCurly)
}

func (p *parser) codeBlock() *ast.BlockStmt {
	if !p.enterDepth() {
		return &ast.BlockStmt{Span_: p.cur().Span}
	}
	defer p.exitDepth()
	return p.codeBlockInner()
}

func (p *parser) codeBlockInner() *ast.BlockStmt {
	start := p.expect(lexer.LBrace).Span
	b := &ast.BlockStmt{Span_: start}
	if !p.at(lexer.RBrace) {
		b.Stmts = p.statementList()
	}
	end := p.expect(lexer.RBrace).Span
	b.Span_ = spanBetween(start, end)
	return b
}

func (p *parser) statementList() []ast.Stmt {
	return p.stmtListUntil(false)
}

// stmtListUntil parses statements; in a switch clause it also stops at
// CASE/DEFAULT boundaries (GRAMMAR §7.10).
func (p *parser) stmtListUntil(inClause bool) []ast.Stmt {
	var stmts []ast.Stmt
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		if inClause && p.atAny(lexer.KwCase, lexer.KwDefault) {
			break
		}
		before := p.pos
		diagsBefore := len(p.diags)
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
		}
		stmts = append(stmts, p.statement())
		p.eos()
		if len(p.diags) > diagsBefore {
			p.syncToBoundary()
		}
		if p.pos == before {
			p.advance()
		}
	}
	return stmts
}

func (p *parser) statement() ast.Stmt {
	switch p.cur().Kind {
	case lexer.KwVar:
		return p.localVarStmt()
	case lexer.KwReturn:
		return p.returnStmt()
	case lexer.KwBreak:
		tok := p.advance()
		return &ast.BreakStmt{Span_: tok.Span}
	case lexer.KwContinue:
		tok := p.advance()
		return &ast.ContinueStmt{Span_: tok.Span}
	case lexer.KwIf:
		return p.ifStmt()
	case lexer.KwFor:
		return p.forStmt()
	case lexer.KwWhile:
		return p.whileStmt()
	case lexer.KwSwitch:
		return p.switchStmt()
	default:
		return p.exprStatement()
	}
}

func (p *parser) canStartExpression() bool {
	switch p.cur().Kind {
	case lexer.LParen, lexer.LBrace, lexer.KwTypeof, lexer.KwThisEntity,
		lexer.KwGlobalEntity, lexer.KwLocString, lexer.Bang, lexer.Tilde,
		lexer.Plus, lexer.Minus, lexer.NilLit, lexer.BoolLit, lexer.IntLit,
		lexer.ImagLit, lexer.RuneLit, lexer.FloatLit, lexer.StringLit,
		lexer.RawStringLit, lexer.ColorLit, lexer.KwVector2, lexer.KwVector3,
		lexer.KwQuaternion:
		return true
	}
	return isGeneralIdent(p.cur().Kind)
}

func (p *parser) returnStmt() ast.Stmt {
	tok := p.advance() // return
	r := &ast.ReturnStmt{Span_: tok.Span}
	if p.canStartExpression() {
		r.Value = p.parseExprRetry(followTerm)
		r.Span_ = spanBetween(tok.Span, r.Value.Span())
	}
	return r
}

func (p *parser) localVarStmt() ast.Stmt {
	decl := p.localVarDecl()
	return &ast.VarDeclStmt{Decl: decl, Span_: decl.Span_}
}

func (p *parser) localVarDecl() *ast.VarDecl {
	start := p.expect(lexer.KwVar).Span
	nameSpan := p.cur().Span
	d := &ast.VarDecl{Name: p.qualifiedIdent(), NameSpan: nameSpan}
	if p.at(lexer.Assign) {
		p.advance()
		d.Init = p.assignRHS()
	} else {
		dt := p.domainType()
		d.Type = &dt
		if p.at(lexer.Assign) {
			p.advance()
			d.Init = p.assignRHS()
		}
	}
	end := start
	if d.Init != nil {
		end = d.Init.Span()
	} else if d.Type != nil {
		end = d.Type.Span_
	}
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) assignRHS() ast.Expr {
	if p.atAnonFuncStart() {
		return p.anonFuncDecl()
	}
	return p.parseExprRetry(followTerm)
}

func (p *parser) anonFuncDecl() *ast.AnonFuncExpr {
	start := p.cur().Span
	async, sig := p.anonFuncHeader()
	body := p.codeBlock()
	return &ast.AnonFuncExpr{Async: async, Sig: sig, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func assignOpFor(k lexer.Kind) (ast.AssignOp, bool) {
	switch k {
	case lexer.Assign:
		return ast.AssignOpEq, true
	case lexer.PlusEq:
		return ast.AssignOpAdd, true
	case lexer.MinusEq:
		return ast.AssignOpSub, true
	case lexer.StarEq:
		return ast.AssignOpMul, true
	case lexer.SlashEq:
		return ast.AssignOpDiv, true
	case lexer.PercentEq:
		return ast.AssignOpMod, true
	case lexer.AmpEq:
		return ast.AssignOpBitAnd, true
	case lexer.PipeEq:
		return ast.AssignOpBitOr, true
	case lexer.CaretEq:
		return ast.AssignOpBitXor, true
	case lexer.ShlEq:
		return ast.AssignOpShl, true
	case lexer.ShrEq:
		return ast.AssignOpShr, true
	}
	return 0, false
}

// exprStatement parses varSelfModify/varModify/funcPointModify/
// funcCallStatement forms (V1 exprStatement, GRAMMAR §7.3/§7.4/§7.6).
func (p *parser) exprStatement() ast.Stmt {
	kind := ast.CallPlain
	hasPrefix := false
	start := p.cur().Span
	if p.atAny(lexer.KwStart, lexer.KwWait) {
		if p.at(lexer.KwStart) {
			kind = ast.CallStart
		} else {
			kind = ast.CallWait
		}
		p.advance()
		hasPrefix = true
	}
	e := p.parseExprRetry(followStatement)
	if !hasPrefix {
		if p.atAny(lexer.PlusPlus, lexer.MinusMinus) {
			incTok := p.advance()
			return &ast.SelfModifyStmt{Target: e, Inc: incTok.Kind == lexer.PlusPlus,
				Span_: spanBetween(start, incTok.Span)}
		}
		if op, ok := assignOpFor(p.cur().Kind); ok && op != ast.AssignOpEq {
			p.advance()
			val := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Op: op, Target: e, Value: val,
				Span_: spanBetween(start, val.Span())}
		}
		if p.at(lexer.Assign) {
			p.advance()
			if p.atAnonFuncStart() {
				fn := p.anonFuncDecl()
				return &ast.FuncPointAssignStmt{Target: e, Value: fn,
					Span_: spanBetween(start, fn.Span_)}
			}
			val := p.parseExprRetry(followTerm)
			return &ast.AssignStmt{Op: ast.AssignOpEq, Target: e, Value: val,
				Span_: spanBetween(start, val.Span())}
		}
	}
	if call, ok := e.(*ast.CallExpr); ok {
		return &ast.CallStmt{Kind: kind, Callee: call.Callee, Args: call.Args,
			Span_: spanBetween(start, call.Span_)}
	}
	p.errorf("expected call, assignment, or ++/-- statement")
	if hasPrefix {
		return &ast.CallStmt{Kind: kind, Callee: e, Span_: spanBetween(start, e.Span())}
	}
	return &ast.ExprStmt{Expr: e, Span_: e.Span()}
}

func (p *parser) ifStmt() ast.Stmt {
	first := p.ifBranchStmt()
	result := first
	tail := result
	for p.at(lexer.KwElse) {
		elseSpan := p.cur().Span
		if p.peek(1).Kind == lexer.KwIf {
			p.advance() // else
			sub := p.ifBranchStmt()
			tail.Else = sub
			tail.ElseSpan = elseSpan
			tail = sub
			continue
		}
		p.advance() // else
		tail.Else = p.codeBlock()
		tail.ElseSpan = elseSpan
		break
	}
	result.Span_ = spanBetween(result.Span_, p.prevSpan())
	return result
}

// withHeadRetry retries parseHead with tuple prefixes disallowed when the
// first attempt consumed tokens ambiguously (V1 noTuplePrefix retry).
// parseTail runs with normal tuple-prefix mode in both attempts.
func (p *parser) withHeadRetry(parseHead func(), parseTail func()) {
	c := p.save()
	parseHead()
	parseTail()
	if p.checkpointClean(c) {
		return
	}
	p.restore(c)
	p.noTuplePrefix = true
	parseHead()
	p.noTuplePrefix = false
	parseTail()
}

// ifBranchStmt retries the head with tuple prefixes disallowed when
// the block '{' was eaten as a tuple literal (V1 ifBranchStmt).
func (p *parser) ifBranchStmt() *ast.IfStmt {
	var ifTok lexer.Token
	var head ast.Expr
	var block *ast.BlockStmt
	p.withHeadRetry(func() {
		ifTok = p.expect(lexer.KwIf)
		head = p.expressionStmt()
	}, func() {
		block = p.codeBlock()
	})
	return &ast.IfStmt{Cond: head, Then: block, Span_: spanBetween(ifTok.Span, block.Span_)}
}

func (p *parser) forStmt() ast.Stmt {
	var forTok lexer.Token
	var head *forHead
	var block *ast.BlockStmt
	p.withHeadRetry(func() {
		forTok = p.expect(lexer.KwFor)
		head = p.forExpressionStmt()
	}, func() {
		block = p.codeBlock()
	})
	return finishFor(forTok, head, block)
}

func finishFor(forTok lexer.Token, head *forHead, block *ast.BlockStmt) ast.Stmt {
	s := &ast.ForStmt{Paren: head.paren, Range: head.rng, Clause: head.clause, Body: block,
		Span_: spanBetween(forTok.Span, block.Span_)}
	return s
}

type forHead struct {
	paren  bool
	rng    *ast.RangeClause
	clause *ast.ForClause
}

func (p *parser) forExpressionStmt() *forHead {
	if p.at(lexer.LParen) {
		p.advance()
		h := p.forExpression()
		h.paren = true
		p.expect(lexer.RParen)
		return h
	}
	return p.forExpression()
}

func (p *parser) forExpression() *forHead {
	start := p.cur().Span
	q1 := p.qualifiedIdent()
	if p.at(lexer.Comma) {
		p.advance()
		valSpan := p.cur().Span
		q2 := p.qualifiedIdent()
		p.expect(lexer.KwIn)
		expr := p.parseExprRetry(followLCurlyRParen)
		return &forHead{rng: &ast.RangeClause{Key: q1, KeySpan: start, Value: q2, ValSpan: valSpan, Expr: expr,
			Span_: spanBetween(start, expr.Span())}}
	}
	p.expect(lexer.Assign)
	e1 := p.parseExprRetry(followComma)
	p.expect(lexer.Comma)
	e2 := p.parseExprRetry(followCommaLCurly)
	cl := &ast.ForClause{Var: q1, VarSpan: start, Start: e1, End: e2}
	end := e2.Span()
	if p.at(lexer.Comma) {
		p.advance()
		cl.Step = p.parseExprRetry(followLCurlyRParen)
		end = cl.Step.Span()
	}
	cl.Span_ = spanBetween(start, end)
	return &forHead{clause: cl}
}

func (p *parser) whileStmt() ast.Stmt {
	var whileTok lexer.Token
	var head ast.Expr
	var block *ast.BlockStmt
	p.withHeadRetry(func() {
		whileTok = p.expect(lexer.KwWhile)
		head = p.expressionStmt()
	}, func() {
		block = p.codeBlock()
	})
	return &ast.WhileStmt{Cond: head, Body: block, Span_: spanBetween(whileTok.Span, block.Span_)}
}

func (p *parser) switchStmt() ast.Stmt {
	start := p.expect(lexer.KwSwitch).Span
	// Subject ambiguity (`switch Point{...} {` vs `switch value {`):
	// try the tuple-literal reading first (stock accepts tuple
	// subjects, probe 2026-12-27); if it does not parse cleanly to
	// the block '{', rewind and parse with tuple prefixes disallowed
	// so the block is not eaten as `value{...}` (V1 head-retry).
	var subject ast.Expr
	p.withHeadRetry(func() {
		subject = p.expressionStmt()
	}, func() {
		p.expect(lexer.LBrace)
	})
	s := &ast.SwitchStmt{Subject: subject}
	for !p.at(lexer.RBrace) && !p.at(lexer.EOF) {
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
			continue
		}
		cl := ast.SwitchClause{Span_: p.cur().Span}
		if p.at(lexer.KwCase) {
			p.advance()
			cl.Value = p.parseExprRetry(followColon)
		} else if p.at(lexer.KwDefault) {
			p.advance()
		} else {
			p.errorf("expected case or default")
			p.advance()
			continue
		}
		p.expect(lexer.Colon)
		cl.Body = p.stmtListUntil(true)
		s.Clauses = append(s.Clauses, cl)
	}
	end := p.expect(lexer.RBrace).Span
	s.Span_ = spanBetween(start, end)
	return s
}
