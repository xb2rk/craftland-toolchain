package parser

import (
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/lexer"
)

// parseBlock parses `{ stmt* }` and returns the statements.
func (p *parser) parseBlock() []ast.Stmt {
	if !p.expect("{") {
		return nil
	}
	var stmts []ast.Stmt
	for !p.eof() && !p.isText("}") {
		p.skipSemicolons()
		if p.isText("}") {
			break
		}
		before := p.steps
		beforeDiags := len(p.diags)
		if s := p.parseStatement(); s != nil {
			stmts = append(stmts, *s)
		}
		if len(p.diags) > beforeDiags {
			// Recovery contract: after an error, skip to the next
			// statement boundary instead of grinding token by token
			// through the same broken construct. This bounds
			// diagnostic cascades to roughly one per broken
			// statement and keeps following statements intact.
			p.syncToStatementBoundary()
		}
		if p.steps == before {
			p.advance() // guarantee progress on garbage
		}
	}
	p.expect("}")
	return stmts
}

// parseHeadExpr parses a condition/header expression under the
// given brace mode (package doc, point 2).
func (p *parser) parseHeadExpr(mode int) *ast.Expr {
	saved := p.braceMode
	p.braceMode = mode
	e := p.parseExpression(0)
	p.braceMode = saved
	return e
}

// parseNestedExpr parses an expression in a nested context
// (parentheses, call arguments, indexes, brace entries) where the
// head restrictions no longer apply: a '{' there cannot be confused
// with the enclosing block opener.
func (p *parser) parseNestedExpr() *ast.Expr {
	saved := p.braceMode
	p.braceMode = braceNormal
	p.nestedDepth++
	e := p.parseExpression(0)
	p.nestedDepth--
	p.braceMode = saved
	return e
}

func (p *parser) parseStatement() *ast.Stmt {
	p.skipSemicolons()
	t := p.cur()
	span := t.Span
	switch {
	case t.Kind == lexer.Ident && t.Text == "var":
		p.advance()
		name, nspan, ok := p.expectIdent("variable name")
		if !ok {
			p.syncStatement()
			return nil
		}
		s := &ast.Stmt{Kind: ast.StmtLocal, Name: name, Span: nspan}
		if !p.isText("=") && p.startsTypeToken() {
			s.Type = p.parseType()
		}
		if p.isText("=") {
			p.advance()
			s.Init = p.parseExpression(0)
		}
		return s
	case t.Kind == lexer.Ident && t.Text == "return":
		p.advance()
		s := &ast.Stmt{Kind: ast.StmtReturn, Span: span}
		// A value on the next line belongs to the next statement,
		// not to this return (stock EOS ends the statement).
		if !p.isText("}") && !p.isText(";") && !p.eof() && !p.cur().NLBefore {
			s.Expr = p.parseExpression(0)
		}
		return s
	case t.Kind == lexer.Ident && t.Text == "break":
		p.advance()
		return &ast.Stmt{Kind: ast.StmtBreak, Span: span}
	case t.Kind == lexer.Ident && t.Text == "continue":
		p.advance()
		return &ast.Stmt{Kind: ast.StmtContinue, Span: span}
	case t.Kind == lexer.Ident && t.Text == "if":
		p.advance()
		s := &ast.Stmt{Kind: ast.StmtIf, Span: span}
		s.Expr = p.parseHeadExpr(braceHeadNone)
		s.Body = p.parseBlock()
		if p.isText("else") {
			s.ElseSpan = p.cur().Span
			p.advance()
			if p.isText("if") {
				if inner := p.parseStatement(); inner != nil {
					s.ElseBody = []ast.Stmt{*inner}
				}
			} else {
				s.ElseBody = p.parseBlock()
			}
		}
		return s
	case t.Kind == lexer.Ident && t.Text == "while":
		p.advance()
		s := &ast.Stmt{Kind: ast.StmtWhile, Span: span}
		s.Expr = p.parseHeadExpr(braceHeadNone)
		s.Body = p.parseBlock()
		return s
	case t.Kind == lexer.Ident && t.Text == "for":
		return p.parseFor(span)
	case t.Kind == lexer.Ident && (t.Text == "wait" || t.Text == "start"):
		kind := ast.StmtWait
		if t.Text == "start" {
			kind = ast.StmtStart
		}
		p.advance()
		return &ast.Stmt{Kind: kind, Span: span, Expr: p.parseExpression(0)}
	case t.Text == "{":
		return &ast.Stmt{Kind: ast.StmtBlock, Span: span, Body: p.parseBlock()}
	}
	// Expression statement or assignment.
	expr := p.parseExpression(0)
	if assignOps[p.cur().Text] {
		op := p.advance().Text
		val := p.parseExpression(0)
		return &ast.Stmt{Kind: ast.StmtAssign, Span: span, Target: expr, Op: op, Expr: val}
	}
	return &ast.Stmt{Kind: ast.StmtExpr, Span: span, Expr: expr}
}

// startsTypeToken reports whether the current token can begin a type
// in a `var name <here>` position (where "=" or a terminator are the
// alternatives). Identifiers and '(' qualify; keywords that cannot
// start a type name in this position are excluded by parseType's own
// diagnostics if misjudged.
func (p *parser) startsTypeToken() bool {
	t := p.cur()
	return t.Kind == lexer.Ident || t.Text == "("
}

func (p *parser) parseFor(span contract.Span) *ast.Stmt {
	p.advance() // for
	s := &ast.Stmt{Kind: ast.StmtFor, Span: span}
	paren := false
	if p.isText("(") {
		// Stock also writes parenthesized headers: `for (i = 0, 6, 1)`.
		paren = true
		p.advance()
	}
	first, firstSpan, ok := p.expectIdent("loop variable name")
	if !ok {
		p.syncStatement()
		return s
	}
	switch {
	case p.isText(","):
		p.advance()
		second, secondSpan, ok2 := p.expectIdent("loop item name")
		if !ok2 {
			p.syncStatement()
			return s
		}
		if !p.expectIdentText("in") {
			p.syncStatement()
			return s
		}
		s.IndexName, s.IndexSpan = first, firstSpan
		s.ItemName, s.ItemSpan = second, secondSpan
		s.Coll = p.parseHeadExpr(braceHeadGeneric)
	case p.isText("in"):
		// Single-variable form detected by the keyword itself.
		p.advance()
		s.ItemName, s.ItemSpan = first, firstSpan
		s.Coll = p.parseHeadExpr(braceHeadGeneric)
	case p.cur().Kind == lexer.Ident && p.cur().Text == "in":
		p.advance()
		s.ItemName, s.ItemSpan = first, firstSpan
		s.Coll = p.parseHeadExpr(braceHeadGeneric)
	case p.isText("="):
		p.advance()
		s.IndexName, s.IndexSpan = first, firstSpan
		s.Start = p.parseExpression(0)
		if p.isText(",") {
			p.advance()
			s.End = p.parseHeadExpr(braceHeadGeneric)
			if p.isText(",") {
				p.advance()
				s.Step = p.parseHeadExpr(braceHeadGeneric)
			}
		}
	default:
		// `for x in coll` where the separator token is the ident
		// "in" — handled above via expectIdentText path; reaching
		// here means a malformed header. Accept an "in" name token
		// stream as a last resort before diagnosing.
		p.errorf(p.cur().Span, "expected ',' or '=' in for header, got %q", p.cur().Text)
		p.syncStatement()
		return s
	}
	if paren {
		p.expect(")")
	}
	s.Body = p.parseBlock()
	return s
}

// syncToStatementBoundary advances to the next statement starter,
// a ';' (consumed), or the closing '}' of the enclosing block
// (not consumed), tracking bracket depth so nested constructs are
// skipped whole.
func (p *parser) syncToStatementBoundary() {
	depth := 0
	for !p.eof() {
		t := p.cur().Text
		if depth == 0 {
			if t == "}" {
				return
			}
			if t == ";" {
				p.advance()
				return
			}
			if p.cur().Kind == lexer.Ident && isStmtStarter(t) {
				return
			}
		}
		switch t {
		case "{", "(", "[":
			depth++
		case "}", ")", "]":
			if depth == 0 {
				return
			}
			depth--
		}
		p.advance()
	}
}

func (p *parser) syncStatement() {
	for !p.eof() && !p.isText("}") && !p.isText(";") {
		p.advance()
	}
	if p.isText(";") {
		p.advance()
	}
}
