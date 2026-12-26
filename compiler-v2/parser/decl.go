package parser

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
	"craftland/compiler-v2/lexer"
)

// parseDecorators consumes stacked [name] / [accept T] / [combine A,B] groups
// with their EOS separators (G-012..G-014, G-081).
func (st *state) parseDecorators() []string {
	var attrs []string
	for st.cur().Kind == grammar.TokL_BRACKET {
		open := st.advance()
		depth := 1
		var name string
		for depth > 0 && st.cur().Kind != grammar.TokEOF {
			t := st.advance()
			switch t.Kind {
			case grammar.TokL_BRACKET:
				depth++
			case grammar.TokR_BRACKET:
				depth--
			default:
				if name == "" && (t.Kind == grammar.TokIDENTIFIER || st.spec.IsGeneralType(t.Kind)) {
					name = strings.ToLower(t.Text)
				}
			}
		}
		if depth != 0 {
			st.errorAt(open, contract.DiagInvalidSyntax, "[G-012] unterminated decorator")
		}
		if name != "" {
			attrs = append(attrs, name)
		}
		st.skipEOS()
	}
	return attrs
}

func (st *state) parseImport(attrs []string) ast.Decl {
	start := st.advance() // IMPORT
	if st.cur().Kind == grammar.TokINTERPRETED_STRING_LIT || st.cur().Kind == grammar.TokRAW_STRING_LIT ||
		st.cur().Kind == grammar.TokIDENTIFIER {
		// Distinguish importFile (string AS alias) from importPartFile (IDENTIFIER ... FROM string).
		if st.cur().Kind == grammar.TokIDENTIFIER && st.peek(1).Kind == grammar.TokFROM {
			name := st.advance()
			alias := name.Text
			if st.match(grammar.TokAS) {
				if name, ok := st.expectQualifiedIdent(); ok {
					alias = name
				}
			}
			st.expect(grammar.TokFROM)
			path, _ := st.expectString()
			return &ast.ImportDecl{Path: path, Alias: alias, Span: spanFrom(start, st.prev())}
		}
		path, ok := st.expectString()
		if !ok {
			st.recoverToFollow(topLevelFollow)
			return nil
		}
		st.expect(grammar.TokAS) // alias mandatory for library import (G-009)
		alias, ok := st.expectQualifiedIdent()
		if !ok {
			st.recoverToFollow(topLevelFollow)
			return nil
		}
		return &ast.ImportDecl{Path: path, Alias: alias, Span: spanFrom(start, st.prev())}
	}
	st.errorAt(st.cur(), contract.DiagInvalidSyntax, "[G-009] invalid import")
	st.recoverToFollow(topLevelFollow)
	return nil
}

func (st *state) expectString() (string, bool) {
	t := st.cur()
	if t.Kind != grammar.TokRAW_STRING_LIT && t.Kind != grammar.TokINTERPRETED_STRING_LIT {
		st.errorAt(t, contract.DiagInvalidSyntax, "expected string literal, got "+t.Kind.String())
		return "", false
	}
	st.advance()
	text := t.Text
	if len(text) >= 2 {
		text = text[1 : len(text)-1]
	}
	return text, true
}

func (st *state) prev() lexer.Token {
	i := st.pos - 1
	if i < 0 || i >= len(st.toks) {
		return st.cur()
	}
	return st.toks[i]
}

func (st *state) parseDefine(attrs []string) ast.Decl {
	start := st.advance() // DEFINE
	name, ok := st.expectIdent()
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	if st.match(grammar.TokCOLON) && (st.cur().Kind == grammar.TokASYNC || st.cur().Kind == grammar.TokFUNC) {
		sig := st.parseAnonFuncHeader()
		target := ast.TypeRef{Name: "func", Func: &ast.FuncTypeRef{Async: sig.Async, Params: sig.Params, Result: sig.Result}, Span: spanFrom(start, st.prev())}
		return &ast.DefineDecl{Name: name.Text, Target: target, Attributes: attrs, Span: spanFrom(start, st.prev())}
	}
	target := st.parseType()
	if st.match(grammar.TokCOLON) {
		target = st.parseType()
	}
	return &ast.DefineDecl{Name: name.Text, Target: target, Attributes: attrs, Span: spanFrom(start, st.prev())}
}

func (st *state) parseAlias(attrs []string) ast.Decl {
	start := st.advance() // ALIAS
	name, ok := st.expectQualifiedIdent()
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	st.expect(grammar.TokASSIGN)
	target := st.parseAliasExpr()
	return &ast.AliasDecl{Name: name, Target: target, Attributes: attrs, Span: spanFrom(start, st.prev())}
}

func (st *state) parseEnum(attrs []string) ast.Decl {
	start := st.advance() // ENUM
	st.match(grammar.TokPARTIAL)
	name := st.parseType()
	d := &ast.EnumDecl{Name: name.Name, Attributes: attrs, Span: spanSpan(start.Span, name.Span)}
	if _, ok := st.expect(grammar.TokL_CURLY); !ok {
		st.recoverToFollow(topLevelFollow)
		return d
	}
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.cur().Kind == grammar.TokEOF {
			break
		}
		mAttrs := st.parseDecorators()
		before := st.pos
		mName, ok := st.expectQualifiedIdent()
		if !ok {
			st.recoverEnum()
			if st.pos == before {
				st.advance()
			}
			continue
		}
		m := ast.EnumMember{Name: mName, Attributes: mAttrs, Span: st.prev().Span}
		if st.match(grammar.TokASSIGN) {
			if lit := st.parseBasicLit(); lit != nil {
				m.Value = lit
				m.Span = spanFrom(st.toks[before], st.prev())
			}
		}
		d.Members = append(d.Members, m)
		st.skipEOS()
	}
	st.expect(grammar.TokR_CURLY)
	d.Span = spanFrom(start, st.prev())
	return d
}

func (st *state) recoverEnum() {
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.advance()
	}
	st.skipEOS()
}

func (st *state) parseTuple(attrs []string) ast.Decl {
	start := st.advance() // TUPLE
	name := st.parseType()
	d := &ast.TupleDecl{Name: name.Name, Attributes: attrs, Span: spanSpan(start.Span, name.Span)}
	st.expect(grammar.TokL_CURLY)
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.cur().Kind == grammar.TokEOF {
			break
		}
		before := st.pos
		_ = st.parseDecorators()
		if f := st.parseField(); f != nil {
			d.Fields = append(d.Fields, *f)
		}
		if st.pos == before {
			st.recoverEnum()
		}
	}
	st.expect(grammar.TokR_CURLY)
	d.Span = spanFrom(start, st.prev())
	return d
}

func (st *state) parseComponent(attrs []string) ast.Decl {
	start := st.advance() // COMPONENT
	abstract := st.match(grammar.TokABSTRACT)
	st.match(grammar.TokPARTIAL)
	name := st.parseType()
	d := &ast.ComponentDecl{Name: name.Name, Attributes: attrs, Span: spanSpan(start.Span, name.Span)}
	_ = abstract
	if _, ok := st.expect(grammar.TokL_CURLY); !ok {
		st.recoverToFollow(topLevelFollow)
		return d
	}
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.cur().Kind == grammar.TokEOF {
			break
		}
		before := st.pos
		_ = st.parseDecorators()
		if f := st.parseField(); f != nil {
			d.Fields = append(d.Fields, *f)
		}
		if st.pos == before {
			st.recoverEnum()
		}
	}
	st.expect(grammar.TokR_CURLY)
	d.Span = spanFrom(start, st.prev())
	return d
}

func (st *state) parseField() *ast.FieldDecl {
	name, ok := st.expectQualifiedIdent()
	if !ok {
		return nil
	}
	d := &ast.FieldDecl{Name: name, Span: st.prev().Span}
	if st.isTypeStart() {
		d.Type = st.parseType()
	}
	if st.match(grammar.TokASSIGN) {
		// identLiteralValue: domainType . qualifiedIdent (G-... fieldDecl).
		if st.cur().Kind == grammar.TokIDENTIFIER && st.peek(1).Kind == grammar.TokDOT &&
			st.peek(2).Kind == grammar.TokIDENTIFIER {
			base := st.advance()
			st.advance() // dot
			member := st.advance()
			d.Init = &ast.MemberExpr{
				Target: &ast.IdentExpr{Name: base.Text, Span: base.Span},
				Name:   member.Text, Span: spanFrom(base, member),
			}
		} else if e := st.parseExpr(0); e != nil {
			d.Init = e
		}
	}
	d.Span = spanFrom(st.toks[st.pos-1], st.prev())
	return d
}

func (st *state) parseFunc(attrs []string) ast.Decl {
	start := st.advance() // FUNC
	async := st.match(grammar.TokASYNC)
	name, ok := st.expectQualifiedIdent()
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	params := st.parseParametersWithOut()
	var result *ast.TypeRef
	if !st.atEOS() && st.cur().Kind != grammar.TokL_CURLY {
		t := st.parseType()
		result = &t
	}
	d := &ast.FuncDecl{Name: name, Params: params, Result: result, Attributes: attrs, Async: async, Span: spanFrom(start, st.prev())}
	if st.cur().Kind == grammar.TokL_CURLY {
		d.Body = st.parseBlock()
		d.Span = spanFrom(start, st.prev())
	}
	return d
}

func (st *state) parseAnonFuncHeader() ast.FuncDecl {
	start := st.cur()
	async := st.match(grammar.TokASYNC)
	st.expect(grammar.TokFUNC)
	params := st.parseParametersWithOut()
	var result *ast.TypeRef
	if !st.atEOS() && st.cur().Kind != grammar.TokL_CURLY {
		t := st.parseType()
		result = &t
	}
	return ast.FuncDecl{Params: params, Result: result, Async: async, Span: spanFrom(start, st.prev())}
}

func (st *state) parseEvent(attrs []string) ast.Decl {
	start := st.advance() // EVENT
	name, ok := st.expectQualifiedIdent()
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	params := st.parseParameters()
	d := &ast.EventDecl{Name: name, Params: params, Attributes: attrs, Span: spanFrom(start, st.prev())}
	if st.cur().Kind == grammar.TokL_CURLY {
		d.Body = st.parseBlock()
		d.Span = spanFrom(start, st.prev())
	}
	return d
}

func (st *state) parseDeclareGraph(attrs []string) ast.Decl {
	start := st.advance() // DECLARE
	static := st.match(grammar.TokSTATIC)
	st.expect(grammar.TokGRAPH)
	name, ok := st.expect(grammar.TokIDENTIFIER)
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	d := &ast.DeclareGraphDecl{Name: name.Text, Static: static, Attributes: attrs, Span: spanSpan(start.Span, name.Span)}
	st.expect(grammar.TokL_CURLY)
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.cur().Kind == grammar.TokEOF {
			break
		}
		if st.cur().Kind == grammar.TokFUNC {
			if fn, ok := st.parseFunc(nil).(*ast.FuncDecl); ok {
				d.Funcs = append(d.Funcs, *fn)
			}
		} else if f := st.parseField(); f != nil {
			d.Fields = append(d.Fields, *f)
		} else {
			st.recoverEnum()
		}
	}
	st.expect(grammar.TokR_CURLY)
	d.Span = spanFrom(start, st.prev())
	return d
}

func (st *state) parseGraph(attrs []string) ast.Decl {
	start := st.cur()
	static := st.match(grammar.TokSTATIC)
	st.expect(grammar.TokGRAPH)
	name, ok := st.expect(grammar.TokIDENTIFIER)
	if !ok {
		st.recoverToFollow(topLevelFollow)
		return nil
	}
	d := &ast.GraphDecl{Name: name.Text, Static: static, Attributes: attrs, Span: spanSpan(start.Span, name.Span)}
	if _, ok := st.expect(grammar.TokL_CURLY); !ok {
		st.recoverToFollow(topLevelFollow)
		return d
	}
	for st.cur().Kind != grammar.TokR_CURLY && st.cur().Kind != grammar.TokEOF {
		st.skipEOS()
		if st.cur().Kind == grammar.TokR_CURLY || st.cur().Kind == grammar.TokEOF {
			break
		}
		before := st.pos
		mAttrs := st.parseDecorators()
		for st.cur().Kind == grammar.TokASYNC || st.cur().Kind == grammar.TokSTATIC ||
			st.cur().Kind == grammar.TokABSTRACT || st.cur().Kind == grammar.TokPARTIAL {
			st.advance()
		}
		if builder, ok := graphBuilders[st.cur().Kind]; ok {
			if child := builder(st, mAttrs); child != nil {
				d.Decls = append(d.Decls, child)
			}
		} else {
			st.errorAt(st.cur(), contract.DiagUnsupportedFeature,
				"[G-084] unsupported graph member "+st.cur().Kind.String())
			st.recoverToFollow(topLevelFollow)
		}
		if st.pos == before {
			st.advance()
		}
	}
	st.expect(grammar.TokR_CURLY)
	d.Span = spanFrom(start, st.prev())
	return d
}

var graphBuilders map[grammar.TokenKind]func(*state, []string) ast.Decl

func init() {
	graphBuilders = map[grammar.TokenKind]func(*state, []string) ast.Decl{
		grammar.TokFUNC:  (*state).parseFunc,
		grammar.TokEVENT: (*state).parseEvent,
		grammar.TokIDENTIFIER: func(st *state, attrs []string) ast.Decl {
			return st.parseField()
		},
	}
}

func (st *state) parseParametersWithOut() []ast.Param {
	st.expect(grammar.TokL_PAREN)
	var params []ast.Param
	for st.cur().Kind != grammar.TokR_PAREN && st.cur().Kind != grammar.TokEOF {
		start := st.cur()
		isOut := false
		if st.cur().Kind == grammar.TokOUT && st.peek(1).Kind == grammar.TokVAR {
			isOut = true // outVar is one unit (G-025)
			st.advance()
			st.advance()
		}
		name, ok := st.expectQualifiedIdent()
		if !ok {
			break
		}
		typ := st.parseType()
		p := ast.Param{Name: name, Type: typ, IsOut: isOut, Span: spanFrom(start, st.prev())}
		if st.match(grammar.TokASSIGN) {
			if lit := st.parseBasicLit(); lit != nil {
				p.Default = lit
			}
		}
		params = append(params, p)
		if !st.match(grammar.TokCOMMA) {
			break
		}
	}
	st.expect(grammar.TokR_PAREN)
	return params
}

func (st *state) parseParameters() []ast.Param {
	return st.parseParametersWithOut()
}
