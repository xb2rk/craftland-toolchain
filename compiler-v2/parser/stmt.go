package parser

import (
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
)

var stmtBuilders map[grammar.TokenKind]func(*state) ast.Stmt

func init() {
	stmtBuilders = map[grammar.TokenKind]func(*state) ast.Stmt{
		grammar.TokVAR:          (*state).parseVarStmt,
		grammar.TokRETURN:       (*state).parseReturnStmt,
		grammar.TokBREAK:        (*state).parseBreakStmt,
		grammar.TokCONTINUE:     (*state).parseContinueStmt,
		grammar.TokIF:           (*state).parseIfStmt,
		grammar.TokFOR:          (*state).parseForStmt,
		grammar.TokWHILE:        (*state).parseWhileStmt,
		grammar.TokSTART:        (*state).parseCallModeStmt,
		grammar.TokWAIT:         (*state).parseCallModeStmt,
		grammar.TokL_PAREN:      (*state).parseExprStmt,
		grammar.TokIDENTIFIER:   (*state).parseIdentStmt,
		grammar.TokTHISENTITY:   (*state).parseIdentStmt,
		grammar.TokGLOBALENTITY: (*state).parseIdentStmt,
		grammar.TokL_CURLY:      (*state).parseExprStmt,
	}
	// general_identifier_token (.g4) may start calls/assignments: List.Append(...)
	for _, k := range []grammar.TokenKind{
		grammar.TokELEMENT, grammar.TokFROM, grammar.TokTYPE, grammar.TokCOLOR,
		grammar.TokLIST, grammar.TokMAP, grammar.TokENTITY,
	} {
		stmtBuilders[k] = (*state).parseIdentStmt
		stmtFollow[k] = true
	}
}

var stmtFollow = map[grammar.TokenKind]bool{
	grammar.TokVAR: true, grammar.TokRETURN: true, grammar.TokBREAK: true,
	grammar.TokCONTINUE: true, grammar.TokIF: true, grammar.TokFOR: true,
	grammar.TokWHILE: true, grammar.TokSTART: true, grammar.TokWAIT: true,
	grammar.TokL_PAREN: true, grammar.TokIDENTIFIER: true, grammar.TokTHISENTITY: true,
	grammar.TokGLOBALENTITY: true, grammar.TokL_CURLY: true, grammar.TokR_CURLY: true,
}

func (st *state) parseBlock() *ast.Block {
	open, _ := st.expect(grammar.TokL_CURLY)
	b := &ast.Block{Span: open.Span}
	for !st.atEOS() && st.cur().Kind != grammar.TokR_CURLY {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.atEOS() {
			break
		}
		before := st.pos
		if builder, ok := stmtBuilders[st.cur().Kind]; ok {
			if s := builder(st); s != nil {
				b.Stmts = append(b.Stmts, s)
			}
		} else {
			st.errorAt(st.cur(), contract.DiagUnsupportedFeature,
				"[G-084] unsupported statement "+st.cur().Kind.String())
			st.recoverToFollow(stmtFollow)
		}
		if st.pos == before {
			st.advance()
		}
		st.skipEOS()
	}
	end, _ := st.expect(grammar.TokR_CURLY)
	b.Span = spanSpan(open.Span, end.Span)
	return b
}

func (st *state) parseVarStmt() ast.Stmt {
	start := st.advance() // VAR
	name, ok := st.expectQualifiedIdent()
	if !ok {
		st.recoverToFollow(stmtFollow)
		return nil
	}
	s := &ast.VarStmt{Name: name, Span: spanSpan(start.Span, st.prev().Span)}
	if st.isTypeStart() {
		typ := st.parseType()
		s.Type = &typ
	}
	if st.match(grammar.TokASSIGN) {
		if e := st.parseExpr(0); e != nil {
			s.Init = e
		}
	}
	s.Span = spanSpan(start.Span, st.prev().Span)
	st.skipEOS()
	return s
}

func (st *state) parseReturnStmt() ast.Stmt {
	start := st.advance() // RETURN
	s := &ast.ReturnStmt{Span: start.Span}
	if !st.atEOS() {
		if e := st.parseExpr(0); e != nil {
			s.Value = &e
			s.Span = spanSpan(start.Span, e.NodeSpan())
		}
	}
	st.skipEOS()
	return s
}

func (st *state) parseBreakStmt() ast.Stmt {
	t := st.advance()
	st.skipEOS()
	return &ast.BreakStmt{Span: t.Span}
}

func (st *state) parseContinueStmt() ast.Stmt {
	t := st.advance()
	st.skipEOS()
	return &ast.ContinueStmt{Span: t.Span}
}

func (st *state) parseCallModeStmt() ast.Stmt {
	start := st.advance() // START | WAIT
	mode := ast.CallStart
	if start.Kind == grammar.TokWAIT {
		mode = ast.CallWait
	}
	e := st.parseExpr(0)
	call, ok := e.(*ast.CallExpr)
	if !ok {
		st.errorAt(start, contract.DiagInvalidSyntax, "[G-030] start/wait require a call")
		st.recoverToFollow(stmtFollow)
		return nil
	}
	s := &ast.CallModeStmt{Mode: mode, Call: call, Span: spanSpan(start.Span, call.Span)}
	st.skipEOS()
	return s
}

func (st *state) parseExprStmt() ast.Stmt {
	e := st.parseExpr(0)
	st.skipEOS()
	if e == nil {
		return nil
	}
	return &ast.ExprStmt{Expr: e, Span: e.NodeSpan()}
}

// parseIdentStmt dispatches local type inference vs assignment vs call (G-031..G-034).
func (st *state) parseIdentStmt() ast.Stmt {
	if st.peek(1).Kind == grammar.TokIDENTIFIER || st.spec.IsGeneralType(st.peek(1).Kind) {
		return st.parseVarStmt()
	}
	start := st.cur()
	e := st.parseExpr(0)
	if e == nil {
		st.recoverToFollow(stmtFollow)
		return nil
	}
	if st.spec.IsAssignOp(st.cur().Text) {
		op := assignOpFromText(st.cur().Text)
		st.advance()
		val := st.parseExpr(0)
		s := &ast.AssignStmt{Target: e, Op: op, Value: val, Span: spanSpan(start.Span, st.prev().Span)}
		st.skipEOS()
		return s
	}
	if st.match(grammar.TokPLUS_PLUS) {
		s := &ast.AssignStmt{Target: e, Op: ast.AssignInc, Span: spanSpan(start.Span, st.prev().Span)}
		st.skipEOS()
		return s
	}
	if st.match(grammar.TokMINUS_MINUS) {
		s := &ast.AssignStmt{Target: e, Op: ast.AssignDec, Span: spanSpan(start.Span, st.prev().Span)}
		st.skipEOS()
		return s
	}
	st.skipEOS()
	return &ast.ExprStmt{Expr: e, Span: e.NodeSpan()}
}

func assignOpFromText(op string) ast.AssignOp {
	switch op {
	case "=":
		return ast.AssignSet
	case "+=":
		return ast.AssignAdd
	case "-=":
		return ast.AssignSub
	case "*=":
		return ast.AssignMul
	case "/=":
		return ast.AssignDiv
	default:
		return ast.AssignSet
	}
}

func (st *state) parseCondition() ast.Expr {
	prev := st.allowComposite
	st.allowComposite = false
	defer func() { st.allowComposite = prev }()
	return st.parseExpr(0)
}

func (st *state) parseIfStmt() ast.Stmt {
	start := st.advance() // IF
	cond := st.parseCondition()
	then := st.parseBlock()
	s := &ast.IfStmt{Cond: cond, Then: then, Span: spanSpan(start.Span, then.Span)}
	if st.match(grammar.TokELSE) {
		if st.cur().Kind == grammar.TokIF {
			nested := st.parseIfStmt()
			s.Else = &ast.Block{Stmts: []ast.Stmt{nested}, Span: nested.NodeSpan()}
		} else {
			s.Else = st.parseBlock()
		}
		s.Span = spanSpan(start.Span, s.Else.Span)
	}
	return s
}

func (st *state) parseWhileStmt() ast.Stmt {
	start := st.advance() // WHILE
	cond := st.parseCondition()
	body := st.parseBlock()
	return &ast.WhileStmt{Cond: cond, Body: body, Span: spanSpan(start.Span, body.Span)}
}

func (st *state) parseForStmt() ast.Stmt {
	start := st.advance() // FOR
	if st.isNameToken(st.cur().Kind) && st.peek(1).Kind == grammar.TokCOMMA &&
		st.isNameToken(st.peek(2).Kind) && st.peek(3).Kind == grammar.TokIN {
		key := st.advance()
		st.advance() // comma
		val := st.advance()
		st.advance() // IN
		iter := st.parseCondition()
		body := st.parseBlock()
		return &ast.ForStmt{Key: key.Text, Value: val.Text, Iter: iter, Body: body, Span: spanSpan(start.Span, body.Span)}
	}
	// G-086 (OB56 extension): single-variable and blank-identifier range forms
	// "for item in items" / "for _, element in elements".
	if st.isNameToken(st.cur().Kind) && st.peek(1).Kind == grammar.TokIN {
		key := st.advance()
		st.advance() // IN
		iter := st.parseCondition()
		body := st.parseBlock()
		return &ast.ForStmt{Key: key.Text, Iter: iter, Body: body, Span: spanSpan(start.Span, body.Span)}
	}
	// G-036: forClause = qualifiedIdent ASSIGN expression COMMA expression (COMMA expression)?
	if st.cur().Kind == grammar.TokIDENTIFIER && st.peek(1).Kind == grammar.TokASSIGN {
		key := st.advance()
		st.advance() // '='
		prev := st.allowComposite
		st.allowComposite = false
		var bounds []ast.Expr
		for st.cur().Kind != grammar.TokL_CURLY && st.cur().Kind != grammar.TokEOF {
			if e := st.parseExpr(0); e != nil {
				bounds = append(bounds, e)
			} else {
				break
			}
			if !st.match(grammar.TokCOMMA) {
				break
			}
		}
		st.allowComposite = prev
		body := st.parseBlock()
		return &ast.ForStmt{Key: key.Text, Bounds: bounds, Body: body, Span: spanSpan(start.Span, body.Span)}
	}
	prev := st.allowComposite
	st.allowComposite = false
	defer func() { st.allowComposite = prev }()
	var bounds []ast.Expr
	for !st.atEOS() && st.cur().Kind != grammar.TokL_CURLY {
		if e := st.parseExpr(0); e != nil {
			bounds = append(bounds, e)
		} else {
			break
		}
		if !st.match(grammar.TokCOMMA) {
			break
		}
	}
	body := st.parseBlock()
	return &ast.ForStmt{Bounds: bounds, Body: body, Span: spanSpan(start.Span, body.Span)}
}
