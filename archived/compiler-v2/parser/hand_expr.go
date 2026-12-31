package parser

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/grammar"
)

// Expression precedence (G-039, weakest -> strongest). AS is the strongest
// alternative of FCGParser.g4:96 (G-040): a + b as float == a + (b as float).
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

func (p *handParser) parseExpression(minPrec int) ast.Expr {
	left := p.parsePrefix()
	if left == nil {
		return nil
	}
	for {
		if p.at(grammar.TokAS) && precCast >= minPrec {
			op := p.advance()
			dt := p.domainType()
			left = &ast.CastExpr{Value: left, Type: dt, Span: op.Span}
			continue
		}
		if p.at(grammar.TokL_PAREN) && precCall >= minPrec {
			args := p.callArguments()
			left = &ast.CallExpr{Callee: left, Args: args, Span: left.NodeSpan()}
			continue
		}
		if precPostfix >= minPrec {
			if p.at(grammar.TokDOT) {
				p.advance()
				nameSpan := p.cur().Span
				name := p.qualifiedIdent()
				left = &ast.MemberExpr{Target: left, Name: name, NameSpan: nameSpan, Span: left.NodeSpan()}
				continue
			}
			if p.at(grammar.TokL_BRACKET) {
				lb := p.advance()
				var inner ast.Expr
				p.withTupleAllowed(func() { inner = p.parseExprRetry(followRBracket) })
				p.expect(grammar.TokR_BRACKET, "G-042")
				left = &ast.IndexExpr{Target: left, Index: inner, Span: lb.Span}
				continue
			}
			if p.at(grammar.TokLESS) && p.peek(1).Kind != grammar.TokLESS {
				if args, ok := p.tryGenericPostfix(); ok {
					left = &ast.GenericExpr{Base: left, Args: args, Span: left.NodeSpan()}
					continue
				}
			}
		}
		prec, isShift := p.binaryOp()
		if prec == 0 || prec < minPrec {
			break
		}
		opTok := p.advance()
		if isShift {
			p.advance() // second '<' or '>'
		}
		rhs := p.parseExpression(prec + 1)
		left = &ast.BinaryExpr{Op: binaryOpFromToken(opTok.Kind, isShift), Left: left, Right: rhs, Span: opTok.Span}
	}
	return left
}

func (p *handParser) binaryOp() (prec int, shift bool) {
	if p.at(grammar.TokLESS) && p.peek(1).Kind == grammar.TokLESS {
		return precShift, true
	}
	if p.at(grammar.TokGREATER) && p.peek(1).Kind == grammar.TokGREATER {
		return precShift, true
	}
	switch p.cur().Kind {
	case grammar.TokLOGICAL_OR:
		return precLogicalOr, false
	case grammar.TokLOGICAL_AND:
		return precLogicalAnd, false
	case grammar.TokEQUALS, grammar.TokNOT_EQUALS, grammar.TokLESS,
		grammar.TokLESS_OR_EQUALS, grammar.TokGREATER, grammar.TokGREATER_OR_EQUALS:
		return precCompare, false
	case grammar.TokOR:
		return precBitOr, false
	case grammar.TokXOR:
		return precBitXor, false
	case grammar.TokAND:
		return precBitAnd, false
	case grammar.TokPLUS, grammar.TokMINUS:
		return precAdd, false
	case grammar.TokSTAR, grammar.TokDIV, grammar.TokMOD:
		return precMul, false
	}
	return 0, false
}

func binaryOpFromToken(k grammar.TokenKind, shift bool) ast.BinaryOp {
	if shift {
		if k == grammar.TokLESS {
			return ast.BinShl
		}
		return ast.BinShr
	}
	switch k {
	case grammar.TokLOGICAL_OR:
		return ast.BinLogOr
	case grammar.TokLOGICAL_AND:
		return ast.BinLogAnd
	case grammar.TokEQUALS:
		return ast.BinEq
	case grammar.TokNOT_EQUALS:
		return ast.BinNeq
	case grammar.TokLESS:
		return ast.BinLt
	case grammar.TokLESS_OR_EQUALS:
		return ast.BinLe
	case grammar.TokGREATER:
		return ast.BinGt
	case grammar.TokGREATER_OR_EQUALS:
		return ast.BinGe
	case grammar.TokOR:
		return ast.BinOr
	case grammar.TokXOR:
		return ast.BinXor
	case grammar.TokAND:
		return ast.BinAnd
	case grammar.TokPLUS:
		return ast.BinAdd
	case grammar.TokMINUS:
		return ast.BinSub
	case grammar.TokSTAR:
		return ast.BinMul
	case grammar.TokDIV:
		return ast.BinDiv
	case grammar.TokMOD:
		return ast.BinMod
	}
	return ast.BinAdd
}

func (p *handParser) tryGenericPostfix() ([]ast.TypeRef, bool) {
	if !p.genericFirst {
		return nil, false
	}
	savePos, saveErrs := p.pos, len(p.diags)
	p.advance() // '<'
	var args []ast.TypeRef
	ok := true
	for {
		before := len(p.diags)
		tr := p.domainType()
		if len(p.diags) != before {
			ok = false
			break
		}
		args = append(args, tr)
		if p.at(grammar.TokCOMMA) {
			p.advance()
			continue
		}
		break
	}
	if ok && p.at(grammar.TokGREATER) {
		p.advance()
		return args, true
	}
	p.pos, p.diags = savePos, p.diags[:saveErrs]
	return nil, false
}

func (p *handParser) callArguments() []ast.Expr {
	p.expect(grammar.TokL_PAREN, "G-042")
	var args []ast.Expr
	p.withTupleAllowed(func() {
		if p.at(grammar.TokR_PAREN) {
			return
		}
		for {
			if p.at(grammar.TokOUT) && p.peek(1).Kind == grammar.TokVAR {
				start := p.advance().Span
				p.advance()
				nameSpan := p.cur().Span
				name := p.qualifiedIdent()
				args = append(args, &ast.OutArgExpr{Name: name, Span: start, NameSpan: nameSpan})
			} else {
				args = append(args, p.parseExprRetry(followCommaRParen))
			}
			if !p.at(grammar.TokCOMMA) {
				break
			}
			p.advance()
			if p.at(grammar.TokR_PAREN) { // trailing comma (G-030)
				break
			}
		}
	})
	p.expect(grammar.TokR_PAREN, "G-042")
	return args
}

func (p *handParser) parsePrefix() ast.Expr {
	if p.atAny(grammar.TokEXCLAMATION, grammar.TokBIT_NOT, grammar.TokPLUS, grammar.TokMINUS) {
		if p.at(grammar.TokMINUS) && p.atAnyNext(grammar.TokDECIMAL_LIT, grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT) {
			return p.parsePrimary()
		}
		op := p.advance()
		x := p.parseExpression(precUnary)
		if x == nil {
			return nil
		}
		opKind := ast.UnNeg
		switch op.Kind {
		case grammar.TokEXCLAMATION:
			opKind = ast.UnNot
		case grammar.TokBIT_NOT:
			opKind = ast.UnBitNot
		case grammar.TokPLUS:
			opKind = ast.UnPos
		}
		return &ast.UnaryExpr{Op: opKind, Operand: x, Span: op.Span}
	}
	return p.parsePrimary()
}

func (p *handParser) atAnyNext(ks ...grammar.TokenKind) bool {
	for _, k := range ks {
		if p.peek(1).Kind == k {
			return true
		}
	}
	return false
}

func (p *handParser) parsePrimary() ast.Expr {
	if p.at(grammar.TokL_PAREN) {
		if p.peek(1).Kind == grammar.TokOUT {
			p.advance()
			var args []ast.Expr
			for {
				if p.at(grammar.TokOUT) && p.peek(1).Kind == grammar.TokVAR {
					start := p.advance().Span
					p.advance()
					nameSpan := p.cur().Span
					args = append(args, &ast.OutArgExpr{Name: p.qualifiedIdent(), Span: start, NameSpan: nameSpan})
				} else {
					args = append(args, p.parseExprRetry(followCommaRParen))
				}
				if !p.at(grammar.TokCOMMA) {
					break
				}
				p.advance()
			}
			p.expect(grammar.TokR_PAREN, "G-041")
			return &ast.TupleExpr{Items: args, Span: p.toks[p.pos-1].Span}
		}
		_ = p.advance()
		var inner ast.Expr
		p.withTupleAllowed(func() { inner = p.parseExprRetry(followRParen) })
		p.expect(grammar.TokR_PAREN, "G-041")
		return inner
	}
	return p.operand()
}

// operand resolves the grammar's operand rule and composite literal ambiguity.
func (p *handParser) operand() ast.Expr {
	start := p.cur().Span
	k := p.cur().Kind
	switch {
	case k == grammar.TokTYPEOF:
		p.advance()
		p.expect(grammar.TokL_PAREN, "G-044")
		tr := p.domainType()
		p.expect(grammar.TokR_PAREN, "G-044")
		return &ast.TypeofExpr{Type: tr, Span: handSpan(start, p.toks[p.pos-1].Span)}
	case k == grammar.TokTHISENTITY:
		p.advance()
		return &ast.SelfEntityExpr{Span: start}
	case k == grammar.TokGLOBALENTITY:
		p.advance()
		return &ast.GlobalEntityExpr{Span: start}
	case k == grammar.TokLOC_STRING:
		p.advance()
		p.expect(grammar.TokL_CURLY, "G-057")
		key := p.parseExprRetry(followComma)
		p.expect(grammar.TokCOMMA, "G-057")
		list := p.listV()
		p.expect(grammar.TokR_CURLY, "G-057")
		return &ast.LocStringLitExpr{Key: key, Args: list, Span: handSpan(start, p.toks[p.pos-1].Span)}
	case k == grammar.TokL_CURLY:
		return p.braceLiteral()
	case (k == grammar.TokLIST || k == grammar.TokMAP) && p.peek(1).Kind == grammar.TokLESS &&
		p.specSucceeds(func() bool {
			p.genericType()
			return p.at(grammar.TokL_CURLY)
		}):
		if k == grammar.TokLIST {
			return p.listV()
		}
		return p.mapV()
	case !p.noTuplePrefix && p.atTupleLiteralTypeStart():
		return p.tupleV()
	case p.atBasicLitStart():
		return p.basicLit()
	case p.atGeneralIdent():
		name := p.qualifiedIdent()
		return &ast.IdentExpr{Name: name, Span: handSpan(start, p.toks[p.pos-1].Span)}
	default:
		p.errorAt(p.cur(), "[G-045] expected operand")
		return &ast.IdentExpr{Span: start}
	}
}

func (p *handParser) atBasicLitStart() bool {
	switch p.cur().Kind {
	case grammar.TokNIL_LIT, grammar.TokTRUE, grammar.TokFALSE,
		grammar.TokDECIMAL_LIT, grammar.TokBINARY_LIT, grammar.TokOCTAL_LIT,
		grammar.TokHEX_LIT, grammar.TokIMAGINARY_LIT, grammar.TokRUNE_LIT,
		grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT,
		grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT,
		grammar.TokCOLOR_HEX_LIT, grammar.TokVECTOR2, grammar.TokVECTOR3,
		grammar.TokQUATERNION:
		return true
	case grammar.TokMINUS:
		return p.atAnyNext(grammar.TokDECIMAL_LIT, grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT)
	}
	return false
}

func (p *handParser) braceLiteral() ast.Expr {
	for _, try := range []func() ast.Expr{p.listV, p.tupleV, p.mapV} {
		if n, ok := p.specNode(func() (ast.Expr, bool) {
			before := len(p.diags)
			n := try()
			return n, len(p.diags) == before
		}); ok {
			return n
		}
	}
	return p.listV()
}

func (p *handParser) braceBody(body func() []ast.Expr) []ast.Expr {
	var out []ast.Expr
	if !p.at(grammar.TokR_CURLY) {
		out = body()
	}
	if p.at(grammar.TokCOMMA) {
		p.advance()
		p.eos()
	}
	return out
}

func (p *handParser) literalList() []ast.Expr {
	var out []ast.Expr
	for {
		out = append(out, p.parseExprRetry(followCommaRCurly))
		if !p.at(grammar.TokCOMMA) || p.peek(1).Kind == grammar.TokR_CURLY {
			break
		}
		p.advance()
	}
	return out
}

func (p *handParser) vectorV() ast.Expr {
	start := p.cur().Span
	kind := p.advance().Text
	p.expect(grammar.TokL_CURLY, "G-053")
	items := p.braceBody(p.literalList)
	p.expect(grammar.TokR_CURLY, "G-053")
	return &ast.VectorLitExpr{Kind: kind, Items: items, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) listV() ast.Expr {
	start := p.cur().Span
	var typ ast.TypeRef
	if p.at(grammar.TokLIST) {
		typ = p.genericType()
	}
	p.expect(grammar.TokL_CURLY, "G-054")
	items := p.braceBody(p.literalList)
	p.expect(grammar.TokR_CURLY, "G-054")
	return &ast.CompositeExpr{Type: typ, Kind: ast.CompositeList, Items: items, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) atTupleLiteralTypeStart() bool {
	if !p.atGeneralIdent() {
		return false
	}
	if p.peek(1).Kind == grammar.TokL_CURLY {
		return true
	}
	return p.peek(1).Kind == grammar.TokDOT && generalIdentTypes[p.peek(2).Kind] && p.peek(3).Kind == grammar.TokL_CURLY
}

func (p *handParser) tupleLiteralType() ast.TypeRef {
	start := p.cur().Span
	var name strings.Builder
	name.WriteString(p.qualifiedIdent())
	if p.at(grammar.TokDOT) {
		p.advance()
		name.WriteByte('.')
		name.WriteString(p.qualifiedIdent())
	}
	return ast.TypeRef{Name: name.String(), Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) tupleNamedFieldList() []ast.NamedFieldExpr {
	var out []ast.NamedFieldExpr
	for {
		start := p.cur().Span
		name := p.qualifiedIdent()
		p.expect(grammar.TokASSIGN, "G-055")
		value := p.parseExprRetry(followCommaRCurly)
		out = append(out, ast.NamedFieldExpr{Name: name, Value: value, Span: handSpan(start, p.toks[p.pos-1].Span)})
		if !p.at(grammar.TokCOMMA) || p.peek(1).Kind == grammar.TokR_CURLY {
			break
		}
		p.advance()
	}
	return out
}

func (p *handParser) tupleV() ast.Expr {
	start := p.cur().Span
	var typ ast.TypeRef
	if p.atTupleLiteralTypeStart() {
		typ = p.tupleLiteralType()
	}
	p.expect(grammar.TokL_CURLY, "G-055")
	var entries []ast.NamedFieldExpr
	if !p.at(grammar.TokR_CURLY) {
		entries = p.tupleNamedFieldList()
	}
	if p.at(grammar.TokCOMMA) {
		p.advance()
		p.eos()
	}
	p.expect(grammar.TokR_CURLY, "G-055")
	return &ast.CompositeExpr{Type: typ, Kind: ast.CompositeTuple, Entries: entries, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) mapV() ast.Expr {
	start := p.cur().Span
	var typ ast.TypeRef
	if p.at(grammar.TokMAP) {
		typ = p.genericType()
	}
	p.expect(grammar.TokL_CURLY, "G-056")
	var entries []ast.MapEntryExpr
	if !p.at(grammar.TokR_CURLY) {
		for {
			estart := p.cur().Span
			key := p.parseExprRetry(followColon)
			p.expect(grammar.TokCOLON, "G-056")
			value := p.parseExprRetry(followCommaRCurly)
			entries = append(entries, ast.MapEntryExpr{Key: key, Value: value, Span: handSpan(estart, p.toks[p.pos-1].Span)})
			if !p.at(grammar.TokCOMMA) || p.peek(1).Kind == grammar.TokR_CURLY {
				break
			}
			p.advance()
		}
	}
	if p.at(grammar.TokCOMMA) {
		p.advance()
		p.eos()
	}
	p.expect(grammar.TokR_CURLY, "G-056")
	return &ast.CompositeExpr{Type: typ, Kind: ast.CompositeMap, MapEntries: entries, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) basicLit() ast.Expr {
	start := p.cur().Span
	k := p.cur().Kind
	lit := ast.LitExpr{Span: start}
	switch {
	case k == grammar.TokNIL_LIT:
		lit.Kind, lit.Text = ast.LitNil, p.advance().Text
	case k == grammar.TokTRUE || k == grammar.TokFALSE:
		lit.Kind, lit.Text = ast.LitBool, p.advance().Text
	case k == grammar.TokMINUS:
		minus := p.advance()
		tok := p.advance()
		lit.Kind, lit.Text = ast.LitInt, "-"+tok.Text
		if tok.Kind == grammar.TokFLOAT_LIT || tok.Kind == grammar.TokHEX_FLOAT_LIT {
			lit.Kind = ast.LitFloat
		}
		lit.Span = handSpan(minus.Span, tok.Span)
	case k == grammar.TokDECIMAL_LIT || k == grammar.TokBINARY_LIT || k == grammar.TokOCTAL_LIT ||
		k == grammar.TokHEX_LIT || k == grammar.TokIMAGINARY_LIT || k == grammar.TokRUNE_LIT:
		lit.Kind, lit.Text = ast.LitInt, p.advance().Text
	case k == grammar.TokFLOAT_LIT || k == grammar.TokHEX_FLOAT_LIT:
		lit.Kind, lit.Text = ast.LitFloat, p.advance().Text
	case k == grammar.TokRAW_STRING_LIT || k == grammar.TokINTERPRETED_STRING_LIT:
		lit.Kind, lit.Text = ast.LitString, p.advance().Text
	case k == grammar.TokCOLOR_HEX_LIT:
		lit.Kind, lit.Text = ast.LitColor, p.advance().Text
	case k == grammar.TokVECTOR2 || k == grammar.TokVECTOR3 || k == grammar.TokQUATERNION:
		return p.vectorV()
	default:
		p.errorAt(p.cur(), "[G-052] expected basic literal")
		return &lit
	}
	lit.Span = handSpan(start, p.toks[p.pos-1].Span)
	return &lit
}

// aliasStmt handles `aliasStmt AND aliasStmt | OR | (aliasStmt) | domainType`
// with AND tighter than OR (G-017/G-051).
func (p *handParser) aliasStmt() ast.TypeRef {
	return p.parseAlias(1)
}

func (p *handParser) parseAlias(minPrec int) ast.TypeRef {
	var left ast.TypeRef
	if p.at(grammar.TokL_PAREN) {
		start := p.advance().Span
		inner := p.parseAlias(0)
		p.expect(grammar.TokR_PAREN, "G-051")
		left = ast.TypeRef{Alternatives: []ast.TypeRef{inner}, Span: handSpan(start, p.toks[p.pos-1].Span)}
	} else {
		left = p.domainType()
	}
	for {
		prec := 0
		switch p.cur().Kind {
		case grammar.TokOR:
			prec = 1
		case grammar.TokAND:
			prec = 2
		}
		if prec == 0 || prec < minPrec {
			break
		}
		op := p.advance()
		right := p.parseAlias(prec + 1)
		aliasOp := ast.AliasIntersection
		if op.Kind == grammar.TokOR {
			aliasOp = ast.AliasUnion
		}
		left = ast.TypeRef{Alternatives: []ast.TypeRef{left, right}, AliasOp: aliasOp, Span: handSpan(left.Span, p.toks[p.pos-1].Span)}
	}
	return left
}

type decoratorContext uint8

const (
	decoratorForType decoratorContext = iota
	decoratorForAlias
	decoratorForEnum
	decoratorForEnumElement
	decoratorForComponent
	decoratorForFunc
	decoratorForEvent
	decoratorForGraphCtx
	decoratorForField
)

// decorators parses `(decorator eos)*` before a declaration (G-012..G-014),
// preserving typed argument types and the declaration context for bind.
func (p *handParser) decorators(ctx decoratorContext) []ast.Decorator {
	var out []ast.Decorator
	for p.at(grammar.TokL_BRACKET) {
		out = append(out, p.decoratorBody(ctx))
		p.eos()
	}
	return out
}

func (p *handParser) decoratorBody(ctx decoratorContext) ast.Decorator {
	start := p.cur().Span
	p.expect(grammar.TokL_BRACKET, "G-012")
	d := ast.Decorator{Span: start}
	switch p.cur().Kind {
	case grammar.TokACCEPT, grammar.TokCOMBINE, grammar.TokELEMENT:
		kw := p.advance()
		d.Name, d.Kind = kw.Text, decoratorKindName(ctx)
		for {
			d.Args = append(d.Args, p.domainType())
			if !p.at(grammar.TokCOMMA) {
				break
			}
			p.advance()
		}
	case grammar.TokBRIDGING, grammar.TokREADONLY:
		kw := p.advance()
		d.Name, d.Kind = kw.Text, decoratorKindName(ctx)
	default:
		if p.at(grammar.TokIDENTIFIER) {
			kw := p.advance()
			d.Name, d.Kind = kw.Text, decoratorKindName(ctx)
		} else {
			p.errorAt(p.cur(), "[G-012] expected decorator identifier")
		}
	}
	p.expect(grammar.TokR_BRACKET, "G-012")
	d.Span = handSpan(start, p.toks[p.pos-1].Span)
	return d
}

func decoratorKindName(ctx decoratorContext) string {
	switch ctx {
	case decoratorForType:
		return "type"
	case decoratorForAlias:
		return "alias"
	case decoratorForEnum:
		return "enum"
	case decoratorForEnumElement:
		return "enum-element"
	case decoratorForComponent:
		return "component"
	case decoratorForFunc:
		return "func"
	case decoratorForEvent:
		return "event"
	case decoratorForGraphCtx:
		return "graph"
	default:
		return "field"
	}
}
