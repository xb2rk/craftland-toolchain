package parser

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/lexer"
)

// --- types (GRAMMAR §9) ---

func (p *parser) domainType() ast.DomainType {
	if !p.enterDepth() {
		return ast.DomainType{Span_: p.cur().Span}
	}
	defer p.exitDepth()
	return p.domainTypeInner()
}

func (p *parser) domainTypeInner() ast.DomainType {
	start := p.cur().Span
	dt := ast.DomainType{}
	if isGeneralIdent(p.cur().Kind) && p.peek(1).Kind == lexer.Dot {
		dt.Qualifier = p.qualifiedIdent()
		p.advance() // '.'
	}
	dt.Type = p.typeRule()
	dt.Span_ = spanBetween(start, dt.Type.Span_)
	return dt
}

func (p *parser) typeRule() ast.TypeRef {
	start := p.cur().Span
	switch {
	case p.at(lexer.KwEntity) && p.peek(1).Kind == lexer.Lt:
		return p.genericType(ast.FamilyEntity)
	case p.at(lexer.KwList) && p.peek(1).Kind == lexer.Lt:
		return p.genericType(ast.FamilyList)
	case p.at(lexer.KwMap) && p.peek(1).Kind == lexer.Lt:
		return p.genericType(ast.FamilyMap)
	case isReservedTypeWord(p.cur().Kind):
		tok := p.advance()
		return ast.TypeRef{Kind: ast.TypeReserved, Name: tok.Text, Span_: tok.Span}
	case p.atAnonFuncStart():
		async, sig := p.anonFuncHeader()
		return ast.TypeRef{Kind: ast.TypeFunc, Func: &ast.FuncTypeRef{Async: async, Sig: sig},
			Span_: spanBetween(start, p.prevSpan())}
	case isGeneralIdent(p.cur().Kind):
		tok := p.advance()
		return ast.TypeRef{Kind: ast.TypeNamed, Name: tok.Text, Span_: tok.Span}
	default:
		p.errorf("expected type")
		return ast.TypeRef{Kind: ast.TypeNamed, Span_: start}
	}
}

func (p *parser) genericType(fam ast.GenericFamily) ast.TypeRef {
	head := p.advance() // List/Map/entity token
	p.expect(lexer.Lt)
	tr := ast.TypeRef{Kind: ast.TypeGeneric, Name: fam.String(), Family: fam, Span_: head.Span}
	tr.Args = append(tr.Args, p.domainType())
	if fam == ast.FamilyMap {
		p.expect(lexer.Comma)
		tr.Args = append(tr.Args, p.domainType())
	}
	gt := p.expect(lexer.Gt)
	tr.Span_ = spanBetween(head.Span, gt.Span)
	return tr
}

// --- signatures & parameters (GRAMMAR §6) ---

func (p *parser) outVar() {
	p.expect(lexer.KwOut)
	p.expect(lexer.KwVar)
}

func (p *parser) paramWithOutDecl() ast.ParamWithOut {
	start := p.cur().Span
	prm := ast.ParamWithOut{}
	if p.at(lexer.KwOut) {
		p.outVar()
		prm.Out = true
	}
	prm.NameSpan = p.cur().Span
	prm.Name = p.qualifiedIdent()
	prm.Type = p.domainType()
	if p.at(lexer.Assign) {
		p.advance()
		prm.Default = p.basicLit()
	}
	if prm.Default != nil {
		prm.Span_ = spanBetween(start, prm.Default.Span())
	} else {
		prm.Span_ = spanBetween(start, prm.Type.Span_)
	}
	return prm
}

func (p *parser) paramsWithOut() []ast.ParamWithOut {
	p.expect(lexer.LParen)
	var params []ast.ParamWithOut
	if !p.at(lexer.RParen) {
		for {
			params = append(params, p.paramWithOutDecl())
			if !p.at(lexer.Comma) {
				break
			}
			// No trailing comma in parameter lists (stock probe
			// 2026-12-27: `)` after comma is a parse error).
			p.advance()
		}
	}
	p.expect(lexer.RParen)
	return params
}

func (p *parser) eventParams() []ast.Param {
	p.expect(lexer.LParen)
	var params []ast.Param
	if !p.at(lexer.RParen) {
		for {
			start := p.cur().Span
			name := p.qualifiedIdent()
			dt := p.domainType()
			params = append(params, ast.Param{Name: name, NameSpan: start, Type: dt, Span_: spanBetween(start, dt.Span_)})
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
		}
	}
	p.expect(lexer.RParen)
	return params
}

func (p *parser) signature() ast.Signature {
	sig := ast.Signature{Params: p.paramsWithOut()}
	if p.atDomainTypeStart() {
		dt := p.domainType()
		sig.Result = &dt
	}
	return sig
}

// eatAsync consumes an optional `async` prefix.
func (p *parser) eatAsync() bool {
	if p.at(lexer.KwAsync) {
		p.advance()
		return true
	}
	return false
}

func (p *parser) funcHeader() (async bool, name string, sig ast.Signature, start, nameSpan contract.Span) {
	start = p.cur().Span
	async = p.eatAsync()
	p.expect(lexer.KwFunc)
	nameSpan = p.cur().Span
	name = p.qualifiedIdent()
	sig = p.signature()
	return async, name, sig, start, nameSpan
}

func (p *parser) anonFuncHeader() (async bool, sig ast.Signature) {
	async = p.eatAsync()
	p.expect(lexer.KwFunc)
	sig = p.signature()
	return async, sig
}

// aliasStmt / parseAlias: `|` prec 1, `&` prec 2, parens (V1 parseAlias).
func (p *parser) aliasStmt() ast.AliasExpr { return p.parseAlias(1) }

func (p *parser) parseAlias(minPrec int) ast.AliasExpr {
	var left ast.AliasExpr
	if p.at(lexer.LParen) {
		lp := p.advance()
		inner := p.parseAlias(0)
		rp := p.expect(lexer.RParen)
		left = &ast.AliasParenExpr{Inner: inner, Span_: spanBetween(lp.Span, rp.Span)}
	} else {
		dt := p.domainType()
		left = &ast.AliasTypeExpr{Type: dt, Span_: dt.Span_}
	}
	for {
		var op ast.AliasOp
		prec := 0
		switch p.cur().Kind {
		case lexer.Pipe:
			op, prec = ast.AliasOr, 1
		case lexer.Amp:
			op, prec = ast.AliasAnd, 2
		}
		if prec == 0 || prec < minPrec {
			break
		}
		p.advance()
		right := p.parseAlias(prec + 1)
		left = &ast.AliasBinaryExpr{Op: op, Left: left, Right: right,
			Span_: spanBetween(left.Span(), right.Span())}
	}
	return left
}
