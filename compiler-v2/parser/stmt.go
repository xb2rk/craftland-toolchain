package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/lexer"
)

var assignOps = map[lexer.TokenKind]ast.AssignOp{
	lexer.TokAssign:      ast.AssignSet,
	lexer.TokPlusAssign:  ast.AssignAdd,
	lexer.TokMinusAssign: ast.AssignSub,
	lexer.TokStarAssign:  ast.AssignMul,
	lexer.TokSlashAssign: ast.AssignDiv,
}

func (p *parser) parseBlock() *ast.Block {
	open, ok := p.expect(lexer.TokLBrace)
	b := &ast.Block{Span: open.Span}
	if !ok {
		return b
	}
	for {
		p.skipEOS()
		if p.cur().Kind == lexer.TokRBrace || p.cur().Kind == lexer.TokEOF {
			break
		}
		before := p.pos
		if s := p.parseStmt(); s != nil {
			b.Stmts = append(b.Stmts, s)
		}
		if p.pos == before {
			p.errorAt(p.cur(), contract.DiagUnsupportedFeature, "unsupported statement")
			p.recoverToEOS()
			if p.pos == before {
				p.advance()
			}
		}
		p.skipEOS()
	}
	end, _ := p.expect(lexer.TokRBrace)
	b.Span = spanSpan(open.Span, end.Span)
	return b
}

func (p *parser) parseStmt() ast.Stmt {
	t := p.cur()
	switch t.Kind {
	case lexer.TokVar:
		return p.parseVarStmt(false)
	case lexer.TokIf:
		return p.parseIfStmt()
	case lexer.TokWhile:
		return p.parseWhileStmt()
	case lexer.TokFor:
		return p.parseForStmt()
	case lexer.TokReturn:
		p.advance()
		s := &ast.ReturnStmt{Span: t.Span}
		if !p.atEOS() {
			if v := p.parseExpr(0); v != nil {
				s.Value = &v
				s.Span = spanSpan(t.Span, v.NodeSpan())
			}
		}
		p.skipEOS()
		return s
	case lexer.TokWait, lexer.TokStart:
		p.advance()
		e := p.parseExpr(0)
		call, ok := e.(*ast.CallExpr)
		if !ok {
			p.errorAt(t, contract.DiagInvalidSyntax, "wait/start requires a call")
			return nil
		}
		mode := ast.CallStart
		if t.Kind == lexer.TokWait {
			mode = ast.CallWait
		}
		s := &ast.CallModeStmt{Mode: mode, Call: call, Span: spanSpan(t.Span, call.Span)}
		p.skipEOS()
		return s
	case lexer.TokBreak:
		p.advance()
		p.skipEOS()
		return &ast.BreakStmt{Span: t.Span}
	case lexer.TokContinue:
		p.advance()
		p.skipEOS()
		return &ast.ContinueStmt{Span: t.Span}
	case lexer.TokIdent:
		if p.isLocalTypeDecl() {
			return p.parseVarStmt(true)
		}
		return p.parseExprOrAssignStmt()
	default:
		p.errorAt(t, contract.DiagUnsupportedFeature, "unsupported statement starting with "+t.Kind.String())
		return nil
	}
}

// isLocalTypeDecl distinguishes "Count int = 0" / "var x int" from
// "Count = 0" or "Call()".
func (p *parser) isLocalTypeDecl() bool {
	return p.cur().Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokIdent
}

func (p *parser) parseVarStmt(implicit bool) ast.Stmt {
	t := p.cur()
	if !implicit {
		p.advance() // var
	}
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	s := &ast.VarStmt{Name: name.Text, Span: spanSpan(t.Span, name.Span)}
	if p.cur().Kind == lexer.TokIdent || p.cur().Kind == lexer.TokLt {
		typ := p.parseTypeRef()
		s.Type = &typ
		s.Span.End = typ.Span.End
	}
	if p.cur().Kind == lexer.TokAssign {
		p.advance()
		s.Init = p.parseExpr(0)
		if s.Init != nil {
			s.Span.End = s.Init.NodeSpan().End
		}
	}
	p.skipEOS()
	return s
}

func (p *parser) parseExprOrAssignStmt() ast.Stmt {
	start := p.cur()
	expr := p.parseExpr(0)
	if expr == nil {
		p.recoverToEOS()
		return nil
	}
	if op, ok := assignOps[p.cur().Kind]; ok {
		opTok := p.advance()
		value := p.parseExpr(0)
		s := &ast.AssignStmt{Target: expr, Op: op, Value: value, Span: spanSpan(start.Span, p.prev().Span)}
		if value == nil {
			s.Span = opTok.Span
		}
		p.skipEOS()
		return s
	}
	if p.cur().Kind == lexer.TokPlusPlus || p.cur().Kind == lexer.TokMinusMinus {
		opTok := p.advance()
		op := ast.AssignInc
		if opTok.Kind == lexer.TokMinusMinus {
			op = ast.AssignDec
		}
		s := &ast.AssignStmt{Target: expr, Op: op, Span: spanSpan(start.Span, opTok.Span)}
		p.skipEOS()
		return s
	}
	s := &ast.ExprStmt{Expr: expr, Span: expr.NodeSpan()}
	p.skipEOS()
	return s
}

func (p *parser) parseIfStmt() ast.Stmt {
	start := p.advance() // if
	cond := p.parseExpr(0)
	then := p.parseBlock()
	s := &ast.IfStmt{Cond: cond, Then: then, Span: spanSpan(start.Span, then.Span)}
	if p.cur().Kind == lexer.TokElse {
		p.advance()
		if p.cur().Kind == lexer.TokIf {
			nested := p.parseIfStmt()
			s.Else = &ast.Block{Stmts: []ast.Stmt{nested}, Span: nested.NodeSpan()}
		} else {
			s.Else = p.parseBlock()
		}
		s.Span.End = s.Else.Span.End
	}
	return s
}

func (p *parser) parseWhileStmt() ast.Stmt {
	start := p.advance() // while
	cond := p.parseExpr(0)
	body := p.parseBlock()
	return &ast.WhileStmt{Cond: cond, Body: body, Span: spanSpan(start.Span, body.Span)}
}

func (p *parser) parseForStmt() ast.Stmt {
	start := p.advance() // for
	// for key, value in expr { ... }
	if p.cur().Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokComma &&
		p.peek(2).Kind == lexer.TokIdent && p.peek(3).Kind == lexer.TokIn {
		key := p.advance()
		p.advance() // comma
		val := p.advance()
		p.advance() // in
		iter := p.parseExpr(0)
		body := p.parseBlock()
		return &ast.ForStmt{Key: key.Text, Value: val.Text, Iter: iter, Body: body, Span: spanSpan(start.Span, body.Span)}
	}
	// for i = 1, 10 { ... } or for cond { ... }
	if p.cur().Kind == lexer.TokIdent && p.peek(1).Kind == lexer.TokAssign {
		key := p.advance()
		p.advance() // '='
		var bounds []ast.Expr
		for p.cur().Kind != lexer.TokLBrace && p.cur().Kind != lexer.TokEOF {
			if e := p.parseExpr(0); e != nil {
				bounds = append(bounds, e)
			} else {
				break
			}
			if p.cur().Kind == lexer.TokComma {
				p.advance()
				continue
			}
			break
		}
		body := p.parseBlock()
		return &ast.ForStmt{Key: key.Text, Bounds: bounds, Body: body, Span: spanSpan(start.Span, body.Span)}
	}
	var bounds []ast.Expr
	for p.cur().Kind != lexer.TokLBrace && p.cur().Kind != lexer.TokEOF {
		if e := p.parseExpr(0); e != nil {
			bounds = append(bounds, e)
		} else {
			break
		}
		if p.cur().Kind == lexer.TokComma {
			p.advance()
			continue
		}
		break
	}
	body := p.parseBlock()
	return &ast.ForStmt{Bounds: bounds, Body: body, Span: spanSpan(start.Span, body.Span)}
}
