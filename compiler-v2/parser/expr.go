package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
	"craftland/compiler-v2/lexer"
)

// isTypeStart reports whether the current token can begin a domainType
// (G-046..G-050). Reserved and general type words come from the spec.
func (st *state) isTypeStart() bool {
	k := st.cur().Kind
	return st.spec.IsReservedType(k) || st.spec.IsGeneralType(k) || st.spec.IsVectorWord(k) ||
		k == grammar.TokL_PAREN || k == grammar.TokASYNC || k == grammar.TokFUNC
}

func (st *state) expectIdent() (lexer.Token, bool) {
	return st.expect(grammar.TokIDENTIFIER)
}

func (st *state) expectQualifiedIdent() (string, bool) {
	t := st.cur()
	if t.Kind != grammar.TokIDENTIFIER && !st.spec.IsGeneralType(t.Kind) {
		st.errorAt(t, contract.DiagInvalidSyntax, "[G-048] expected qualifiedIdent, got "+t.Kind.String())
		return "", false
	}
	st.advance()
	return t.Text, true
}

// parseType implements domainType / type_ from the spec's type-word tables
// (G-046..G-051). Generic angle brackets are always in type position.
func (st *state) parseType() ast.TypeRef {
	t := st.cur()
	start := t
	if t.Kind == grammar.TokASYNC || t.Kind == grammar.TokFUNC {
		sig := st.parseAnonFuncHeader()
		return ast.TypeRef{Name: "func", Func: &ast.FuncTypeRef{Async: sig.Async, Params: sig.Params, Result: sig.Result}, Span: spanFrom(start, st.prev())}
	}
	if !st.isTypeStart() {
		st.errorAt(t, contract.DiagInvalidSyntax, "[G-047] expected type, got "+t.Kind.String())
		return ast.TypeRef{Span: t.Span}
	}
	prefix := ""
	if st.spec.IsGeneralType(t.Kind) || t.Kind == grammar.TokIDENTIFIER {
		name, _ := st.expectQualifiedIdent()
		next := st.peek(1).Kind
		nextIsTypeWord := next != grammar.TokIDENTIFIER &&
			(st.spec.IsGeneralType(next) || st.spec.IsReservedType(next) || st.spec.IsVectorWord(next))
		if st.cur().Kind == grammar.TokDOT && nextIsTypeWord {
			st.advance() // dot
			prefix = name
			st.advance() // qualified type word
		} else {
			return st.parseTypeTail(name, start, start)
		}
		t = st.cur()
	}
	if st.match(grammar.TokASYNC) || st.match(grammar.TokFUNC) {
		sig := st.parseAnonFuncHeader()
		return ast.TypeRef{Name: "func", Func: &ast.FuncTypeRef{Async: sig.Async, Params: sig.Params, Result: sig.Result}, Span: spanFrom(start, st.prev())}
	}
	name := ""
	if st.spec.IsReservedType(t.Kind) || st.spec.IsVectorWord(t.Kind) {
		name = st.advance().Text
	} else {
		name, _ = st.expectQualifiedIdent()
	}
	ref := st.parseTypeTail(name, start, t)
	if prefix != "" {
		ref.Name = prefix + "." + ref.Name
	}
	return ref
}

func (st *state) parseGenericArgsAfterLess() ast.TypeRef {
	st.expect(grammar.TokLESS)
	ref := st.parseType()
	st.expect(grammar.TokGREATER)
	return ref
}

func (st *state) parseTypeTail(name string, start, first lexer.Token) ast.TypeRef {
	_ = first
	ref := ast.TypeRef{Name: name, Span: spanFrom(start, st.prev())}
	if st.match(grammar.TokLESS) {
		for {
			ref.Args = append(ref.Args, st.parseType())
			if !st.match(grammar.TokCOMMA) {
				break
			}
		}
		st.expect(grammar.TokGREATER)
		ref.Span = spanFrom(start, st.prev())
	}
	return ref
}

// parseQualifiedType is the domainType used by typeof and generic args.
func (st *state) parseQualifiedType() ast.TypeRef { return st.parseType() }

// parseAliasExpr implements aliasStmt (G-017/G-051): AND binds tighter than OR.
func (st *state) parseAliasExpr() ast.TypeRef {
	left := st.parseAliasAnd()
	for st.cur().Kind == grammar.TokOR {
		st.advance()
		right := st.parseAliasAnd()
		left = ast.TypeRef{Alternatives: append([]ast.TypeRef{left}, right.Alternatives...), Span: spanSpan(left.Span, right.Span)}
	}
	return left
}

func (st *state) parseAliasAnd() ast.TypeRef {
	left := st.parseAliasPrimary()
	for st.cur().Kind == grammar.TokAND {
		st.advance()
		right := st.parseAliasPrimary()
		left = ast.TypeRef{Alternatives: []ast.TypeRef{left, right}, Span: spanSpan(left.Span, right.Span)}
	}
	return left
}

func (st *state) parseAliasPrimary() ast.TypeRef {
	if st.match(grammar.TokL_PAREN) {
		inner := st.parseAliasExpr()
		st.expect(grammar.TokR_PAREN)
		return inner
	}
	return st.parseType()
}

// parseExpr is the Pratt engine driven by spec.Precedence() (G-039).
func (st *state) parseExpr(minPrec int) ast.Expr {
	left := st.parseUnary()
	if left == nil {
		return nil
	}
	for {
		opText, opPrec, ok := st.peekBinaryOp()
		if !ok || opPrec <= minPrec {
			break
		}
		st.advanceBinaryOperator(opText)
		right := st.parseExpr(opPrec)
		if right == nil {
			return left
		}
		op := binaryOpFromText(opText)
		left = &ast.BinaryExpr{Op: op, Left: left, Right: right, Span: spanSpan(left.NodeSpan(), right.NodeSpan())}
	}
	return left
}

func (st *state) peekBinaryOp() (string, int, bool) {
	k := st.cur().Kind
	// G-082: adjacent '<''<' or '>''>' form a synthetic shift operator in
	// expression position (lexer emits two tokens).
	if (k == grammar.TokLESS && st.peek(1).Kind == grammar.TokLESS) ||
		(k == grammar.TokGREATER && st.peek(1).Kind == grammar.TokGREATER) {
		op := "<<"
		if k == grammar.TokGREATER {
			op = ">>"
		}
		if prec, ok := st.spec.PrecedenceOf(op); ok {
			return op, prec, true
		}
	}
	text := st.cur().Text
	if prec, ok := st.spec.PrecedenceOf(text); ok {
		return text, prec, true
	}
	return "", 0, false
}

func (st *state) advanceBinaryOperator(op string) {
	if op == "<<" || op == ">>" {
		st.advance()
		st.advance()
		return
	}
	st.advance()
}

func binaryOpFromText(op string) ast.BinaryOp {
	switch op {
	case "||":
		return ast.BinOr
	case "&&":
		return ast.BinAnd
	case "==":
		return ast.BinEq
	case "!=":
		return ast.BinNeq
	case "<":
		return ast.BinLt
	case "<=":
		return ast.BinLe
	case ">":
		return ast.BinGt
	case ">=":
		return ast.BinGe
	case "+":
		return ast.BinAdd
	case "-":
		return ast.BinSub
	case "*":
		return ast.BinMul
	case "/":
		return ast.BinDiv
	case "%":
		return ast.BinMod
	case "<<":
		return ast.BinLt // shift distinguished by token/spec in bind
	case ">>":
		return ast.BinGt
	default:
		return ast.BinAdd
	}
}

func (st *state) parseUnary() ast.Expr {
	k := st.cur().Kind
	if k == grammar.TokEXCLAMATION || k == grammar.TokBIT_NOT || k == grammar.TokPLUS || k == grammar.TokMINUS {
		start := st.advance()
		operand := st.parseUnary()
		if operand == nil {
			return nil
		}
		return &ast.UnaryExpr{Operand: operand, Span: spanSpan(start.Span, operand.NodeSpan())}
	}
	return st.parsePostfix()
}

func (st *state) parsePostfix() ast.Expr {
	var expr ast.Expr
	switch st.cur().Kind {
	case grammar.TokDECIMAL_LIT, grammar.TokBINARY_LIT, grammar.TokOCTAL_LIT, grammar.TokHEX_LIT,
		grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT, grammar.TokIMAGINARY_LIT,
		grammar.TokRUNE_LIT, grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT,
		grammar.TokCOLOR_HEX_LIT, grammar.TokTRUE, grammar.TokFALSE, grammar.TokNIL_LIT:
		expr = st.parseBasicLit()
	case grammar.TokTHISENTITY, grammar.TokGLOBALENTITY:
		start := st.advance()
		e := &ast.SelfEntityExpr{Span: start.Span}
		if start.Kind == grammar.TokGLOBALENTITY {
			e2 := &ast.GlobalEntityExpr{Span: start.Span}
			if st.cur().Kind == grammar.TokLESS {
				e2.Type = st.parseGenericArgsAfterLess()
				e2.Span = spanSpan(start.Span, st.prev().Span)
			}
			expr = e2
		} else {
			if st.cur().Kind == grammar.TokLESS {
				e.Type = st.parseGenericArgsAfterLess()
				e.Span = spanSpan(start.Span, st.prev().Span)
			}
			expr = e
		}
	case grammar.TokTYPEOF:
		start := st.advance()
		st.expect(grammar.TokL_PAREN)
		typ := st.parseType()
		end, _ := st.expect(grammar.TokR_PAREN)
		expr = &ast.TypeofExpr{Type: typ, Span: spanSpan(start.Span, end.Span)}
	case grammar.TokL_PAREN:
		start := st.advance()
		if st.cur().Kind == grammar.TokOUT && st.peek(1).Kind == grammar.TokVAR {
			// parenthesized outVarArgExpr list (G-041)
			var args []ast.Expr
			for st.cur().Kind == grammar.TokOUT {
				st.advance()
				st.advance()
				name, ok := st.expectIdent()
				if !ok {
					break
				}
				args = append(args, &ast.OutArgExpr{Name: name.Text, Span: name.Span})
				if !st.match(grammar.TokCOMMA) {
					break
				}
			}
			end, _ := st.expect(grammar.TokR_PAREN)
			if len(args) == 1 {
				expr = args[0]
			} else {
				expr = &ast.CompositeExpr{Items: args, Span: spanSpan(start.Span, end.Span)}
			}
		} else {
			inner := st.parseExpr(0)
			st.expect(grammar.TokR_PAREN)
			expr = inner
		}
	case grammar.TokOUT:
		start := st.advance()
		st.expect(grammar.TokVAR)
		name, ok := st.expectIdent()
		if !ok {
			return nil
		}
		return &ast.OutArgExpr{Name: name.Text, Span: spanSpan(start.Span, name.Span)}
	case grammar.TokL_CURLY:
		start := st.advance()
		expr = st.parseCompositeBody(start, ast.TypeRef{})
	case grammar.TokIDENTIFIER, grammar.TokLIST, grammar.TokMAP, grammar.TokVECTOR2,
		grammar.TokVECTOR3, grammar.TokQUATERNION, grammar.TokLOC_STRING, grammar.TokIMPORT:
		expr = st.parsePrimaryIdentifierOrComposite()
	default:
		if st.spec.IsGeneralType(st.cur().Kind) {
			expr = st.parsePrimaryIdentifierOrComposite()
		} else {
			st.errorAt(st.cur(), contract.DiagInvalidSyntax, "[G-084] expected expression, got "+st.cur().Kind.String())
			return nil
		}
	}
	if expr == nil {
		return nil
	}
	for {
		switch st.cur().Kind {
		case grammar.TokL_PAREN:
			st.advance()
			prevComposite := st.allowComposite
			st.allowComposite = true // G-077: composites inside call arguments are always expressions
			var args []ast.Expr
			for !st.atEOS() && st.cur().Kind != grammar.TokR_PAREN {
				if a := st.parseExpr(0); a != nil {
					args = append(args, a)
				} else {
					break
				}
				if !st.match(grammar.TokCOMMA) {
					break
				}
			}
			end, _ := st.expect(grammar.TokR_PAREN)
			st.allowComposite = prevComposite
			expr = &ast.CallExpr{Callee: expr, Args: args, Span: spanSpan(expr.NodeSpan(), end.Span)}
		case grammar.TokL_BRACKET:
			st.advance()
			idx := st.parseExpr(0)
			end, _ := st.expect(grammar.TokR_BRACKET)
			expr = &ast.IndexExpr{Target: expr, Index: idx, Span: spanSpan(expr.NodeSpan(), end.Span)}
		case grammar.TokDOT:
			st.advance()
			name, ok := st.expectQualifiedIdent()
			if !ok {
				return expr
			}
			expr = &ast.MemberExpr{Target: expr, Name: name, Span: spanSpan(expr.NodeSpan(), st.prev().Span)}
		case grammar.TokLESS:
			if !st.isGenericArgsInExpr() {
				return expr // G-076: relational '<'
			}
			st.advance()
			var args []ast.TypeRef
			for st.cur().Kind != grammar.TokGREATER && st.cur().Kind != grammar.TokEOF {
				args = append(args, st.parseType())
				if !st.match(grammar.TokCOMMA) {
					break
				}
			}
			st.expect(grammar.TokGREATER)
			expr = &ast.GenericExpr{Base: expr, Args: args, Span: spanSpan(expr.NodeSpan(), st.prev().Span)}
		case grammar.TokAS:
			st.advance() // G-040: cast is a postfix operator
			typ := st.parseType()
			expr = &ast.CastExpr{Value: expr, Type: typ, Span: spanSpan(expr.NodeSpan(), typ.Span)}
		default:
			return expr
		}
	}
}

// parsePrimaryIdentifierOrComposite resolves G-077/G-078 by node kind and
// first top-level separator, not by text scanning.
func (st *state) parsePrimaryIdentifierOrComposite() ast.Expr {
	start := st.cur()
	// G-076/G-077: general identifier tokens (List/Map/element/Type/...) are
	// plain names in expression position; only a typed composite head consumes
	// generic args and '{}' when the braces actually follow.
	if st.cur().Kind != grammar.TokLIST && st.cur().Kind != grammar.TokMAP &&
		!st.spec.IsVectorWord(st.cur().Kind) {
		name, _ := st.expectQualifiedIdent()
		if st.cur().Kind != grammar.TokL_CURLY || !st.allowComposite {
			return &ast.IdentExpr{Name: name, Span: spanFrom(start, st.prev())}
		}
		typ := ast.TypeRef{Name: name, Span: spanFrom(start, st.prev())}
		return st.parseCompositeAfterType(start, typ)
	}
	typ := st.parseType()
	if st.cur().Kind != grammar.TokL_CURLY {
		return &ast.IdentExpr{Name: typ.Name, Span: start.Span}
	}
	return st.parseCompositeAfterType(start, typ)
}

func (st *state) parseCompositeAfterType(start lexer.Token, typ ast.TypeRef) ast.Expr {
	st.advance() // L_CURLY
	return st.parseCompositeBody(start, typ)
}

// parseCompositeBody resolves G-078 by the first top-level separator.
func (st *state) parseCompositeBody(start lexer.Token, typ ast.TypeRef) ast.Expr {
	kind := st.classifyComposite()
	var items []ast.Expr
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		if kind == "map" {
			key := st.parseExpr(0)
			st.expect(grammar.TokCOLON)
			val := st.parseExpr(0)
			items = append(items, key, val)
		} else if kind == "struct" {
			field, ok := st.expectQualifiedIdent()
			if !ok {
				break
			}
			st.expect(grammar.TokASSIGN)
			val := st.parseExpr(0)
			items = append(items, &ast.NamedFieldExpr{Name: field, Value: val, Span: spanSpan(st.toks[st.pos-2].Span, st.prev().Span)})
		} else if e := st.parseExpr(0); e != nil {
			items = append(items, e)
		} else {
			break
		}
		if !st.match(grammar.TokCOMMA) {
			break
		}
		st.skipEOS() // multiline composites allow EOS after comma
	}
	end, _ := st.expect(grammar.TokR_CURLY)
	return &ast.CompositeExpr{Type: typ, Items: items, Span: spanSpan(start.Span, end.Span)}
}

func (st *state) classifyComposite() string {
	depth := 0
	for i := st.pos; i < len(st.toks); i++ {
		k := st.toks[i].Kind
		switch k {
		case grammar.TokL_CURLY, grammar.TokL_PAREN, grammar.TokL_BRACKET:
			depth++
		case grammar.TokR_CURLY:
			if depth == 0 {
				return "data"
			}
			depth--
		case grammar.TokR_PAREN, grammar.TokR_BRACKET:
			if depth > 0 {
				depth--
			}
		case grammar.TokCOLON:
			if depth == 0 {
				return "map"
			}
		case grammar.TokASSIGN:
			if depth == 0 {
				return "struct"
			}
		case grammar.TokEOS, grammar.TokSEMI, grammar.TokEOF:
			return "data"
		}
	}
	return "data"
}

func (st *state) isGenericArgsInExpr() bool {
	depth := 0
	for i := st.pos; i < len(st.toks); i++ {
		k := st.toks[i].Kind
		switch k {
		case grammar.TokLESS:
			depth++
		case grammar.TokGREATER:
			depth--
			if depth == 0 {
				next := grammar.TokEOF
				if i+1 < len(st.toks) {
					next = st.toks[i+1].Kind
				}
				switch next {
				case grammar.TokIDENTIFIER, grammar.TokDECIMAL_LIT, grammar.TokHEX_LIT,
					grammar.TokPLUS, grammar.TokMINUS, grammar.TokSTAR, grammar.TokDIV, grammar.TokMOD,
					grammar.TokAND, grammar.TokOR, grammar.TokXOR,
					grammar.TokLOGICAL_AND, grammar.TokLOGICAL_OR, grammar.TokL_PAREN:
					return false // arithmetic/bitwise continuation after '<' (G-076)
				default:
					// '== nil', '>= 0', '.Field' after '>' are generic expressions.
					return true
				}
			}
		case grammar.TokEOS, grammar.TokSEMI, grammar.TokL_CURLY, grammar.TokEOF,
			grammar.TokPLUS, grammar.TokMINUS, grammar.TokSTAR, grammar.TokDIV,
			grammar.TokLOGICAL_AND, grammar.TokLOGICAL_OR:
			return false
		}
	}
	return false
}

func (st *state) parseBasicLit() *ast.LitExpr {
	start := st.cur()
	neg := st.match(grammar.TokMINUS) // G-052: integer/float may carry '-' prefix
	t := st.cur()
	kind := ast.LitInt
	switch t.Kind {
	case grammar.TokFLOAT_LIT, grammar.TokHEX_FLOAT_LIT, grammar.TokIMAGINARY_LIT:
		kind = ast.LitFloat
	case grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT, grammar.TokRUNE_LIT:
		kind = ast.LitString
	case grammar.TokTRUE, grammar.TokFALSE:
		kind = ast.LitBool
	case grammar.TokNIL_LIT:
		kind = ast.LitNil
	case grammar.TokCOLOR_HEX_LIT:
		kind = ast.LitColor
	}
	st.advance()
	text := t.Text
	if neg {
		text = "-" + text
	}
	return &ast.LitExpr{Kind: kind, Text: text, Span: spanSpan(start.Span, t.Span)}
}
