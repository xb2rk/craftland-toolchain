package parser

import (
	"fmt"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/frontend/lexer"
	"craftland/compiler-v2.5/internal/source"
)

type Result struct {
	File        *ast.File
	Diagnostics []contract.Diagnostic
}

func ParseFile(file source.File) Result {
	toks, diags := lexer.Lex(file.ID, file.Path, file.Bytes)
	p := &parser{toks: toks, fileID: file.ID, path: file.Path}
	p.diags = append(p.diags, diags...)
	f := p.parseFile()
	p.diags = append(p.diags, p.local...)
	return Result{File: f, Diagnostics: p.diags}
}

type parser struct {
	toks   []lexer.Token
	i      int
	fileID contract.FileID
	path   string
	diags  []contract.Diagnostic
	local  []contract.Diagnostic
}

func (p *parser) parseFile() *ast.File {
	f := &ast.File{Path: p.path, FileID: p.fileID}
	for !p.at(lexer.EOF) {
		p.skipEOS()
		if p.at(lexer.EOF) {
			break
		}
		d := p.parseDecl()
		if d != nil {
			f.Decls = append(f.Decls, d)
		} else {
			p.recoverDecl()
		}
	}
	if len(f.Decls) > 0 {
		f.Span_ = spanBetween(f.Decls[0].Span(), f.Decls[len(f.Decls)-1].Span())
	}
	return f
}

func (p *parser) parseDecl() ast.Decl {
	switch p.cur().Kind {
	case lexer.KwGraph:
		return p.parseGraphDecl()
	case lexer.KwFunc:
		return p.parseFuncDecl()
	case lexer.KwVar:
		return p.parseVarDecl()
	default:
		p.err("frontend.parse.expected_decl", "expected declaration")
		return nil
	}
}

func (p *parser) parseGraphDecl() ast.Decl {
	start := p.cur().Span
	p.expect(lexer.KwGraph)
	name := p.expectIdent("graph name")
	p.expect(lexer.LBrace)
	g := &ast.GraphDecl{Name: name, Span_: start}
	for !p.at(lexer.EOF) && !p.at(lexer.RBrace) {
		p.skipEOS()
		if p.at(lexer.RBrace) || p.at(lexer.EOF) {
			break
		}
		d := p.parseDecl()
		if d != nil {
			g.Body = append(g.Body, d)
		} else {
			p.recoverDecl()
		}
	}
	end := p.expect(lexer.RBrace)
	g.Span_ = spanBetween(start, end)
	return g
}

func (p *parser) parseFuncDecl() ast.Decl {
	start := p.cur().Span
	p.expect(lexer.KwFunc)
	name := p.expectIdent("function name")
	p.expect(lexer.LParen)
	var params []ast.Param
	for !p.at(lexer.EOF) && !p.at(lexer.RParen) {
		pname := p.expectIdent("parameter name")
		typ := p.parseTypeRef()
		params = append(params, ast.Param{Name: pname, Type: typ, Span_: typ.Span_})
		if p.at(lexer.Comma) {
			p.next()
			continue
		}
		break
	}
	p.expect(lexer.RParen)
	var result *ast.TypeRef
	if p.isTypeStart() {
		t := p.parseTypeRef()
		result = &t
	}
	body := p.parseBlock()
	end := body.Span()
	return &ast.FuncDecl{Name: name, Params: params, Result: result, Body: body, Span_: spanBetween(start, end)}
}

func (p *parser) parseVarDecl() ast.Decl {
	start := p.cur().Span
	p.expect(lexer.KwVar)
	name := p.expectIdent("variable name")
	typ := p.parseTypeRef()
	var init ast.Expr
	if p.at(lexer.Assign) {
		p.next()
		init = p.parseExpr()
	}
	p.consumeEOS()
	end := start
	if init != nil {
		end = init.Span()
	} else {
		end = typ.Span_
	}
	return &ast.VarDecl{Name: name, Type: typ, Init: init, Span_: spanBetween(start, end)}
}

func (p *parser) parseTypeRef() ast.TypeRef {
	tok := p.cur()
	if tok.Kind == lexer.Ident || tok.Kind.IsKeyword() {
		p.next()
		return ast.TypeRef{Name: tok.Text, Span_: tok.Span}
	}
	p.err("frontend.parse.expected_type", "expected type")
	return ast.TypeRef{Span_: tok.Span}
}

func (p *parser) parseBlock() *ast.BlockStmt {
	start := p.expect(lexer.LBrace)
	b := &ast.BlockStmt{Span_: start}
	for !p.at(lexer.EOF) && !p.at(lexer.RBrace) {
		p.skipEOS()
		if p.at(lexer.RBrace) || p.at(lexer.EOF) {
			break
		}
		s := p.parseStmt()
		if s != nil {
			b.Stmts = append(b.Stmts, s)
		} else {
			p.recoverStmt()
		}
	}
	end := p.expect(lexer.RBrace)
	b.Span_ = spanBetween(start, end)
	return b
}

func (p *parser) parseStmt() ast.Stmt {
	switch p.cur().Kind {
	case lexer.KwReturn:
		return p.parseReturnStmt()
	case lexer.KwIf:
		return p.parseIfStmt()
	case lexer.KwWhile:
		return p.parseWhileStmt()
	case lexer.KwBreak:
		start := p.cur().Span
		p.next()
		p.consumeEOS()
		return &ast.BreakStmt{Span_: start}
	case lexer.KwContinue:
		start := p.cur().Span
		p.next()
		p.consumeEOS()
		return &ast.ContinueStmt{Span_: start}
	case lexer.KwVar:
		d := p.parseVarDecl()
		if d == nil {
			return nil
		}
		v := d.(*ast.VarDecl)
		return &ast.VarDeclStmt{Decl: v, Span_: v.Span_}
	case lexer.LBrace:
		return p.parseBlock()
	default:
		expr := p.parseExpr()
		if expr == nil {
			return nil
		}
		if p.at(lexer.Assign) {
			p.next()
			val := p.parseExpr()
			p.consumeEOS()
			return &ast.AssignStmt{Target: expr, Value: val, Span_: spanBetween(expr.Span(), val.Span())}
		}
		p.consumeEOS()
		return &ast.ExprStmt{Expr: expr, Span_: expr.Span()}
	}
}

func (p *parser) parseReturnStmt() ast.Stmt {
	start := p.cur().Span
	p.expect(lexer.KwReturn)
	if p.at(lexer.EOS) || p.at(lexer.RBrace) || p.at(lexer.EOF) {
		p.consumeEOS()
		return &ast.ReturnStmt{Span_: start}
	}
	v := p.parseExpr()
	p.consumeEOS()
	end := start
	if v != nil {
		end = v.Span()
	}
	return &ast.ReturnStmt{Value: v, Span_: spanBetween(start, end)}
}

func (p *parser) parseIfStmt() ast.Stmt {
	start := p.cur().Span
	p.expect(lexer.KwIf)
	cond := p.parseExpr()
	then := p.parseBlock()
	var els ast.Stmt
	if p.at(lexer.KwElse) {
		p.next()
		if p.at(lexer.KwIf) {
			els = p.parseIfStmt()
		} else {
			els = p.parseBlock()
		}
	}
	end := then.Span()
	if els != nil {
		end = els.Span()
	}
	return &ast.IfStmt{Cond: cond, Then: then, Else: els, Span_: spanBetween(start, end)}
}

func (p *parser) parseWhileStmt() ast.Stmt {
	start := p.cur().Span
	p.expect(lexer.KwWhile)
	cond := p.parseExpr()
	body := p.parseBlock()
	return &ast.WhileStmt{Cond: cond, Body: body, Span_: spanBetween(start, body.Span())}
}

func (p *parser) parseExpr() ast.Expr { return p.parseBinary(1) }

func (p *parser) parseBinary(minPrec int) ast.Expr {
	left := p.parseUnary()
	for {
		op, prec, ok := p.binaryOp()
		if !ok || prec < minPrec {
			return left
		}
		p.consumeBinaryOp(op)
		right := p.parseBinary(prec + 1)
		left = &ast.BinaryExpr{Op: op, Left: left, Right: right, Span_: spanBetween(left.Span(), right.Span())}
	}
}

func (p *parser) binaryOp() (ast.BinaryOp, int, bool) {
	// Handle shift reassociation: < < and > > are two tokens (GRAMMAR §2.5/§8.1).
	if p.at(lexer.Lt) && p.peekKind(1) == lexer.Lt && p.isAdjacent(0, 1) {
		return ast.OpShl, 7, true
	}
	if p.at(lexer.Gt) && p.peekKind(1) == lexer.Gt && p.isAdjacent(0, 1) {
		return ast.OpShr, 7, true
	}
	switch p.cur().Kind {
	case lexer.OrOr:
		return ast.OpOr, 1, true
	case lexer.AndAnd:
		return ast.OpAnd, 2, true
	case lexer.Eq:
		return ast.OpEq, 3, true
	case lexer.Neq:
		return ast.OpNeq, 3, true
	case lexer.Lt:
		return ast.OpLt, 3, true
	case lexer.Lte:
		return ast.OpLte, 3, true
	case lexer.Gt:
		return ast.OpGt, 3, true
	case lexer.Gte:
		return ast.OpGte, 3, true
	case lexer.Pipe:
		return ast.OpBitOr, 4, true
	case lexer.Caret:
		return ast.OpBitXor, 5, true
	case lexer.Amp:
		return ast.OpBitAnd, 6, true
	case lexer.Plus:
		return ast.OpAdd, 8, true
	case lexer.Minus:
		return ast.OpSub, 8, true
	case lexer.Star:
		return ast.OpMul, 9, true
	case lexer.Slash:
		return ast.OpDiv, 9, true
	case lexer.Percent:
		return ast.OpMod, 9, true
	default:
		return 0, 0, false
	}
}

func (p *parser) consumeBinaryOp(op ast.BinaryOp) {
	// shift ops consume two adjacent tokens
	if op == ast.OpShl || op == ast.OpShr {
		p.next()
		p.next()
		return
	}
	p.next()
}

func (p *parser) parseUnary() ast.Expr {
	switch p.cur().Kind {
	case lexer.Minus:
		start := p.cur().Span
		p.next()
		v := p.parseUnary()
		return &ast.UnaryExpr{Op: ast.OpNeg, Value: v, Span_: spanBetween(start, v.Span())}
	case lexer.Bang:
		start := p.cur().Span
		p.next()
		v := p.parseUnary()
		return &ast.UnaryExpr{Op: ast.OpNot, Value: v, Span_: spanBetween(start, v.Span())}
	case lexer.Tilde:
		start := p.cur().Span
		p.next()
		v := p.parseUnary()
		return &ast.UnaryExpr{Op: ast.OpBitNot, Value: v, Span_: spanBetween(start, v.Span())}
	case lexer.Plus:
		// unary plus: parse and ignore for now
		p.next()
		return p.parseUnary()
	}
	return p.parsePostfix()
}

func (p *parser) parsePostfix() ast.Expr {
	expr := p.parsePrimary()
	for {
		switch {
		case p.at(lexer.LParen):
			p.next()
			var args []ast.Expr
			for !p.at(lexer.EOF) && !p.at(lexer.RParen) {
				args = append(args, p.parseExpr())
				if p.at(lexer.Comma) {
					p.next()
					continue
				}
				break
			}
			end := p.expect(lexer.RParen)
			expr = &ast.CallExpr{Callee: expr, Args: args, Span_: spanBetween(expr.Span(), end)}
		case p.at(lexer.Dot):
			p.next()
			name := p.expectIdent("member name")
			expr = &ast.MemberExpr{Object: expr, Name: name, Span_: spanBetween(expr.Span(), p.prev().Span)}
		case p.at(lexer.LBracket):
			p.next()
			idx := p.parseExpr()
			end := p.expect(lexer.RBracket)
			expr = &ast.IndexExpr{Object: expr, Index: idx, Span_: spanBetween(expr.Span(), end)}
		default:
			return expr
		}
	}
}

func (p *parser) parsePrimary() ast.Expr {
	tok := p.cur()
	switch tok.Kind {
	case lexer.Ident, lexer.KwThisEntity, lexer.KwGlobalEntity:
		p.next()
		return &ast.IdentExpr{Name: tok.Text, Span_: tok.Span}
	case lexer.IntLit:
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitInt, Text: tok.Text, Span_: tok.Span}
	case lexer.FloatLit:
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitFloat, Text: tok.Text, Span_: tok.Span}
	case lexer.StringLit, lexer.RawStringLit:
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitString, Text: tok.Text, Span_: tok.Span}
	case lexer.BoolLit:
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitBool, Text: tok.Text, Span_: tok.Span}
	case lexer.NilLit:
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitNil, Text: tok.Text, Span_: tok.Span}
	case lexer.LParen:
		p.next()
		e := p.parseExpr()
		p.expect(lexer.RParen)
		return e
	default:
		p.err("frontend.parse.expected_expr", fmt.Sprintf("expected expression, got %v", tok.Kind))
		p.next()
		return &ast.LiteralExpr{Kind: ast.LitNil, Text: "nil", Span_: tok.Span}
	}
}

func (p *parser) isTypeStart() bool {
	k := p.cur().Kind
	return k == lexer.Ident || k.IsKeyword()
}

func (p *parser) cur() lexer.Token { return p.toks[p.i] }
func (p *parser) prev() lexer.Token {
	if p.i == 0 {
		return p.toks[0]
	}
	return p.toks[p.i-1]
}
func (p *parser) at(k lexer.Kind) bool { return p.cur().Kind == k }
func (p *parser) next() lexer.Token {
	t := p.cur()
	if t.Kind != lexer.EOF {
		p.i++
	}
	return t
}
func (p *parser) expect(k lexer.Kind) contract.Span {
	if p.at(k) {
		t := p.next()
		return t.Span
	}
	p.err("frontend.parse.unexpected_token", fmt.Sprintf("expected %v, got %v", k, p.cur().Kind))
	return p.cur().Span
}
func (p *parser) expectIdent(what string) string {
	t := p.cur()
	if t.Kind == lexer.Ident || isNameKeyword(t.Kind) {
		p.next()
		return t.Text
	}
	p.err("frontend.parse.expected_ident", "expected "+what)
	p.next()
	return ""
}
func isNameKeyword(k lexer.Kind) bool {
	// Conservative: allow type/value keywords as names in some positions (GRAMMAR §2.4 note).
	switch k {
	case lexer.KwType, lexer.KwColor, lexer.KwList, lexer.KwMap, lexer.KwEntity, lexer.KwInt, lexer.KwInt64, lexer.KwFloat, lexer.KwBool, lexer.KwString, lexer.KwObject, lexer.KwVector2, lexer.KwVector3, lexer.KwQuaternion, lexer.KwLocString:
		return true
	default:
		return false
	}
}
func (p *parser) consumeEOS() {
	if p.at(lexer.EOS) {
		p.next()
	}
}
func (p *parser) skipEOS() {
	for p.at(lexer.EOS) {
		p.next()
	}
}
func (p *parser) peekKind(n int) lexer.Kind {
	j := p.i + n
	if j >= len(p.toks) {
		return lexer.EOF
	}
	return p.toks[j].Kind
}
func (p *parser) isAdjacent(a, b int) bool {
	ta := p.toks[p.i+a]
	tb := p.toks[p.i+b]
	return ta.Span.EndByte == tb.Span.StartByte && ta.Span.StartLine == tb.Span.StartLine
}
func (p *parser) err(rule contract.RuleID, msg string) {
	p.local = append(p.local, contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseFrontend, Span: p.cur().Span, Message: msg})
}
func (p *parser) recoverDecl() {
	for !p.at(lexer.EOF) {
		if p.at(lexer.EOS) {
			p.next()
			return
		}
		if p.at(lexer.KwGraph) || p.at(lexer.KwFunc) || p.at(lexer.KwVar) || p.at(lexer.RBrace) {
			return
		}
		p.next()
	}
}
func (p *parser) recoverStmt() {
	for !p.at(lexer.EOF) {
		if p.at(lexer.EOS) {
			p.next()
			return
		}
		if p.at(lexer.RBrace) {
			return
		}
		p.next()
	}
}

func spanBetween(a, b contract.Span) contract.Span {
	if a.Path == "" {
		a.Path = b.Path
	}
	a.EndByte = b.EndByte
	return a
}
