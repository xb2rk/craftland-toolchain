package parser

import (
	"fmt"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/lexer"
)

type parser struct {
	toks  []lexer.Token
	pos   int
	file  contract.FileID
	diags *diag.Collector
}

// Parse parses one source buffer into a typed AST. Lexical errors are
// returned alongside any syntax diagnostics; callers treat HasErrors as
// fail-closed rejection.
func Parse(src []byte, file contract.FileID) (*ast.File, []contract.Diagnostic) {
	toks, lexDiags := lexer.Lex(src, file)
	diags := &diag.Collector{}
	for _, d := range lexDiags {
		_ = diags.Add(d)
	}
	f := &ast.File{}
	if len(lexDiags) > 0 {
		return f, diags.Sorted()
	}
	p := &parser{toks: toks, file: file, diags: diags}
	f.Decls = p.parseFileDecls()
	return f, diags.Sorted()
}

func (p *parser) cur() lexer.Token {
	if p.pos >= len(p.toks) {
		return lexer.Token{Kind: lexer.TokEOF}
	}
	return p.toks[p.pos]
}

func (p *parser) peek(n int) lexer.Token {
	i := p.pos + n
	if i < 0 || i >= len(p.toks) {
		return lexer.Token{Kind: lexer.TokEOF}
	}
	return p.toks[i]
}

func (p *parser) advance() lexer.Token {
	t := p.cur()
	if p.pos < len(p.toks) {
		p.pos++
	}
	return t
}

func (p *parser) skipEOS() {
	for p.cur().Kind == lexer.TokNLSEMI || p.cur().Kind == lexer.TokSemi {
		p.advance()
	}
}

func (p *parser) atEOS() bool {
	k := p.cur().Kind
	return k == lexer.TokEOF || k == lexer.TokNLSEMI || k == lexer.TokSemi || k == lexer.TokRBrace
}

func (p *parser) errorAt(tok lexer.Token, code contract.DiagCode, msg string) {
	span := tok.Span
	if span.File == 0 {
		span.File = p.file
	}
	_ = p.diags.Add(contract.Diagnostic{
		Code: code, Severity: contract.SeverityError, Phase: contract.PhaseParse,
		Span: span, Message: msg,
	})
}

func (p *parser) expect(kind lexer.TokenKind) (lexer.Token, bool) {
	t := p.cur()
	if t.Kind != kind {
		p.errorAt(t, contract.DiagInvalidSyntax, fmt.Sprintf("expected %s, got %s", kind, t.Kind))
		return t, false
	}
	return p.advance(), true
}

func (p *parser) recoverToEOS() {
	for !p.atEOS() && p.cur().Kind != lexer.TokEOF {
		p.advance()
	}
	p.skipEOS()
}

func (p *parser) parseAttributes() []string {
	var attrs []string
	for p.cur().Kind == lexer.TokLBracket {
		start := p.advance()
		depth := 1
		var name string
		for depth > 0 && p.cur().Kind != lexer.TokEOF {
			t := p.advance()
			switch t.Kind {
			case lexer.TokLBracket:
				depth++
			case lexer.TokRBracket:
				depth--
			default:
				if name == "" && (t.Kind == lexer.TokIdent || t.Kind == lexer.TokAs) {
					name = t.Text
				}
			}
		}
		if depth != 0 {
			p.errorAt(start, contract.DiagInvalidSyntax, "unterminated attribute")
		}
		if name != "" {
			attrs = append(attrs, name)
		}
	}
	return attrs
}

func (p *parser) parseFileDecls() []ast.Decl {
	var decls []ast.Decl
	for {
		p.skipEOS()
		if p.cur().Kind == lexer.TokEOF {
			break
		}
		before := p.pos
		attrs := p.parseAttributes()
		if d := p.parseDecl(attrs, true); d != nil {
			decls = append(decls, d)
		}
		if p.pos == before {
			p.errorAt(p.cur(), contract.DiagUnsupportedFeature, "unsupported top-level construct")
			p.recoverToEOS()
			if p.pos == before {
				p.advance() // guarantee forward progress on stray closing delimiters
			}
		}
	}
	return decls
}

func (p *parser) parseDecl(attrs []string, topLevel bool) ast.Decl {
	static := false
	async := false
	for {
		switch p.cur().Kind {
		case lexer.TokStatic:
			static = true
			p.advance()
		case lexer.TokAsync:
			async = true
			p.advance()
		default:
			goto keywords
		}
	}
keywords:
	switch p.cur().Kind {
	case lexer.TokImport:
		return p.parseImport()
	case lexer.TokEnum:
		return p.parseEnum(attrs)
	case lexer.TokDefine:
		return p.parseDefine(attrs)
	case lexer.TokGraph:
		return p.parseGraph(attrs, static)
	case lexer.TokFunc:
		return p.parseFunc(attrs, static, async)
	case lexer.TokEvent:
		return p.parseEvent(attrs)
	default:
		if !topLevel && p.cur().Kind == lexer.TokIdent {
			return p.parseField()
		}
		return nil
	}
}

func (p *parser) parseImport() ast.Decl {
	start := p.advance() // import
	pathTok, ok := p.expect(lexer.TokString)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	alias := ""
	if p.cur().Kind == lexer.TokAs {
		p.advance()
		aliasTok, ok := p.expect(lexer.TokIdent)
		if ok {
			alias = aliasTok.Text
		}
	}
	return &ast.ImportDecl{Path: pathTok.Text, Alias: alias, Span: spanTo(start, p.prev())}
}

func (p *parser) prev() lexer.Token {
	i := p.pos - 1
	if i < 0 || i >= len(p.toks) {
		return p.cur()
	}
	return p.toks[i]
}

func (p *parser) parseEnum(attrs []string) ast.Decl {
	start := p.advance() // enum
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	d := &ast.EnumDecl{Name: name.Text, Attributes: attrs, Span: spanTo(start, name)}
	if _, ok := p.expect(lexer.TokLBrace); !ok {
		p.recoverToEOS()
		return d
	}
	for p.cur().Kind != lexer.TokRBrace && p.cur().Kind != lexer.TokEOF {
		p.skipEOS()
		if p.cur().Kind == lexer.TokRBrace || p.cur().Kind == lexer.TokEOF {
			break
		}
		mStart := p.cur()
		mName, ok := p.expect(lexer.TokIdent)
		if !ok {
			p.recoverToEOS()
			continue
		}
		m := ast.EnumMember{Name: mName.Text, Span: mName.Span}
		if p.cur().Kind == lexer.TokAssign {
			p.advance()
			if lit := p.parseLiteral(); lit != nil {
				m.Value = lit
				m.Span = spanTo(mStart, p.prev())
			}
		}
		d.Members = append(d.Members, m)
		p.skipEOS()
	}
	p.expect(lexer.TokRBrace)
	d.Span = spanTo(start, p.prev())
	return d
}

func (p *parser) parseDefine(attrs []string) ast.Decl {
	start := p.advance() // define
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	if _, ok := p.expect(lexer.TokColon); !ok {
		p.recoverToEOS()
		return nil
	}
	target := p.parseTypeRef()
	return &ast.DefineDecl{Name: name.Text, Target: target, Attributes: attrs, Span: spanTo(start, p.prev())}
}

func (p *parser) parseGraph(attrs []string, static bool) ast.Decl {
	start := p.advance() // graph
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	d := &ast.GraphDecl{Name: name.Text, Attributes: attrs, Static: static, Span: spanTo(start, name)}
	if _, ok := p.expect(lexer.TokLBrace); !ok {
		p.recoverToEOS()
		return d
	}
	for {
		p.skipEOS()
		if p.cur().Kind == lexer.TokRBrace || p.cur().Kind == lexer.TokEOF {
			break
		}
		before := p.pos
		innerAttrs := p.parseAttributes()
		if inner := p.parseDecl(innerAttrs, false); inner != nil {
			d.Decls = append(d.Decls, inner)
		}
		if p.pos == before {
			p.errorAt(p.cur(), contract.DiagUnsupportedFeature, "unsupported graph member")
			p.recoverToEOS()
		}
	}
	p.expect(lexer.TokRBrace)
	d.Span = spanTo(start, p.prev())
	return d
}

func (p *parser) parseParams() []ast.Param {
	var params []ast.Param
	if _, ok := p.expect(lexer.TokLParen); !ok {
		return params
	}
	for p.cur().Kind != lexer.TokRParen && p.cur().Kind != lexer.TokEOF {
		pStart := p.cur()
		isOut := false
		if p.cur().Kind == lexer.TokIdent && p.cur().Text == "out" && p.peek(1).Kind == lexer.TokIdent {
			isOut = true
			p.advance()
		}
		name, ok := p.expect(lexer.TokIdent)
		if !ok {
			p.recoverToEOS()
			break
		}
		typ := p.parseTypeRef()
		params = append(params, ast.Param{Name: name.Text, Type: typ, IsOut: isOut, Span: spanTo(pStart, p.prev())})
		if p.cur().Kind == lexer.TokComma {
			p.advance()
			continue
		}
		break
	}
	p.expect(lexer.TokRParen)
	return params
}

func (p *parser) parseFunc(attrs []string, static, async bool) ast.Decl {
	start := p.advance() // func
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	params := p.parseParams()
	var result *ast.TypeRef
	if !p.atEOS() && p.cur().Kind != lexer.TokLBrace {
		t := p.parseTypeRef()
		result = &t
	}
	d := &ast.FuncDecl{Name: name.Text, Params: params, Result: result, Attributes: attrs, Static: static, Async: async, Span: spanTo(start, p.prev())}
	if p.cur().Kind == lexer.TokLBrace {
		d.Body = p.parseBlock()
		d.Span = spanTo(start, p.prev())
	}
	return d
}

func (p *parser) parseEvent(attrs []string) ast.Decl {
	start := p.advance() // event
	name, ok := p.expect(lexer.TokIdent)
	if !ok {
		p.recoverToEOS()
		return nil
	}
	params := p.parseParams()
	d := &ast.EventDecl{Name: name.Text, Params: params, Attributes: attrs, Span: spanTo(start, p.prev())}
	if p.cur().Kind == lexer.TokLBrace {
		d.Body = p.parseBlock()
		d.Span = spanTo(start, p.prev())
	}
	return d
}

func (p *parser) parseField() ast.Decl {
	start := p.advance() // ident
	typ := p.parseTypeRef()
	d := &ast.FieldDecl{Name: start.Text, Type: typ, Span: spanTo(start, p.prev())}
	if p.cur().Kind == lexer.TokAssign {
		p.advance()
		d.Init = p.parseExpr(0)
	}
	d.Span = spanTo(start, p.prev())
	return d
}

func spanTo(first, last lexer.Token) contract.Span {
	return spanSpan(first.Span, last.Span)
}

func spanSpan(first, last contract.Span) contract.Span {
	return contract.Span{File: first.File, Start: first.Start, End: last.End}
}
