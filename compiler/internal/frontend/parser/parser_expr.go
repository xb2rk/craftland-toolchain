package parser

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/lexer"
)

// --- literals & composites (GRAMMAR §10) ---

// dialectKindOf maps the AST spelling kind to the value kind
// dialect.LiteralValue carries. The two enums mirror each other
// by construction; this map is the only conversion site.
func dialectKindOf(k ast.LiteralKind) dialect.LiteralKind {
	switch k {
	case ast.LitInt:
		return dialect.LitInt
	case ast.LitFloat:
		return dialect.LitFloat
	case ast.LitImag:
		return dialect.LitImag
	case ast.LitString:
		return dialect.LitString
	case ast.LitRune:
		return dialect.LitRune
	case ast.LitBool:
		return dialect.LitBool
	case ast.LitNil:
		return dialect.LitNil
	case ast.LitColor:
		return dialect.LitColor
	}
	return dialect.LitInt
}

// litTok builds a LiteralExpr from a consumed token (GRAMMAR §10.2).
// The typed value is parsed here, exactly once (Phase 8R
// Increment 4); every later stage consumes Value.
func litTok(kind ast.LiteralKind, tok lexer.Token) *ast.LiteralExpr {
	return &ast.LiteralExpr{
		Kind:  kind,
		Text:  tok.Text,
		Value: ast.ParseLiteralValue(dialectKindOf(kind), tok.Text, false),
		Span_: tok.Span,
	}
}

func (p *parser) basicLit() ast.Expr {
	tok := p.cur()
	switch tok.Kind {
	case lexer.NilLit:
		p.advance()
		return litTok(ast.LitNil, tok)
	case lexer.BoolLit:
		p.advance()
		return litTok(ast.LitBool, tok)
	case lexer.Minus:
		p.advance()
		n := p.cur()
		var kind ast.LiteralKind
		switch n.Kind {
		case lexer.IntLit:
			kind = ast.LitInt
		case lexer.FloatLit:
			kind = ast.LitFloat
		case lexer.ImagLit:
			kind = ast.LitImag
		default:
			p.errorf("expected numeric literal after '-'")
			return &ast.LiteralExpr{Kind: ast.LitInt, Neg: true, Value: ast.ParseLiteralValue(dialect.LitInt, "", true), Span_: tok.Span}
		}
		p.advance()
		return &ast.LiteralExpr{
			Kind:  kind,
			Text:  n.Text,
			Neg:   true,
			Value: ast.ParseLiteralValue(dialectKindOf(kind), n.Text, true),
			Span_: spanBetween(tok.Span, n.Span),
		}
	case lexer.IntLit:
		p.advance()
		return litTok(ast.LitInt, tok)
	case lexer.ImagLit:
		p.advance()
		return litTok(ast.LitImag, tok)
	case lexer.RuneLit:
		p.advance()
		return litTok(ast.LitRune, tok)
	case lexer.FloatLit:
		p.advance()
		return litTok(ast.LitFloat, tok)
	case lexer.StringLit, lexer.RawStringLit:
		p.advance()
		return litTok(ast.LitString, tok)
	case lexer.ColorLit:
		p.advance()
		return litTok(ast.LitColor, tok)
	case lexer.KwVector2, lexer.KwVector3, lexer.KwQuaternion:
		return p.vectorV()
	default:
		p.errorf("expected literal")
		return &ast.LiteralExpr{Kind: ast.LitInt, Value: ast.ParseLiteralValue(dialect.LitInt, "", false), Span_: tok.Span}
	}
}

// braceTail consumes the optional trailing `, eos` before `}` (V1 braceBody).
func (p *parser) braceTail() {
	if p.at(lexer.Comma) {
		p.advance()
		p.eos()
	}
}

// braceElems parses the optional element list of a brace composite
// (opening `{` already consumed by the caller) and consumes the
// closing `}`, returning its span. Shared tail of vectorV/listV/mapV
// (V1 braceBody); body runs with tuple prefixes allowed.
func (p *parser) braceElems(body func()) contract.Span {
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(body)
	}
	p.braceTail()
	return p.expect(lexer.RBrace).Span
}

func (p *parser) exprList() []ast.Expr {
	var elems []ast.Expr
	for {
		elems = append(elems, p.parseExprRetry(followCommaRCurly))
		if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
			break
		}
		p.advance()
	}
	return elems
}

func (p *parser) vectorV() ast.Expr {
	head := p.advance()
	start := head.Span
	p.expect(lexer.LBrace)
	v := &ast.VectorLitExpr{Head: head.Text}
	end := p.braceElems(func() { v.Elems = p.exprList() })
	v.Span_ = spanBetween(start, end)
	return v
}

func (p *parser) listV(typ *ast.DomainType) ast.Expr {
	lb := p.expect(lexer.LBrace)
	l := &ast.ListLitExpr{Type: typ}
	end := p.braceElems(func() { l.Elems = p.exprList() })
	start := lb.Span
	if typ != nil {
		start = typ.Span_
	}
	l.Span_ = spanBetween(start, end)
	return l
}

func (p *parser) mapV(typ *ast.DomainType) ast.Expr {
	lb := p.expect(lexer.LBrace)
	m := &ast.MapLitExpr{Type: typ}
	end := p.braceElems(func() {
		for {
			istart := p.cur().Span
			key := p.parseExprRetry(followColon)
			p.expect(lexer.Colon)
			val := p.parseExprRetry(followCommaRCurly)
			m.Items = append(m.Items, ast.MapItem{Key: key, Value: val,
				Span_: spanBetween(istart, val.Span())})
			if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
				break
			}
			p.advance()
		}
	})
	start := lb.Span
	if typ != nil {
		start = typ.Span_
	}
	m.Span_ = spanBetween(start, end)
	return m
}

func (p *parser) atTupleLiteralTypeStart() bool {
	if !isGeneralIdent(p.cur().Kind) {
		return false
	}
	if p.peek(1).Kind == lexer.LBrace {
		return true
	}
	return p.peek(1).Kind == lexer.Dot && isGeneralIdent(p.peek(2).Kind) && p.peek(3).Kind == lexer.LBrace
}

func (p *parser) tupleVUnnamed() ast.Expr {
	lb := p.cur()
	if lb.Kind != lexer.LBrace || !isGeneralIdent(p.peek(1).Kind) || p.peek(2).Kind != lexer.Assign {
		p.errorf("expected tuple literal")
		return &ast.TupleLitExpr{Span_: lb.Span}
	}
	p.expect(lexer.LBrace)
	t := &ast.TupleLitExpr{}
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() {
			for {
				fstart := p.cur().Span
				fname := p.qualifiedIdent()
				p.expect(lexer.Assign)
				val := p.parseExprRetry(followCommaRCurly)
				t.Fields = append(t.Fields, ast.NamedField{Name: fname, Value: val,
					Span_: spanBetween(fstart, val.Span())})
				if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
					break
				}
				p.advance()
			}
		})
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	t.Span_ = spanBetween(lb.Span, end)
	return t
}

func (p *parser) tupleV() ast.Expr {
	start := p.cur().Span
	t := &ast.TupleLitExpr{}
	if p.peek(1).Kind == lexer.Dot {
		t.Qualifier = p.qualifiedIdent()
		p.advance()
	}
	t.Name = p.qualifiedIdent()
	p.expect(lexer.LBrace)
	if !p.at(lexer.RBrace) {
		p.withTupleAllowed(func() {
			for {
				fstart := p.cur().Span
				fname := p.qualifiedIdent()
				p.expect(lexer.Assign)
				val := p.parseExprRetry(followCommaRCurly)
				t.Fields = append(t.Fields, ast.NamedField{Name: fname, Value: val,
					Span_: spanBetween(fstart, val.Span())})
				if !p.at(lexer.Comma) || p.peek(1).Kind == lexer.RBrace {
					break
				}
				p.advance()
			}
		})
	}
	p.braceTail()
	end := p.expect(lexer.RBrace).Span
	t.Span_ = spanBetween(start, end)
	return t
}

func (p *parser) locStrV() ast.Expr {
	start := p.expect(lexer.KwLocString).Span
	p.expect(lexer.LBrace)
	text := p.parseExprRetry(followComma)
	p.expect(lexer.Comma)
	// V1 listV(): the list may carry its `List<T>` head (LocString{..,
	// List<string>{..}}) or be a bare brace form.
	var args *ast.ListLitExpr
	if p.at(lexer.KwList) && p.peek(1).Kind == lexer.Lt {
		dt := p.domainType()
		args, _ = p.listV(&dt).(*ast.ListLitExpr)
	} else {
		args, _ = p.listV(nil).(*ast.ListLitExpr)
	}
	end := p.expect(lexer.RBrace).Span
	return &ast.LocStringLitExpr{Text: text, Args: args, Span_: spanBetween(start, end)}
}

func (p *parser) braceLiteral() ast.Expr {
	if n, ok := p.specExpr(func() ast.Expr { return p.listV(nil) }); ok {
		return n
	}
	if n, ok := p.specExpr(func() ast.Expr { return p.tupleVUnnamed() }); ok {
		return n
	}
	if n, ok := p.specExpr(func() ast.Expr { return p.tupleV() }); ok {
		return n
	}
	if n, ok := p.specExpr(func() ast.Expr { return p.mapV(nil) }); ok {
		return n
	}
	return p.listV(nil)
}

func (p *parser) specGenericHead(fam ast.GenericFamily) bool {
	return p.specBool(func() bool {
		p.genericType(fam)
		return p.at(lexer.LBrace)
	})
}

func (p *parser) atBasicLitStart() bool {
	switch p.cur().Kind {
	case lexer.NilLit, lexer.BoolLit, lexer.IntLit, lexer.ImagLit, lexer.RuneLit,
		lexer.FloatLit, lexer.StringLit, lexer.RawStringLit, lexer.ColorLit,
		lexer.KwVector2, lexer.KwVector3, lexer.KwQuaternion:
		return true
	case lexer.Minus:
		n := p.peek(1).Kind
		return n == lexer.IntLit || n == lexer.FloatLit
	}
	return false
}

func (p *parser) operand() ast.Expr {
	tok := p.cur()
	switch {
	case p.at(lexer.KwTypeof):
		start := p.advance().Span
		p.expect(lexer.LParen)
		dt := p.domainType()
		end := p.expect(lexer.RParen).Span
		return &ast.TypeofExpr{Type: dt, Span_: spanBetween(start, end)}
	case p.atAny(lexer.KwThisEntity, lexer.KwGlobalEntity):
		p.advance()
		return &ast.EntityRefExpr{Global: tok.Kind == lexer.KwGlobalEntity, Span_: tok.Span}
	case p.at(lexer.KwLocString):
		return p.locStrV()
	case p.at(lexer.LBrace):
		return p.braceLiteral()
	case p.at(lexer.KwList) && p.peek(1).Kind == lexer.Lt && p.specGenericHead(ast.FamilyList):
		dt := p.domainType()
		return p.listV(&dt)
	case p.at(lexer.KwMap) && p.peek(1).Kind == lexer.Lt && p.specGenericHead(ast.FamilyMap):
		dt := p.domainType()
		return p.mapV(&dt)
	case !p.noTuplePrefix && p.atTupleLiteralTypeStart():
		return p.tupleV()
	case p.atBasicLitStart():
		return p.basicLit()
	case isGeneralIdent(tok.Kind):
		name := p.qualifiedIdent()
		return &ast.IdentExpr{Name: name, Span_: tok.Span}
	default:
		p.errorf("expected expression")
		return litTok(ast.LitNil, tok)
	}
}

// --- expressions (GRAMMAR §8) ---

const (
	precLogicalOr  = 1
	precLogicalAnd = 2
	precCompare    = 3
	precBitOr      = 4
	precBitXor     = 5
	precBitAnd     = 6
	precShift      = 7
	precAdd        = 8
	precMul        = 9
	precUnary      = 10
	precPostfix    = 11
	precCall       = 12
	precCast       = 13
)

func (p *parser) parseExpression(minPrec int) ast.Expr {
	if !p.enterDepth() {
		return litTok(ast.LitNil, p.cur())
	}
	defer p.exitDepth()
	return p.parseExpressionInner(minPrec)
}

func (p *parser) parseExpressionInner(minPrec int) ast.Expr {
	left := p.parsePrefix()
	for {
		if p.at(lexer.KwAs) && precCast >= minPrec {
			p.advance()
			dt := p.domainType()
			left = &ast.CastExpr{Value: left, Type: dt,
				Span_: spanBetween(left.Span(), dt.Span_)}
			continue
		}
		if p.at(lexer.LParen) && precCall >= minPrec {
			args := p.callArguments()
			end := p.prevSpan()
			left = &ast.CallExpr{Callee: left, Args: args,
				Span_: spanBetween(left.Span(), end)}
			continue
		}
		if precPostfix >= minPrec {
			if p.at(lexer.Dot) {
				dotSpan := p.cur().Span
				p.advance()
				nameSpan := p.cur().Span
				name := p.qualifiedIdent()
				left = &ast.MemberExpr{Object: left, Name: name, NameSpan: nameSpan, DotSpan: dotSpan,
					Span_: spanBetween(left.Span(), p.prevSpan())}
				continue
			}
			if p.at(lexer.LBracket) {
				left = p.indexExpr(left)
				continue
			}
			if p.at(lexer.Lt) && p.peek(1).Kind != lexer.Lt {
				if args, ok := p.tryGenericPostfix(); ok {
					left = &ast.GenericPostfixExpr{Object: left, Args: args,
						Span_: spanBetween(left.Span(), p.prevSpan())}
					continue
				}
			}
		}
		op, prec, isShift := p.binaryOp()
		if prec == 0 || prec < minPrec {
			break
		}
		opSpan := p.cur().Span
		if isShift {
			p.advance()
			opSpan = spanBetween(opSpan, p.cur().Span)
			p.advance()
		} else {
			p.advance()
		}
		rhs := p.parseExpression(prec + 1)
		left = &ast.BinaryExpr{Op: op, Left: left, Right: rhs, OpSpan: opSpan,
			Span_: spanBetween(left.Span(), rhs.Span())}
	}
	return left
}

func (p *parser) binaryOp() (ast.BinaryOp, int, bool) {
	if p.at(lexer.Lt) && p.peek(1).Kind == lexer.Lt {
		return ast.OpShl, precShift, true
	}
	if p.at(lexer.Gt) && p.peek(1).Kind == lexer.Gt {
		return ast.OpShr, precShift, true
	}
	switch p.cur().Kind {
	case lexer.OrOr:
		return ast.OpOr, precLogicalOr, false
	case lexer.AndAnd:
		return ast.OpAnd, precLogicalAnd, false
	case lexer.Eq:
		return ast.OpEq, precCompare, false
	case lexer.Neq:
		return ast.OpNeq, precCompare, false
	case lexer.Lt:
		return ast.OpLt, precCompare, false
	case lexer.Lte:
		return ast.OpLte, precCompare, false
	case lexer.Gt:
		return ast.OpGt, precCompare, false
	case lexer.Gte:
		return ast.OpGte, precCompare, false
	case lexer.Pipe:
		return ast.OpBitOr, precBitOr, false
	case lexer.Caret:
		return ast.OpBitXor, precBitXor, false
	case lexer.Amp:
		return ast.OpBitAnd, precBitAnd, false
	case lexer.Plus:
		return ast.OpAdd, precAdd, false
	case lexer.Minus:
		return ast.OpSub, precAdd, false
	case lexer.Star:
		return ast.OpMul, precMul, false
	case lexer.Slash:
		return ast.OpDiv, precMul, false
	case lexer.Percent:
		return ast.OpMod, precMul, false
	}
	return 0, 0, false
}

// tryGenericPostfix speculatively parses `< Dom (, Dom)* >` (V1).
func (p *parser) tryGenericPostfix() ([]ast.DomainType, bool) {
	if !p.genericFirst {
		return nil, false
	}
	c := p.save()
	p.advance() // '<'
	var args []ast.DomainType
	ok := true
	for {
		before := len(p.diags)
		dt := p.domainType()
		if len(p.diags) != before {
			ok = false
			break
		}
		args = append(args, dt)
		if p.at(lexer.Comma) {
			p.advance()
			continue
		}
		break
	}
	if ok && p.at(lexer.Gt) {
		p.advance()
		return args, true
	}
	p.restore(c)
	return nil, false
}

func (p *parser) callArguments() []ast.Expr {
	p.expect(lexer.LParen)
	var args []ast.Expr
	p.withTupleAllowed(func() { args = p.callArgumentList() })
	p.expect(lexer.RParen)
	return args
}

func (p *parser) callArgumentList() []ast.Expr {
	var args []ast.Expr
	if !p.at(lexer.RParen) {
		for {
			args = append(args, p.callArgument())
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
			if p.at(lexer.RParen) {
				break
			}
		}
	}
	return args
}

func (p *parser) callArgument() ast.Expr {
	if p.at(lexer.KwOut) && p.peek(1).Kind == lexer.KwVar {
		start := p.cur().Span
		p.outVar()
		nameSpan := p.cur().Span
		name := p.qualifiedIdent()
		return &ast.OutVarArgExpr{Name: name, NameSpan: nameSpan, Span_: spanBetween(start, p.prevSpan())}
	}
	return p.parseExprRetry(followCommaRParen)
}

func (p *parser) indexExpr(object ast.Expr) ast.Expr {
	bracket := p.cur().Span
	p.expect(lexer.LBracket)
	var inner ast.Expr
	p.withTupleAllowed(func() { inner = p.parseExprRetry(followRBracket) })
	end := p.expect(lexer.RBracket).Span
	return &ast.IndexExpr{Object: object, Index: inner, BracketSpan: bracket,
		Span_: spanBetween(object.Span(), end)}
}

func (p *parser) parsePrefix() ast.Expr {
	if p.atAny(lexer.Bang, lexer.Tilde, lexer.Plus, lexer.Minus) {
		if p.at(lexer.Minus) {
			switch p.peek(1).Kind {
			case lexer.IntLit, lexer.FloatLit:
				return p.parsePrimary()
			}
		}
		opTok := p.advance()
		operand := p.parseExpression(precUnary)
		var op ast.UnaryOp
		switch opTok.Kind {
		case lexer.Bang:
			op = ast.OpNot
		case lexer.Tilde:
			op = ast.OpBitNot
		case lexer.Plus:
			op = ast.OpPos
		default:
			op = ast.OpNeg
		}
		return &ast.UnaryExpr{Op: op, Value: operand,
			Span_: spanBetween(opTok.Span, operand.Span())}
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() ast.Expr {
	if p.at(lexer.LParen) {
		if p.peek(1).Kind == lexer.KwOut {
			p.advance()
			var args []ast.Expr
			for {
				args = append(args, p.callArgument())
				if !p.at(lexer.Comma) {
					break
				}
				p.advance()
			}
			p.expect(lexer.RParen)
			if len(args) == 1 {
				return args[0]
			}
			p.errorf("parenthesized out-arg tuple is not a single expression")
			if len(args) > 0 {
				return args[0]
			}
			return litTok(ast.LitNil, p.cur())
		}
		lp := p.advance()
		var inner ast.Expr
		p.withTupleAllowed(func() { inner = p.parseExprRetry(followRParen) })
		rp := p.expect(lexer.RParen).Span
		return &ast.ParenExpr{Value: inner, Span_: spanBetween(lp.Span, rp)}
	}
	return p.operand()
}
