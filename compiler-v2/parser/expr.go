package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/lexer"
)

var binaryBP = map[lexer.TokenKind]int{
	lexer.TokOr:  1,
	lexer.TokAnd: 2,
	lexer.TokEq:  3, lexer.TokNeq: 3,
	lexer.TokLt: 4, lexer.TokLe: 4, lexer.TokGt: 4, lexer.TokGe: 4,
	lexer.TokPlus: 5, lexer.TokMinus: 5,
	lexer.TokStar: 6, lexer.TokSlash: 6, lexer.TokPercent: 6,
}

var binaryOp = map[lexer.TokenKind]ast.BinaryOp{
	lexer.TokOr: ast.BinOr, lexer.TokAnd: ast.BinAnd,
	lexer.TokEq: ast.BinEq, lexer.TokNeq: ast.BinNeq,
	lexer.TokLt: ast.BinLt, lexer.TokLe: ast.BinLe,
	lexer.TokGt: ast.BinGt, lexer.TokGe: ast.BinGe,
	lexer.TokPlus: ast.BinAdd, lexer.TokMinus: ast.BinSub,
	lexer.TokStar: ast.BinMul, lexer.TokSlash: ast.BinDiv, lexer.TokPercent: ast.BinMod,
}

func (p *parser) parseExpr(minBP int) ast.Expr {
	left := p.parseUnary()
	for {
		kind := p.cur().Kind
		bp, ok := binaryBP[kind]
		if !ok || bp <= minBP {
			break
		}
		p.advance()
		right := p.parseExpr(bp)
		if left == nil || right == nil {
			return left
		}
		left = &ast.BinaryExpr{
			Op: binaryOp[kind], Left: left, Right: right,
			Span: spanSpan(firstSpan(left), right.NodeSpan()),
		}
	}
	return left
}

func (p *parser) parseUnary() ast.Expr {
	switch p.cur().Kind {
	case lexer.TokNot, lexer.TokMinus:
		opTok := p.advance()
		operand := p.parseUnary()
		if operand == nil {
			return nil
		}
		op := ast.UnNot
		if opTok.Kind == lexer.TokMinus {
			op = ast.UnNeg
		}
		return &ast.UnaryExpr{Op: op, Operand: operand, Span: spanSpan(opTok.Span, operand.NodeSpan())}
	default:
		return p.parsePostfix()
	}
}

func (p *parser) parsePostfix() ast.Expr {
	var expr ast.Expr
	if p.isCompositeStart() {
		expr = p.parseComposite()
	} else {
		expr = p.parsePrimary()
	}
	if expr == nil {
		return nil
	}
	for {
		switch p.cur().Kind {
		case lexer.TokLParen:
			p.advance()
			var args []ast.Expr
			for p.cur().Kind != lexer.TokRParen && p.cur().Kind != lexer.TokEOF {
				if arg := p.parseExpr(0); arg != nil {
					args = append(args, arg)
				} else {
					break
				}
				if p.cur().Kind == lexer.TokComma {
					p.advance()
					continue
				}
				break
			}
			endTok, _ := p.expect(lexer.TokRParen)
			expr = &ast.CallExpr{Callee: expr, Args: args, Span: spanSpan(firstSpan(expr), endTok.Span)}
		case lexer.TokLBracket:
			p.advance()
			idx := p.parseExpr(0)
			endTok, _ := p.expect(lexer.TokRBracket)
			expr = &ast.IndexExpr{Target: expr, Index: idx, Span: spanSpan(firstSpan(expr), endTok.Span)}
		case lexer.TokDot:
			p.advance()
			name, ok := p.expect(lexer.TokIdent)
			if !ok {
				return expr
			}
			expr = &ast.MemberExpr{Target: expr, Name: name.Text, Span: spanSpan(firstSpan(expr), name.Span)}
		case lexer.TokLt:
			if !p.isGenericArgs() {
				return expr
			}
			args, endSpan := p.parseTypeArgs()
			expr = &ast.GenericExpr{Base: expr, Args: args, Span: contract.Span{File: p.file, Start: firstSpan(expr).Start, End: endSpan.End}}
		case lexer.TokAs:
			p.advance()
			typ := p.parseTypeRef()
			expr = &ast.CastExpr{Value: expr, Type: typ, Span: spanSpan(firstSpan(expr), typ.Span)}
		default:
			return expr
		}
	}
}

func (p *parser) parsePrimary() ast.Expr {
	t := p.cur()
	switch t.Kind {
	case lexer.TokInt, lexer.TokFloat, lexer.TokString, lexer.TokBool, lexer.TokNil, lexer.TokColor:
		return p.parseLiteral()
	case lexer.TokIdent:
		p.advance()
		return &ast.IdentExpr{Name: t.Text, Span: t.Span}
	case lexer.TokTypeof:
		p.advance()
		p.expect(lexer.TokLParen)
		typ := p.parseTypeRef()
		end, _ := p.expect(lexer.TokRParen)
		return &ast.TypeofExpr{Type: typ, Span: spanSpan(t.Span, end.Span)}
	case lexer.TokLParen:
		p.advance()
		inner := p.parseExpr(0)
		p.expect(lexer.TokRParen)
		if inner != nil {
			return inner
		}
		return nil
	default:
		p.errorAt(t, contract.DiagInvalidSyntax, "expected expression, got "+t.Kind.String())
		return nil
	}
}

func (p *parser) parseLiteral() *ast.LitExpr {
	t := p.cur()
	kind := ast.LitInt
	switch t.Kind {
	case lexer.TokFloat:
		kind = ast.LitFloat
	case lexer.TokString:
		kind = ast.LitString
	case lexer.TokBool:
		kind = ast.LitBool
	case lexer.TokNil:
		kind = ast.LitNil
	case lexer.TokColor:
		kind = ast.LitColor
	case lexer.TokInt:
		kind = ast.LitInt
	default:
		return nil
	}
	p.advance()
	return &ast.LitExpr{Kind: kind, Text: t.Text, Span: t.Span}
}

// parseTypeRef reads Named<Args>? with lookahead so '<' in comparisons is
// never mistaken for a generic argument list.
func (p *parser) parseTypeRef() ast.TypeRef {
	t := p.cur()
	if t.Kind != lexer.TokIdent {
		p.errorAt(t, contract.DiagInvalidSyntax, "expected type name, got "+t.Kind.String())
		return ast.TypeRef{Span: t.Span}
	}
	p.advance()
	ref := ast.TypeRef{Name: t.Text, Span: t.Span}
	if p.cur().Kind == lexer.TokLt && p.isGenericArgs() {
		args, endSpan := p.parseTypeArgs()
		ref.Args = args
		ref.Span.End = endSpan.End
	}
	if p.cur().Kind == lexer.TokQuestion {
		p.advance()
		ref.Nullable = true
		ref.Span.End = p.prev().Span.End
	}
	return ref
}

func (p *parser) isGenericArgs() bool {
	if p.cur().Kind != lexer.TokLt {
		return false
	}
	depth := 0
	for i := p.pos; i < len(p.toks); i++ {
		k := p.toks[i].Kind
		switch k {
		case lexer.TokLt:
			depth++
		case lexer.TokGt:
			depth--
			if depth == 0 {
				next := lexer.TokEOF
				if i+1 < len(p.toks) {
					next = p.toks[i+1].Kind
				}
				return next == lexer.TokLBrace || next == lexer.TokLParen ||
					next == lexer.TokDot || next == lexer.TokComma ||
					next == lexer.TokRParen || next == lexer.TokSemi ||
					next == lexer.TokNLSEMI || next == lexer.TokEOF ||
					next == lexer.TokQuestion || next == lexer.TokAs ||
					next == lexer.TokAssign || next == lexer.TokRBracket
			}
		case lexer.TokNLSEMI, lexer.TokSemi, lexer.TokLBrace, lexer.TokRBrace, lexer.TokEOF,
			lexer.TokPlus, lexer.TokMinus, lexer.TokStar, lexer.TokSlash, lexer.TokAnd, lexer.TokOr:
			return false
		}
	}
	return false
}

func (p *parser) parseTypeArgs() ([]ast.TypeRef, contract.Span) {
	p.expect(lexer.TokLt)
	var args []ast.TypeRef
	for p.cur().Kind != lexer.TokGt && p.cur().Kind != lexer.TokEOF {
		args = append(args, p.parseTypeRef())
		if p.cur().Kind == lexer.TokComma {
			p.advance()
			continue
		}
		break
	}
	end, _ := p.expect(lexer.TokGt)
	return args, end.Span
}

func (p *parser) isCompositeStart() bool {
	if p.cur().Kind != lexer.TokIdent {
		return false
	}
	prev := lexer.TokEOF
	if p.pos > 0 {
		prev = p.toks[p.pos-1].Kind
	}
	// A composite literal follows an expression position, never a control
	// keyword's condition expression (e.g. "for k, v in nums {").
	allowedPrev := prev == lexer.TokAssign || prev == lexer.TokComma ||
		prev == lexer.TokLParen || prev == lexer.TokLBracket ||
		prev == lexer.TokLBrace || prev == lexer.TokReturn ||
		prev == lexer.TokAs || prev == lexer.TokColon || prev == lexer.TokQuestion
	if !allowedPrev {
		return false
	}
	// Look for Ident<...>{ or Ident{ without consuming tokens.
	i := p.pos + 1
	if i < len(p.toks) && p.toks[i].Kind == lexer.TokLt {
		depth := 0
		for ; i < len(p.toks); i++ {
			switch p.toks[i].Kind {
			case lexer.TokLt:
				depth++
			case lexer.TokGt:
				depth--
				if depth == 0 {
					i++
					return i < len(p.toks) && p.toks[i].Kind == lexer.TokLBrace
				}
			case lexer.TokNLSEMI, lexer.TokSemi, lexer.TokEOF, lexer.TokLBrace:
				return false
			}
		}
		return false
	}
	return i < len(p.toks) && p.toks[i].Kind == lexer.TokLBrace
}

func (p *parser) parseComposite() ast.Expr {
	typ := p.parseTypeRef()
	open, _ := p.expect(lexer.TokLBrace)
	var items []ast.Expr
	for p.cur().Kind != lexer.TokRBrace && p.cur().Kind != lexer.TokEOF {
		if item := p.parseExpr(0); item != nil {
			items = append(items, item)
		} else {
			break
		}
		if p.cur().Kind == lexer.TokComma {
			p.advance()
			continue
		}
		break
	}
	end, _ := p.expect(lexer.TokRBrace)
	return &ast.CompositeExpr{Type: typ, Items: items, Span: spanSpan(open.Span, end.Span)}
}

func firstSpan(e ast.Expr) contract.Span {
	if e == nil {
		return contract.Span{File: contract.FileID(0)}
	}
	return e.NodeSpan()
}
