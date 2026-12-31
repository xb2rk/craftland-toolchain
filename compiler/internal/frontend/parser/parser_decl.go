package parser

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/lexer"
)

// --- graph declaration (GRAMMAR §3.1/§5) ---

func (p *parser) spanFromDecorators(decs []ast.Decorator, fallback contract.Span) contract.Span {
	if len(decs) > 0 {
		return decs[0].Span_
	}
	return fallback
}

func (p *parser) graphDecl() *ast.GraphDecl {
	decs := p.parseDecorators()
	static := false
	start := p.spanFromDecorators(decs, p.cur().Span)
	if p.at(lexer.KwStatic) {
		p.advance()
		static = true
	}
	p.expect(lexer.KwGraph)
	name := p.plainIdent()
	p.expect(lexer.LBrace)
	body := p.graphElementList()
	rb := p.expect(lexer.RBrace)
	return &ast.GraphDecl{Static: static, Name: name, Body: body, Decorators: decs,
		Span_: spanBetween(start, rb.Span)}
}

func (p *parser) graphElementList() []ast.Decl {
	var elems []ast.Decl
	p.listLoop(func() bool {
		return p.at(lexer.RBrace) || p.at(lexer.EOF)
	}, true, func() bool {
		var elem ast.Decl
		switch p.graphElementKind() {
		case lexer.KwFunc, lexer.KwAsync:
			elem = p.decoratedFuncDecl()
		case lexer.KwEvent:
			elem = p.eventListenerDecl()
		case lexer.KwEnum:
			// Enum decls are header-file forms; inside a
			// graph body stock reports one plain syntax
			// error at the enum keyword (probe I4P17).
			p.errorf("enum declaration not allowed in graph body")
			p.skipEnumBody()
		default:
			elem = p.propertyDecl()
		}
		if elem != nil {
			elems = append(elems, elem)
		}
		p.eos()
		return true
	})
	return elems
}

// graphElementKind peeks past any leading decorator
// groups to the construct keyword, so decorated func
// members ([deprecated], [preview], platform markers)
// dispatch like bare ones instead of falling into the
// field path.
func (p *parser) graphElementKind() lexer.Kind {
	save := p.pos
	defer func() { p.pos = save }()
	for p.at(lexer.LBracket) {
		p.skipBracketGroup()
		for p.at(lexer.EOS) || p.at(lexer.Semi) {
			p.advance()
		}
	}
	return p.cur().Kind
}

// skipEnumBody advances past an enum declaration body
// (current token is the enum keyword, possibly after
// decorators) through its matching closing brace.
func (p *parser) skipEnumBody() {
	for !p.at(lexer.EOF) && !p.at(lexer.LBrace) {
		p.advance()
	}
	depth := 0
	for !p.at(lexer.EOF) {
		t := p.advance()
		if t.Kind == lexer.LBrace {
			depth++
		}
		if t.Kind == lexer.RBrace {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

// decoratedFuncDecl parses leading decorators plus a
// func member, attaching the decorators to the decl.
func (p *parser) decoratedFuncDecl() ast.Decl {
	decs := p.parseDecorators()
	d := p.funcDecl().(*ast.FuncDecl)
	d.Decorators = decs
	if len(decs) > 0 {
		d.Span_ = spanBetween(decs[0].Span_, d.Span_)
	}
	return d
}

// --- header declarations (GRAMMAR §3.2/§4) ---

func (p *parser) headerDecls() []ast.Decl {
	var decls []ast.Decl
	p.listLoop(func() bool {
		_, ok := p.scanHeaderKeyword()
		return !ok
	}, true, func() bool {
		kw, _ := p.scanHeaderKeyword()
		var d ast.Decl
		switch kw {
		case lexer.KwDefine:
			d = p.defineTypeOrFuncPoint()
		case lexer.KwAlias:
			d = p.defineAlias()
		case lexer.KwEnum:
			d = p.defineEnum()
		case lexer.KwTuple:
			d = p.defineTuple()
		case lexer.KwComponent, lexer.KwAbstract, lexer.KwPartial:
			d = p.defineComponent()
		case lexer.KwFunc, lexer.KwAsync:
			d = p.defineFuncHeader()
		case lexer.KwEvent:
			d = p.defineEventHeader()
		case lexer.KwDeclare:
			d = p.defineDeclareGraph()
		}
		if d == nil {
			return false
		}
		decls = append(decls, d)
		if kw == lexer.KwFunc || kw == lexer.KwAsync || kw == lexer.KwEvent {
			p.eos()
		}
		return true
	})
	return decls
}

func (p *parser) scanHeaderKeyword() (lexer.Kind, bool) {
	save := p.pos
	defer func() { p.pos = save }()
	for {
		if p.at(lexer.LBracket) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(lexer.Semi, lexer.EOS) {
			p.advance()
			continue
		}
		break
	}
	switch p.cur().Kind {
	case lexer.KwDefine, lexer.KwAlias, lexer.KwEnum, lexer.KwTuple,
		lexer.KwComponent, lexer.KwAbstract, lexer.KwPartial,
		lexer.KwFunc, lexer.KwAsync, lexer.KwEvent, lexer.KwDeclare:
		return p.cur().Kind, true
	}
	return lexer.Invalid, false
}

func (p *parser) defineTypeOrFuncPoint() ast.Decl {
	if p.at(lexer.KwDefine) && p.defineIsFuncPoint() {
		return p.defineFuncPointType()
	}
	return p.defineType()
}

// defineIsFuncPoint scans for a depth-0 COLON followed by an anonymous
// func header before the statement end.
func (p *parser) defineIsFuncPoint() bool {
	depth := 0
	for i := p.pos + 1; i < len(p.toks); i++ {
		t := p.toks[i].Kind
		switch t {
		case lexer.LParen, lexer.LBracket, lexer.LBrace:
			depth++
		case lexer.RParen, lexer.RBracket, lexer.RBrace:
			depth--
		case lexer.Colon:
			if depth == 0 {
				if i+1 >= len(p.toks) {
					return false
				}
				n := p.toks[i+1].Kind
				return n == lexer.KwFunc || (n == lexer.KwAsync && i+2 < len(p.toks) && p.toks[i+2].Kind == lexer.KwFunc)
			}
		case lexer.Semi, lexer.EOS, lexer.EOF:
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

func (p *parser) defineType() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.expect(lexer.KwDefine).Span)
	name := p.typeRule()
	d := &ast.DefineTypeDecl{Name: name, Decorators: decs}
	if p.at(lexer.Colon) {
		p.advance()
		dt := p.domainType()
		d.Domain = &dt
	}
	p.eos()
	d.Span_ = spanBetween(start, p.prevSpan())
	return d
}

func (p *parser) defineFuncPointType() ast.Decl {
	start := p.expect(lexer.KwDefine).Span
	name := p.typeRule()
	p.expect(lexer.Colon)
	async, sig := p.anonFuncHeader()
	p.eos()
	return &ast.DefineFuncPointDecl{Name: name, Async: async, Sig: sig,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineAlias() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	p.expect(lexer.KwAlias)
	name := p.qualifiedIdent()
	p.expect(lexer.Assign)
	typ := p.aliasStmt()
	p.eos()
	return &ast.AliasDecl{Name: name, Type: typ, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineEnum() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	d := &ast.EnumDecl{Decorators: decs}
	if p.at(lexer.KwPartial) {
		p.advance()
		d.Partial = true
	}
	p.expect(lexer.KwEnum)
	d.Name = p.domainType()
	p.expect(lexer.LBrace)
	p.listLoop(func() bool {
		return p.at(lexer.RBrace) || p.at(lexer.EOF)
	}, false, func() bool {
		d.Members = append(d.Members, p.enumStmtDecl())
		return true
	})
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) enumStmtDecl() ast.EnumMember {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	m := ast.EnumMember{Name: p.qualifiedIdent(), Decorators: decs}
	if p.at(lexer.Assign) {
		p.advance()
		m.Value = p.basicLit()
	}
	p.eos()
	m.Span_ = spanBetween(start, p.prevSpan())
	return m
}

func (p *parser) defineTuple() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	p.expect(lexer.KwTuple)
	name := p.domainType()
	p.expect(lexer.LBrace)
	d := &ast.TupleDecl{Name: name, Decorators: decs}
	p.listLoop(func() bool {
		return p.at(lexer.RBrace) || p.at(lexer.EOF)
	}, false, func() bool {
		d.Fields = append(d.Fields, *p.fieldDecl())
		p.eos()
		return true
	})
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) defineComponent() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	d := &ast.ComponentDecl{Decorators: decs}
	if p.atAny(lexer.KwAbstract, lexer.KwPartial) {
		d.Modifier = p.advance().Text
		if d.Modifier == "partial" && p.at(lexer.KwEnum) {
			// `partial enum` parses (stock rejects it
			// semantically as PartialTypeNotMatch).
			ed := p.defineEnum().(*ast.EnumDecl)
			ed.Partial = true
			return ed
		}
	}
	p.expect(lexer.KwComponent)
	d.Name = p.domainType()
	p.expect(lexer.LBrace)
	p.listLoop(func() bool {
		return p.at(lexer.RBrace) || p.at(lexer.EOF)
	}, false, func() bool {
		fdecs := p.parseDecorators()
		fd := p.fieldDecl()
		fd.Decorators = fdecs
		d.Fields = append(d.Fields, *fd)
		p.eos()
		return true
	})
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) defineFuncHeader() ast.Decl {
	decs := p.parseDecorators()
	async, name, sig, start, nameSpan := p.funcHeader()
	start = p.spanFromDecorators(decs, start)
	return &ast.FuncHeaderDecl{Async: async, Name: name, NameSpan: nameSpan, Sig: sig, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineEventHeader() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	p.expect(lexer.KwEvent)
	name := p.qualifiedIdent()
	params := p.eventParams()
	return &ast.EventHeaderDecl{Name: name, Params: params, Decorators: decs,
		Span_: spanBetween(start, p.prevSpan())}
}

func (p *parser) defineDeclareGraph() ast.Decl {
	decs := p.parseDecorators()
	start := p.spanFromDecorators(decs, p.cur().Span)
	p.expect(lexer.KwDeclare)
	d := &ast.DeclareGraphDecl{Decorators: decs}
	if p.at(lexer.KwStatic) {
		p.advance()
		d.Static = true
	}
	p.expect(lexer.KwGraph)
	d.Name = p.plainIdent()
	p.expect(lexer.LBrace)
	p.listLoop(func() bool {
		return p.at(lexer.RBrace) || p.at(lexer.EOF)
	}, false, func() bool {
		var m ast.DeclareMember
		if p.atAnonFuncStart() {
			m = p.declareFunc()
		} else {
			m = p.declareProp()
		}
		d.Body = append(d.Body, m)
		p.eos()
		return true
	})
	end := p.expect(lexer.RBrace).Span
	p.eos()
	d.Span_ = spanBetween(start, end)
	return d
}

func (p *parser) declareProp() ast.DeclareMember {
	start := p.cur().Span
	name := p.qualifiedIdent()
	dt := p.domainType()
	return &ast.DeclarePropDecl{Name: name, NameSpan: start, Type: dt, Span_: spanBetween(start, dt.Span_)}
}

func (p *parser) declareFunc() *ast.DeclareFuncDecl {
	start := p.cur().Span
	async := false
	if p.at(lexer.KwAsync) {
		p.advance()
		async = true
	}
	p.expect(lexer.KwFunc)
	nameSpan := p.cur().Span
	name := p.qualifiedIdent()
	sig := p.signature()
	return &ast.DeclareFuncDecl{Async: async, Name: name, NameSpan: nameSpan, Sig: sig,
		Span_: spanBetween(start, p.prevSpan())}
}

// --- decorators (GRAMMAR §4.1) ---

func (p *parser) parseDecorators() []ast.Decorator {
	var decs []ast.Decorator
	for p.at(lexer.LBracket) {
		decs = append(decs, p.decoratorBody())
		p.eos()
	}
	return decs
}

func (p *parser) decoratorBody() ast.Decorator {
	lb := p.expect(lexer.LBracket)
	d := ast.Decorator{Kind: ast.DecoratorCustom, NameSpan: p.cur().Span}
	switch p.cur().Kind {
	case lexer.KwAccept:
		p.advance()
		d.Kind = ast.DecoratorAccept
		first := p.domainType()
		d.Type = &first
		d.Types = append(d.Types, first)
		for p.at(lexer.Comma) {
			p.advance()
			dt := p.domainType()
			d.Types = append(d.Types, dt)
		}
	case lexer.KwElement:
		p.advance()
		d.Kind = ast.DecoratorElement
		dt := p.domainType()
		d.Type = &dt
	case lexer.KwBridging:
		p.advance()
		d.Kind = ast.DecoratorBridging
	case lexer.KwCombine:
		p.advance()
		d.Kind = ast.DecoratorCombine
		first := p.domainType()
		d.Types = append(d.Types, first)
		for p.at(lexer.Comma) {
			p.advance()
			d.Types = append(d.Types, p.domainType())
		}
	case lexer.KwReadonly:
		p.advance()
		d.Kind = ast.DecoratorReadOnly
	default:
		if p.at(lexer.Ident) {
			d.Name = p.advance().Text
		} else {
			p.expectedError("decorator name")
		}
	}
	rb := p.expect(lexer.RBracket)
	d.Span_ = spanBetween(lb.Span, rb.Span)
	return d
}

// --- graph members ---

func (p *parser) funcDecl() ast.Decl {
	async, name, sig, start, nameSpan := p.funcHeader()
	body := p.codeBlock()
	return &ast.FuncDecl{Async: async, Name: name, NameSpan: nameSpan, Sig: sig, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func (p *parser) eventListenerDecl() ast.Decl {
	start := p.expect(lexer.KwEvent).Span
	// At most one dot; stock rejects A.B.C with "expecting '('".
	var segments []string
	nameSpan := p.cur().Span
	segments = append(segments, p.qualifiedIdent())
	if p.at(lexer.Dot) {
		p.advance()
		nameSpan = p.cur().Span
		segments = append(segments, p.qualifiedIdent())
	}
	params := p.eventParams()
	body := p.codeBlock()
	return &ast.EventListenerDecl{Segments: segments, NameSpan: nameSpan, Params: params, Body: body,
		Span_: spanBetween(start, body.Span_)}
}

func (p *parser) propertyDecl() ast.Decl {
	decs := p.parseDecorators()
	fd := p.fieldDecl()
	fd.Decorators = decs
	if len(decs) > 0 {
		fd.Span_ = spanBetween(decs[0].Span_, fd.Span_)
	}
	return fd
}

func (p *parser) fieldDecl() *ast.FieldDecl {
	start := p.cur().Span
	d := &ast.FieldDecl{Name: p.qualifiedIdent(), NameSpan: start}
	if p.at(lexer.Assign) {
		p.advance()
		d.Init = p.fieldValue()
	} else {
		dt := p.domainType()
		d.Type = &dt
		if p.at(lexer.Assign) {
			p.advance()
			d.Init = p.fieldValue()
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

func (p *parser) fieldValue() ast.Expr {
	if n, ok := p.tryIdentLiteralValue(); ok {
		return n
	}
	return p.operand()
}

func (p *parser) tryIdentLiteralValue() (ast.Expr, bool) {
	if n, ok := p.specFollow(func() ast.Expr {
		dt := p.domainType()
		if !p.at(lexer.Dot) {
			p.expectedError("'.' in identifier literal")
			return nil
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralExpr{Type: dt, Name: name,
			Span_: spanBetween(dt.Span_, p.prevSpan())}
	}, followFieldVal); ok {
		return n, true
	}
	return p.specFollow(func() ast.Expr {
		tr := p.typeRule()
		dt := ast.DomainType{Type: tr, Span_: tr.Span_}
		if !p.at(lexer.Dot) {
			p.expectedError("'.' in identifier literal")
			return nil
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralExpr{Type: dt, Name: name,
			Span_: spanBetween(dt.Span_, p.prevSpan())}
	}, followFieldVal)
}
