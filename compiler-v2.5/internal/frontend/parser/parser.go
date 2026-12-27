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
	end := p.prev().Span
	if init != nil {
		end = init.Span()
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

func (p *parser) parseExpr() ast.Expr { return p.parseBinary(1) }

func (p *parser) parseBinary(minPrec int) ast.Expr {
	left := p.parseUnary()
	for {
		op, prec, ok := binaryOp(p.cur().Kind)
		if !ok || prec < minPrec {
			return left
		}
		p.next()
		right := p.parseBinary(prec + 1)
		left = &ast.BinaryExpr{Op: op, Left: left, Right: right, Span_: spanBetween(left.Span(), right.Span())}
	}
}

func (p *parser) parseUnary() ast.Expr {
	// minimal: no unary yet
	return p.parsePostfix()
}

func (p *parser) parsePostfix() ast.Expr {
	expr := p.parsePrimary()
	for {
		if p.at(lexer.LParen) {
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
			continue
		}
		return expr
	}
}

func (p *parser) parsePrimary() ast.Expr {
	tok := p.cur()
	switch tok.Kind {
	case lexer.Ident:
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

func binaryOp(k lexer.Kind) (ast.BinaryOp, int, bool) {
	switch k {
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
	case lexer.Plus:
		return ast.OpAdd, 4, true
	case lexer.Minus:
		return ast.OpSub, 4, true
	case lexer.Star:
		return ast.OpMul, 5, true
	case lexer.Slash:
		return ast.OpDiv, 5, true
	case lexer.Percent:
		return ast.OpMod, 5, true
	default:
		return 0, 0, false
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
	if t.Kind == lexer.Ident {
		p.next()
		return t.Text
	}
	// allow some keyword-as-ident in non-reserved positions later; keep strict for now
	p.err("frontend.parse.expected_ident", "expected "+what)
	p.next()
	return ""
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
