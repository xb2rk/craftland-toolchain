package syntax

import (
	"fmt"

	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/source"
)

// Parser parses a source snapshot into a typed AST.
//
// Scope (M1): a small, explicit FCG-shaped subset:
//   - import "path" as Alias
//   - [static] graph Name { field/func members }
//   - func Name(params) [ReturnType] { stmts }
//   - var Name Type [= expr]
//   - return / assignment / expr statements
//   - expressions: name, int/string/bool literal, call, member, binary (+ - * == !=), parens
//
// Anything outside this subset fails closed with a diagnostic (never a guess).
type Parser struct {
	file  source.File
	toks  []Token
	cur   int
	diags diag.Diagnostics
}

// Parse is the package entry point used by the driver and tests.
func Parse(file source.File) (*ir.File, diag.Diagnostics) {
	p := &Parser{file: file}
	p.toks = p.lexAll()
	return p.parseFile(), p.diags
}

func (p *Parser) lexAll() []Token {
	lx := NewLexer(p.file)
	var out []Token
	for {
		tok := lx.Next()
		out = append(out, tok)
		if tok.Kind == TokEOF {
			break
		}
		// A lexical error is surfaced as a diagnostic now; we also keep the token
		// so the parser can recover deterministically.
		if tok.Kind == TokError {
			p.errorAt(tok.Pos, diag.CodeParseError, fmt.Sprintf("invalid token: %s", tok.Text))
		}
	}
	return out
}


func (p *Parser) skipAnnotation() {
	// Generic skip for [annotation ...] blocks. (Debt: preserve annotation semantics.)
	p.advance() // [
	depth := 1
	for !p.is(TokEOF) && depth > 0 {
		if p.is(TokLBracket) { depth++; p.advance(); continue }
		if p.is(TokRBracket) { depth--; p.advance(); continue }
		p.advance()
	}
}
func (p *Parser) parseFile() *ir.File {
	f := &ir.File{}
	f.Kind = ir.KindFile
	f.Span = p.current().Pos

	for !p.is(TokEOF) {
		if p.is(TokLBracket) {
			p.skipAnnotation()
			continue
		}
		if p.is(TokImport) {
			imp := p.parseImportDecl()
			if imp != nil {
				f.Imports = append(f.Imports, imp)
			}
			continue
		}

		if p.is(TokStatic) || p.is(TokGraph) {
			decl := p.parseGraphDecl()
			if decl != nil {
				f.Decls = append(f.Decls, decl)
			}
			continue
		}

		if p.is(TokAlias) {
			decl := p.parseAliasDecl()
			if decl != nil {
				f.Decls = append(f.Decls, decl)
			}
			continue
		}

		if p.is(TokAbstract) {
			p.advance()
			// fallthrough to component/other
		}
		if p.is(TokComponent) {
			decl := p.parseComponentDecl()
			if decl != nil {
				f.Decls = append(f.Decls, decl)
			}
			continue
		}

		if p.is(TokEnum) {
			decl := p.parseEnumDecl()
			if decl != nil {
				f.Decls = append(f.Decls, decl)
			}
			continue
		}

		// Unknown top-level construct: fail closed.
		tok := p.current()
		p.errorAt(tok.Pos, diag.CodeUnsupported, fmt.Sprintf("unsupported top-level construct %q", tok.Text))
		p.syncTopLevel()
	}

	return f
}

func (p *Parser) parseImportDecl() *ir.ImportDecl {
	start := p.current().Pos
	p.expect(TokImport, "import")
	pathTok := p.expect(TokString, "import path string")
	p.expect(TokAs, "as")
	aliasTok := p.expect(TokIdent, "import alias")

	n := &ir.ImportDecl{Path: pathTok.Text, Alias: aliasTok.Text}
	n.Kind = ir.KindImport
	n.Span = start
	return n
}


func (p *Parser) parseEnumDecl() *ir.EnumDecl {
	start := p.expect(TokEnum, "enum").Pos
	name := p.expect(TokIdent, "enum name")
	p.expect(TokLBrace, "{")
	ed := &ir.EnumDecl{Name: name.Text}
	ed.Kind = ir.KindEnumDecl
	ed.Span = start
	for !p.is(TokRBrace) && !p.is(TokEOF) {
		if p.is(TokLBracket) { p.skipAnnotation(); continue }
		if p.is(TokIdent) {
			m := p.advance()
			ed.Members = append(ed.Members, ir.EnumMember{Name: m.Text, Span: m.Pos})
			// optional = value
			if p.is(TokEq) { p.advance(); _ = p.parseExpr() }
			// optional comma
			_ = p.match(TokComma)
			continue
		}
		// skip unknown tokens/comments-like leftovers
		p.advance()
	}
	p.expect(TokRBrace, "}")
	return ed
}
func (p *Parser) parseAliasDecl() *ir.AliasDecl {
	start := p.current().Pos
	p.expect(TokAlias, "alias")
	name := p.expect(TokIdent, "alias name")
	p.expect(TokEq, "=")
	target := p.parseTypeName()
	n := &ir.AliasDecl{Name: name.Text, Target: target}
	n.Kind = ir.KindAliasDecl
	n.Span = start
	return n
}

func (p *Parser) parseComponentDecl() *ir.ComponentDecl {
	start := p.current().Pos
	p.expect(TokComponent, "component")
	name := p.expect(TokIdent, "component name")
	p.expect(TokLBrace, "{")
	n := &ir.ComponentDecl{Name: name.Text}
	n.Kind = ir.KindComponentDecl
	n.Span = start
	for !p.is(TokRBrace) && !p.is(TokEOF) {
		if p.is(TokIdent) {
			f := p.parseFieldDecl()
			if f != nil {
				n.Fields = append(n.Fields, f)
			}
			continue
		}
		tok := p.current()
		p.errorAt(tok.Pos, diag.CodeUnsupported, fmt.Sprintf("unsupported component member %q", tok.Text))
		p.advance()
	}
	p.expect(TokRBrace, "}")
	return n
}

func (p *Parser) parseGraphDecl() *ir.GraphDecl {
	start := p.current().Pos
	static := false
	if p.match(TokStatic) {
		static = true
	}
	p.expect(TokGraph, "graph")
	name := p.expect(TokIdent, "graph name")
	p.expect(TokLBrace, "{")

	g := &ir.GraphDecl{Static: static, Name: name.Text}
	g.Kind = ir.KindGraphDecl
	g.Span = start

	for !p.is(TokRBrace) && !p.is(TokEOF) {
		member := p.parseMember()
		if member != nil {
			g.Members = append(g.Members, member)
			continue
		}
		p.syncMember()
	}

	p.expect(TokRBrace, "}")
	return g
}

func (p *Parser) parseMember() ir.Decl {
	if p.is(TokLBracket) {
		p.skipAnnotation()
		return p.parseMember()
	}
	if p.is(TokFunc) {
		return p.parseFuncDecl()
	}
	if p.is(TokIdent) {
		// Field: Name Type [= expr]
		return p.parseFieldDecl()
	}

	tok := p.current()
	p.errorAt(tok.Pos, diag.CodeUnsupported, fmt.Sprintf("unsupported graph member %q", tok.Text))
	return nil
}

func (p *Parser) parseFuncDecl() *ir.FuncDecl {
	p.expect(TokFunc, "func")
	name := p.expect(TokIdent, "function name")
	p.expect(TokLParen, "(")

	fn := &ir.FuncDecl{Name: name.Text}
	fn.Kind = ir.KindFuncDecl
	fn.Span = name.Pos

	if !p.is(TokRParen) {
		for {
			param := p.parseParam()
			fn.Params = append(fn.Params, param)
			if !p.match(TokComma) {
				break
			}
		}
	}
	p.expect(TokRParen, ")")

	// Optional return type. Generic: any type expression before '{'.
	if !p.is(TokLBrace) && !p.is(TokEOF) && p.canStartType() {
		fn.Return = p.parseTypeName()
	}

	fn.Body = p.parseBlock()
	return fn
}

func (p *Parser) parseParam() *ir.Param {
	name := p.expect(TokIdent, "parameter name")
	typ := p.parseTypeName()
	param := &ir.Param{Name: name.Text, Type: typ}
	param.Kind = ir.KindParam
	param.Span = name.Pos
	return param
}

func (p *Parser) parseFieldDecl() *ir.FieldDecl {
	name := p.expect(TokIdent, "field name")
	typ := p.parseTypeName()

	f := &ir.FieldDecl{Name: name.Text, Type: typ}
	f.Kind = ir.KindFieldDecl
	f.Span = name.Pos

	if p.match(TokEq) {
		f.Init = p.parseExpr()
	}
	return f
}

func (p *Parser) parseBlock() *ir.Block {
	start := p.current().Pos
	p.expect(TokLBrace, "{")
	b := &ir.Block{}
	b.Kind = ir.KindBlock
	b.Span = start

	for !p.is(TokRBrace) && !p.is(TokEOF) {
		stmt := p.parseStmt()
		if stmt != nil {
			b.Stmts = append(b.Stmts, stmt)
			continue
		}
		p.syncStmt()
	}
	p.expect(TokRBrace, "}")
	return b
}

func (p *Parser) parseStmt() ir.Stmt {
	switch {
	case p.is(TokVar):
		return p.parseVarDecl()
	case p.is(TokReturn):
		return p.parseReturnStmt()
	case p.is(TokIf):
		return p.parseIfStmt()
	case p.is(TokWhile):
		return p.parseWhileStmt()
	case p.is(TokFor):
		return p.parseForStmt()
	case p.is(TokBreak):
		tok := p.advance()
		n := &ir.BreakStmt{}; n.Kind = ir.KindBreakStmt; n.Span = tok.Pos; return n
	case p.is(TokContinue):
		tok := p.advance()
		n := &ir.ContinueStmt{}; n.Kind = ir.KindContinueStmt; n.Span = tok.Pos; return n
	default:
		return p.parseAssignOrExprStmt()
	}
}


func (p *Parser) parseForStmt() ir.Stmt {
	start := p.expect(TokFor, "for").Pos
	// Minimal generic support: `for <cond> { ... }` treated as while.
	// DEBT: C-style for and range-for (`for x in y`) need full v1 port.
	// If we see an identifier followed by ',' or ident named "in", treat as range-for (debt).
	if p.is(TokIdent) {
		k := p.cur
		isRange := false
		k++ // ident
		if k < len(p.toks) && p.toks[k].Kind == TokComma {
			k++
			if k < len(p.toks) && p.toks[k].Kind == TokIdent { k++ }
		}
		if k < len(p.toks) && p.toks[k].Kind == TokIdent && p.toks[k].Text == "in" { isRange = true }
		if isRange {
			p.errorAt(start, diag.CodeUnsupported, "range-for not yet supported (debt)")
			for !p.is(TokLBrace) && !p.is(TokEOF) { p.advance() }
			if p.is(TokLBrace) { _ = p.parseBlock() }
			n := &ir.WhileStmt{Body: &ir.Block{}}; n.Kind = ir.KindWhileStmt; n.Span = start; return n
		}
	}
	cond := p.parseExpr()
	body := p.parseBlock()
	w := &ir.WhileStmt{Cond: cond, Body: body}
	w.Kind = ir.KindWhileStmt
	w.Span = start
	return w
}

func (p *Parser) parseIfStmt() *ir.IfStmt {
	start := p.expect(TokIf, "if").Pos
	cond := p.parseExpr()
	thenBlk := p.parseBlock()
	n := &ir.IfStmt{Cond: cond, Then: thenBlk}
	n.Kind = ir.KindIfStmt
	n.Span = start
	if p.current().Kind == TokElse {
		n.ElseSpan = p.current().Pos
		p.expect(TokElse, "else")
		if p.current().Kind == TokIf {
			// else if -> nest
			b := &ir.Block{}; b.Kind = ir.KindBlock; b.Span = p.current().Pos
			b.Stmts = append(b.Stmts, p.parseIfStmt())
			n.Else = b
		} else {
			n.Else = p.parseBlock()
		}
	}
	return n
}

func (p *Parser) parseWhileStmt() *ir.WhileStmt {
	start := p.expect(TokWhile, "while").Pos
	cond := p.parseExpr()
	body := p.parseBlock()
	n := &ir.WhileStmt{Cond: cond, Body: body}
	n.Kind = ir.KindWhileStmt
	n.Span = start
	return n
}

func (p *Parser) parseVarDecl() *ir.VarDecl {
	p.expect(TokVar, "var")
	name := p.expect(TokIdent, "variable name")
	var typ *ir.TypeName
	// Stock allows type-inferred local: `var x = 1` (no explicit type).
	if p.current().Kind != TokEq {
		typ = p.parseTypeName()
	}

	v := &ir.VarDecl{Name: name.Text, Type: typ}
	v.Kind = ir.KindVarDecl
	v.Span = name.Pos

	if p.match(TokEq) {
		v.Init = p.parseExpr()
	}
	return v
}

func (p *Parser) parseReturnStmt() *ir.ReturnStmt {
	start := p.current().Pos
	p.expect(TokReturn, "return")
	r := &ir.ReturnStmt{}
	r.Kind = ir.KindReturnStmt
	r.Span = start

	// Return value is optional. Only parse an expression when the next token can
	// start one and is not a statement keyword / block end.
	if p.canStartExpr() && !p.isStmtKeyword() {
		r.Value = p.parseExpr()
	}
	return r
}

func (p *Parser) parseAssignOrExprStmt() ir.Stmt {
	start := p.current().Pos
	expr := p.parseExpr()
	if expr == nil {
		return nil
	}

	if p.match(TokEq) {
		value := p.parseExpr()
		s := &ir.AssignStmt{Target: expr, Value: value}
		s.Kind = ir.KindAssignStmt
		s.Span = start
		return s
	}

	s := &ir.ExprStmt{Expr: expr}
	s.Kind = ir.KindExprStmt
	s.Span = start
	return s
}

func (p *Parser) parseExpr() ir.Expr { return p.parseEquality() }

func (p *Parser) parseEquality() ir.Expr {
	expr := p.parseRelational()
	for p.is(TokEqEq) || p.is(TokBangEq) {
		op := p.advance()
		right := p.parseRelational()
		e := &ir.BinaryExpr{Op: op.Text, Left: expr, Right: right}
		e.Kind = ir.KindBinaryExpr
		e.Span = op.Pos
		expr = e
	}
	return expr
}

func (p *Parser) parseRelational() ir.Expr {
	expr := p.parseAdditive()
	for p.is(TokLt) || p.is(TokLe) || p.is(TokGt) || p.is(TokGe) {
		op := p.advance()
		right := p.parseAdditive()
		e := &ir.BinaryExpr{Op: op.Text, Left: expr, Right: right}
		e.Kind = ir.KindBinaryExpr
		e.Span = op.Pos
		expr = e
	}
	return expr
}

func (p *Parser) parseAdditive() ir.Expr {
	expr := p.parseMultiplicative()
	for p.is(TokPlus) || p.is(TokMinus) {
		op := p.advance()
		right := p.parseMultiplicative()
		e := &ir.BinaryExpr{Op: op.Text, Left: expr, Right: right}
		e.Kind = ir.KindBinaryExpr
		e.Span = op.Pos
		expr = e
	}
	return expr
}

func (p *Parser) parseMultiplicative() ir.Expr {
	expr := p.parseUnary()
	for p.is(TokStar) {
		op := p.advance()
		right := p.parseUnary()
		e := &ir.BinaryExpr{Op: op.Text, Left: expr, Right: right}
		e.Kind = ir.KindBinaryExpr
		e.Span = op.Pos
		expr = e
	}
	return expr
}

func (p *Parser) parseUnary() ir.Expr {
	if p.is(TokBang) || p.is(TokMinus) {
		op := p.advance()
		x := p.parseUnary()
		e := &ir.UnaryExpr{Op: op.Text, X: x}
		e.Kind = ir.KindUnaryExpr
		e.Span = op.Pos
		return e
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() ir.Expr {
	expr := p.parsePrimary()
	if expr == nil {
		return nil
	}

	for {
		switch {
		case p.match(TokDot):
			name := p.expect(TokIdent, "member name")
			m := &ir.MemberExpr{Object: expr, Name: name.Text}
			m.Kind = ir.KindMemberExpr
			m.Span = name.Pos
			expr = m
		case p.is(TokLParen):
			expr = p.parseCall(expr)
		case p.is(TokAs):
			op := p.advance()
			t := p.parseTypeName()
			c := &ir.CastExpr{X: expr, Target: t}
			c.Kind = ir.KindCastExpr
			c.Span = op.Pos
			expr = c
		default:
			return expr
		}
	}
}

func (p *Parser) parseCall(callee ir.Expr) ir.Expr {
	p.expect(TokLParen, "(")
	call := &ir.CallExpr{Callee: callee}
	call.Kind = ir.KindCallExpr
	// Stock anchors call nodes at the callee/name position, not '('.
	if callee != nil {
		call.Span = callee.NodeSpan()
	} else {
		call.Span = p.current().Pos
	}

	if !p.is(TokRParen) {
		for {
			arg := p.parseExpr()
			if arg != nil {
				call.Args = append(call.Args, arg)
			}
			if !p.match(TokComma) {
				break
			}
		}
	}
	p.expect(TokRParen, ")")
	return call
}

func (p *Parser) parsePrimary() ir.Expr {
	tok := p.current()
	switch tok.Kind {
	case TokIdent:
		p.advance()
		n := &ir.NameExpr{Name: tok.Text}
		n.Kind = ir.KindNameExpr
		n.Span = tok.Pos
		return n
	case TokInt:
		p.advance()
		n := &ir.IntLit{Value: tok.Text}
		n.Kind = ir.KindIntLit
		n.Span = tok.Pos
		return n
	case TokFloat:
		p.advance()
		n := &ir.FloatLit{Value: tok.Text}
		n.Kind = ir.KindFloatLit
		n.Span = tok.Pos
		return n
	case TokString:
		p.advance()
		n := &ir.StringLit{Value: tok.Text}
		n.Kind = ir.KindStringLit
		n.Span = tok.Pos
		return n
	case TokTrue, TokFalse:
		p.advance()
		n := &ir.BoolLit{Value: tok.Kind == TokTrue}
		n.Kind = ir.KindBoolLit
		n.Span = tok.Pos
		return n
	case TokNil:
		p.advance()
		n := &ir.NilLit{}
		n.Kind = ir.KindNilLit
		n.Span = tok.Pos
		return n
	case TokLParen:
		p.advance()
		expr := p.parseExpr()
		p.expect(TokRParen, ")")
		return expr
	default:
		p.errorAt(tok.Pos, diag.CodeParseError, fmt.Sprintf("expected expression, got %q", tok.Text))
		return nil
	}
}

func (p *Parser) parseTypeName() *ir.TypeName {
	start := p.current().Pos
	name, ok := p.parseTypeExprText()
	if !ok {
		tok := p.current()
		p.errorAt(tok.Pos, diag.CodeParseError, fmt.Sprintf("expected type, got %q", tok.Text))
		return &ir.TypeName{Name: "?"}
	}
	t := &ir.TypeName{Name: name}
	t.Kind = ir.KindTypeName
	t.Span = start
	return t
}

// parseTypeExprText parses a v1-like type expression into a normalized text form.
// Generic/debt-friendly: preserves shape without guessing semantics.
func (p *Parser) parseTypeExprText() (string, bool) {
	tok := p.current()
	switch tok.Kind {
	case TokFunc:
		p.advance()
		out := "func("
		p.expect(TokLParen, "(")
		first := true
		for !p.is(TokRParen) && !p.is(TokEOF) {
			if !first { out += "," }
			first = false
			// optional param name: ident followed by type
			if p.is(TokIdent) && (p.peekKind(1) == TokIdent || p.peekKind(1) == TokFunc || p.peekKind(1) == TokLBracket) {
				// name + type
				pname := p.advance().Text
				pt, ok := p.parseTypeExprText()
				if !ok { return "", false }
				out += pname + " " + pt
			} else {
				pt, ok := p.parseTypeExprText()
				if !ok { return "", false }
				out += pt
			}
			if !p.match(TokComma) { break }
		}
		p.expect(TokRParen, ")")
		out += ")"
		// optional return type
		if p.canStartType() {
			rt, ok := p.parseTypeExprText()
			if ok { out += " " + rt }
		}
		return out, true
	case TokIdent:
		name := p.advance().Text
		// qualified name: A.B
		for p.is(TokDot) && p.peekKind(1) == TokIdent {
			p.advance()
			name += "." + p.advance().Text
		}
		// generic: Name<...>
		if p.is(TokLt) {
			name += "<"
			p.advance()
			first := true
			for !p.is(TokGt) && !p.is(TokEOF) {
				if !first { name += "," }
				first = false
				arg, ok := p.parseTypeExprText()
				if !ok { return "", false }
				name += arg
				if !p.match(TokComma) { break }
			}
			if p.is(TokGt) { p.advance(); name += ">" }
			return name, true
		}
		return name, true
	default:
		return "", false
	}
}

func (p *Parser) canStartType() bool {
	switch p.current().Kind {
	case TokIdent, TokFunc:
		return true
	default:
		return false
	}
}

func (p *Parser) peekKind(off int) TokenKind {
	i := p.cur + off
	if i < 0 || i >= len(p.toks) { return TokEOF }
	return p.toks[i].Kind
}


// --- helpers ---

func (p *Parser) current() Token { return p.toks[p.cur] }

func (p *Parser) advance() Token {
	tok := p.toks[p.cur]
	if tok.Kind != TokEOF {
		p.cur++
	}
	return tok
}

func (p *Parser) is(kind TokenKind) bool { return p.current().Kind == kind }

func (p *Parser) peekIs(offset int, kind TokenKind) bool {
	i := p.cur + offset
	if i >= len(p.toks) {
		return kind == TokEOF
	}
	return p.toks[i].Kind == kind
}

func (p *Parser) match(kind TokenKind) bool {
	if !p.is(kind) {
		return false
	}
	p.advance()
	return true
}

func (p *Parser) expect(kind TokenKind, want string) Token {
	if p.is(kind) {
		return p.advance()
	}
	tok := p.current()
	p.errorAt(tok.Pos, diag.CodeParseError, fmt.Sprintf("expected %s, got %q", want, tok.Text))
	// Return a synthetic token at the current position so callers can keep going
	// with a stable, non-nil shape.
	return Token{Kind: kind, Text: "", Pos: tok.Pos}
}

func (p *Parser) errorAt(pos diag.Pos, code diag.Code, msg string) {
	p.diags = append(p.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Code:     code,
		Pos:      pos,
		Message:  msg,
	})
}

func (p *Parser) canStartExpr() bool {
	switch p.current().Kind {
	case TokIdent, TokInt, TokFloat, TokString, TokTrue, TokFalse, TokNil, TokLParen, TokBang, TokMinus:
		return true
	default:
		return false
	}
}

func (p *Parser) isStmtKeyword() bool {
	switch p.current().Kind {
	case TokVar, TokReturn, TokFunc, TokGraph, TokStatic, TokImport, TokIf, TokElse, TokWhile, TokBreak, TokContinue:
		return true
	default:
		return false
	}
}

// Recovery helpers: skip tokens until we reach a likely boundary. We keep this
// small and predictable; recovery is best-effort, diagnostics are the contract.

func (p *Parser) syncTopLevel() {
	for !p.is(TokEOF) {
		if p.is(TokImport) || p.is(TokStatic) || p.is(TokGraph) {
			return
		}
		p.advance()
	}
}

func (p *Parser) syncMember() {
	for !p.is(TokEOF) {
		if p.is(TokFunc) || p.is(TokRBrace) {
			return
		}
		// A new identifier at member position might be a field.
		if p.is(TokIdent) {
			return
		}
		p.advance()
	}
}

func (p *Parser) syncStmt() {
	for !p.is(TokEOF) {
		if p.is(TokRBrace) || p.is(TokVar) || p.is(TokReturn) {
			return
		}
		_ = p.advance()
		if p.canStartExpr() || p.is(TokVar) || p.is(TokReturn) || p.is(TokRBrace) {
			return
		}
	}
}
