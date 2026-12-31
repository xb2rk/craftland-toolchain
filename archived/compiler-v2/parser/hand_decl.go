package parser

import (
	"strconv"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/grammar"
)

// sourceFile: graphFile | headerFile (G-008). The alternative is predicted
// from tokens, not filename extension: skip imports/decorators/STATIC, then
// check for GRAPH (V1 looksLikeGraphFile, ANTLR adaptive prediction parity).
func (p *handParser) sourceFile() *ast.File {
	f := &ast.File{}
	if p.looksLikeGraphFile() {
		f.Decls = p.graphFile()
	} else {
		f.Decls = p.headerFile()
	}
	return f
}

func (p *handParser) looksLikeGraphFile() bool {
	save := p.pos
	defer func() { p.pos = save }()
	for p.at(grammar.TokIMPORT) {
		p.advance()
		for !p.atAny(grammar.TokSEMI, grammar.TokEOS, grammar.TokEOF) {
			p.advance()
		}
		if p.atAny(grammar.TokSEMI, grammar.TokEOS) {
			p.advance()
		}
	}
	for {
		if p.at(grammar.TokL_BRACKET) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(grammar.TokSEMI, grammar.TokEOS) {
			p.advance()
			continue
		}
		break
	}
	if p.at(grammar.TokSTATIC) {
		p.advance()
	}
	return p.at(grammar.TokGRAPH)
}

func (p *handParser) skipBracketGroup() {
	depth := 0
	for !p.at(grammar.TokEOF) {
		t := p.advance()
		if t.Kind == grammar.TokL_BRACKET {
			depth++
		}
		if t.Kind == grammar.TokR_BRACKET {
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

func (p *handParser) skipAnnotation() {
	p.advance() // [
	depth := 1
	for !p.at(grammar.TokEOF) && depth > 0 {
		if p.at(grammar.TokL_BRACKET) {
			depth++
		}
		if p.at(grammar.TokR_BRACKET) {
			depth--
		}
		p.advance()
	}
}

func (p *handParser) graphFile() []ast.Decl {
	var decls []ast.Decl
	for p.at(grammar.TokIMPORT) {
		if d := p.importDecl(); d != nil {
			decls = append(decls, d)
		}
		p.eos()
	}
	if d := p.graphDecl(); d != nil {
		decls = append(decls, d)
	}
	p.eos()
	if !p.at(grammar.TokEOF) {
		p.errorAt(p.cur(), "[G-011] trailing tokens after graphFile")
	}
	return decls
}

func (p *handParser) headerFile() []ast.Decl {
	var decls []ast.Decl
	for p.at(grammar.TokIMPORT) {
		if d := p.importFile(); d != nil {
			decls = append(decls, d)
		}
		p.eos()
	}
	decls = append(decls, p.headerDecl()...)
	p.eos()
	if !p.at(grammar.TokEOF) {
		p.errorAt(p.cur(), "[G-011] trailing tokens after headerFile")
	}
	return decls
}

func (p *handParser) importDecl() ast.Decl {
	if p.peek(1).Kind == grammar.TokRAW_STRING_LIT || p.peek(1).Kind == grammar.TokINTERPRETED_STRING_LIT {
		return p.importFile()
	}
	return p.importPartFile()
}

func (p *handParser) importFile() *ast.ImportDecl {
	start := p.cur().Span
	p.expect(grammar.TokIMPORT, "G-009")
	path := p.stringLit()
	p.expect(grammar.TokAS, "G-009")
	alias := p.qualifiedIdent()
	return &ast.ImportDecl{Path: path, Alias: alias, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) importPartFile() *ast.ImportPartDecl {
	start := p.cur().Span
	p.expect(grammar.TokIMPORT, "G-010")
	nameTok, _ := p.expect(grammar.TokIDENTIFIER, "G-010")
	alias := ""
	if p.at(grammar.TokAS) {
		p.advance()
		alias = p.qualifiedIdent()
	}
	p.expect(grammar.TokFROM, "G-010")
	path := p.stringLit()
	return &ast.ImportPartDecl{Name: nameTok.Text, Alias: alias, Path: path, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) graphDecl() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForGraphCtx)
	static := false
	if p.at(grammar.TokSTATIC) {
		static = true
		p.advance()
	}
	p.expect(grammar.TokGRAPH, "G-023")
	name, _ := p.expect(grammar.TokIDENTIFIER, "G-023")
	g := &ast.GraphDecl{Name: name.Text, Static: static, Decorators: attrs, Span: handSpan(start, name.Span)}
	p.expect(grammar.TokL_CURLY, "G-023")
	g.Decls = p.graphElementList()
	p.expect(grammar.TokR_CURLY, "G-023")
	return g
}

func (p *handParser) graphElementList() []ast.Decl {
	var elems []ast.Decl
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		var elem ast.Decl
		switch p.cur().Kind {
		case grammar.TokFUNC, grammar.TokASYNC:
			elem = p.funcDecl()
		case grammar.TokEVENT:
			elem = p.eventDecl()
		default:
			elem = p.propertyDecl()
		}
		if elem != nil {
			elems = append(elems, elem)
		}
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	return elems
}

func (p *handParser) headerDecl() []ast.Decl {
	var decls []ast.Decl
	for {
		kw := p.headerKeyword()
		if kw == grammar.TokUnknown {
			break
		}
		before := p.pos
		var d ast.Decl
		switch kw {
		case grammar.TokDEFINE:
			d = p.defineTypeOrFuncPoint()
		case grammar.TokALIAS:
			d = p.defineAlias()
		case grammar.TokENUM:
			d = p.defineEnum()
		case grammar.TokTUPLE:
			d = p.defineTuple()
		case grammar.TokCOMPONENT, grammar.TokABSTRACT, grammar.TokPARTIAL:
			d = p.defineComponent()
		case grammar.TokFUNC, grammar.TokASYNC:
			d = p.defineFunc()
		case grammar.TokEVENT:
			d = p.defineEvent()
		case grammar.TokDECLARE:
			d = p.defineGraph()
		}
		if d == nil {
			break
		}
		decls = append(decls, d)
		if kw == grammar.TokFUNC || kw == grammar.TokASYNC || kw == grammar.TokEVENT {
			p.eos()
		}
		if p.pos == before {
			p.advance()
		}
	}
	return decls
}

func (p *handParser) skipDecoratorsAndEOS() {
	for {
		if p.at(grammar.TokL_BRACKET) {
			p.skipBracketGroup()
			continue
		}
		if p.atAny(grammar.TokSEMI, grammar.TokEOS) {
			p.advance()
			continue
		}
		return
	}
}

func (p *handParser) scanHeaderKeyword() grammar.TokenKind {
	save := p.pos
	defer func() { p.pos = save }()
	p.skipDecoratorsAndEOS()
	return p.cur().Kind
}

// headerKeyword resolves the effective declaration keyword without consuming
// tokens. PARTIAL/ABSTRACT can precede either `component` (G-020) or `enum`
// (G-018), so dispatch looks one modifier past them.
func (p *handParser) headerKeyword() grammar.TokenKind {
	kw := p.scanHeaderKeyword()
	if kw == grammar.TokPARTIAL || kw == grammar.TokABSTRACT {
		save := p.pos
		defer func() { p.pos = save }()
		p.skipDecoratorsAndEOS()
		for p.atAny(grammar.TokPARTIAL, grammar.TokABSTRACT) {
			p.advance()
		}
		return p.cur().Kind
	}
	return kw
}

func (p *handParser) defineTypeOrFuncPoint() ast.Decl {
	if p.at(grammar.TokDEFINE) && !p.at(grammar.TokL_BRACKET) && p.defineIsFuncPoint() {
		return p.defineFuncPointType()
	}
	return p.defineType()
}

// defineIsFuncPoint scans for a depth-0 COLON followed by an anon func header (G-016).
func (p *handParser) defineIsFuncPoint() bool {
	depth := 0
	for i := p.pos + 1; i < len(p.toks); i++ {
		t := p.toks[i].Kind
		switch t {
		case grammar.TokL_PAREN, grammar.TokL_BRACKET, grammar.TokL_CURLY:
			depth++
		case grammar.TokR_PAREN, grammar.TokR_BRACKET, grammar.TokR_CURLY:
			depth--
		case grammar.TokCOLON:
			if depth == 0 && i+1 < len(p.toks) {
				n := p.toks[i+1].Kind
				return n == grammar.TokFUNC || (n == grammar.TokASYNC && i+2 < len(p.toks) && p.toks[i+2].Kind == grammar.TokFUNC)
			}
		case grammar.TokSEMI, grammar.TokEOS, grammar.TokEOF:
			if depth == 0 {
				return false
			}
		}
	}
	return false
}

func (p *handParser) defineType() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForType)
	p.expect(grammar.TokDEFINE, "G-015")
	typ := p.typeRule()
	var target *ast.TypeRef
	if p.at(grammar.TokCOLON) {
		p.advance()
		tr := p.domainType()
		target = &tr
	}
	p.eos()
	return &ast.DefineDecl{Name: typeRefName(typ), Target: derefType(target), Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineFuncPointType() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForType)
	p.expect(grammar.TokDEFINE, "G-016")
	typ := p.typeRule()
	p.expect(grammar.TokCOLON, "G-016")
	fn := p.anonFuncHeaderDecl()
	p.eos()
	return &ast.DefineFuncPointDecl{Name: typeRefName(typ), Target: fn, Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineAlias() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForAlias)
	p.expect(grammar.TokALIAS, "G-017")
	name := p.qualifiedIdent()
	p.expect(grammar.TokASSIGN, "G-017")
	target := p.aliasStmt()
	p.eos()
	return &ast.AliasDecl{Name: name, Target: target, Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineEnum() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForEnum)
	partial := false
	if p.at(grammar.TokPARTIAL) {
		partial = true
		p.advance()
	}
	p.expect(grammar.TokENUM, "G-018")
	name := p.qualifiedIdent()
	p.expect(grammar.TokL_CURLY, "G-018")
	var members []ast.EnumMember
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		mattrs := p.decorators(decoratorForEnumElement)
		mstart := p.cur().Span
		mname := p.qualifiedIdent()
		m := ast.EnumMember{Name: mname, Decorators: mattrs, Span: mstart}
		if p.at(grammar.TokASSIGN) {
			p.advance()
			m.Value = p.basicLit()
		}
		members = append(members, m)
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	p.expect(grammar.TokR_CURLY, "G-018")
	p.eos()
	var elementType *ast.TypeRef
	for _, dec := range attrs {
		if dec.Name == "element" && len(dec.Args) > 0 {
			et := dec.Args[0]
			elementType = &et
		}
	}
	return &ast.EnumDecl{Name: name, ElementType: elementType, Members: members, Partial: partial, Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineTuple() ast.Decl {
	start := p.cur().Span
	p.expect(grammar.TokTUPLE, "G-019")
	name := p.qualifiedIdent()
	p.expect(grammar.TokL_CURLY, "G-019")
	var fields []ast.FieldDecl
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		fields = append(fields, p.fieldDecl())
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	p.expect(grammar.TokR_CURLY, "G-019")
	p.eos()
	return &ast.TupleDecl{Name: name, Fields: fields, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineComponent() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForComponent)
	abstract, partial := false, false
	if p.at(grammar.TokABSTRACT) {
		abstract = true
		p.advance()
	} else if p.at(grammar.TokPARTIAL) {
		partial = true
		p.advance()
	}
	p.expect(grammar.TokCOMPONENT, "G-020")
	name := p.qualifiedIdent()
	p.expect(grammar.TokL_CURLY, "G-020")
	var fields []ast.FieldDecl
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		fdecs := p.decorators(decoratorForField)
		fd := p.fieldDecl()
		fd.Decorators = fdecs
		fields = append(fields, fd)
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	p.expect(grammar.TokR_CURLY, "G-020")
	p.eos()
	return &ast.ComponentDecl{Name: name, Fields: fields, Abstract: abstract, Partial: partial, Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) defineFunc() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForFunc)
	fn := p.funcHeaderDecl()
	return &ast.FuncDecl{
		Name: fn.Name, Params: fn.Params, Result: fn.Result,
		Async: fn.Async, Decorators: attrs, Span: handSpan(start, p.toks[p.pos-1].Span),
	}
}

func (p *handParser) defineEvent() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForEvent)
	e := p.eventHeaderDecl()
	return &ast.EventDecl{
		Name: e.Name, Params: e.Params, Decorators: attrs,
		Span: handSpan(start, p.toks[p.pos-1].Span),
	}
}

func (p *handParser) defineGraph() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForGraphCtx)
	p.expect(grammar.TokDECLARE, "G-022")
	static := false
	if p.at(grammar.TokSTATIC) {
		static = true
		p.advance()
	}
	p.expect(grammar.TokGRAPH, "G-022")
	name, _ := p.expect(grammar.TokIDENTIFIER, "G-022")
	p.expect(grammar.TokL_CURLY, "G-022")
	d := &ast.DeclareGraphDecl{Name: name.Text, Static: static, Decorators: attrs, Span: handSpan(start, name.Span)}
	for !p.atAny(grammar.TokR_CURLY, grammar.TokEOF) {
		before := p.pos
		if p.atAnonFuncStart() {
			fn := p.declareGraphDefFunc()
			d.Funcs = append(d.Funcs, fn)
		} else {
			d.Fields = append(d.Fields, p.declareGraphDefProp())
		}
		p.eos()
		if p.pos == before {
			p.advance()
		}
	}
	p.expect(grammar.TokR_CURLY, "G-022")
	p.eos()
	return d
}

func (p *handParser) declareGraphDefProp() ast.FieldDecl {
	start := p.cur().Span
	name := p.qualifiedIdent()
	typ := p.domainType()
	return ast.FieldDecl{Name: name, Type: typ, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) declareGraphDefFunc() ast.FuncDecl {
	start := p.cur().Span
	async := false
	if p.at(grammar.TokASYNC) {
		async = true
		p.advance()
	}
	p.expect(grammar.TokFUNC, "G-022")
	name := p.qualifiedIdent()
	sig := p.signature()
	return ast.FuncDecl{Name: name, Params: sig.Params, Result: sig.Result, Async: async, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) propertyDecl() ast.Decl {
	start := p.cur().Span
	attrs := p.decorators(decoratorForField)
	f := p.fieldDecl()
	f.Span = handSpan(start, p.toks[p.pos-1].Span)
	f.Decorators = attrs
	return &f
}

func (p *handParser) fieldDecl() ast.FieldDecl {
	start := p.cur().Span
	name := p.qualifiedIdent()
	f := ast.FieldDecl{Name: name, Span: start}
	if p.at(grammar.TokASSIGN) {
		p.advance()
		f.Init = p.fieldValue()
	} else {
		f.Type = p.domainType()
		if p.at(grammar.TokASSIGN) {
			p.advance()
			f.Init = p.fieldValue()
		}
	}
	f.Span = handSpan(start, p.toks[p.pos-1].Span)
	return f
}

func (p *handParser) fieldValue() ast.Expr {
	if n, ok := p.tryIdentLiteralValue(); ok {
		return n
	}
	return p.operand()
}

func (p *handParser) tryIdentLiteralValue() (ast.Expr, bool) {
	// Full domainType DOT qid first, then type_-only base (Color.Red shapes).
	fn := func() (ast.Expr, bool) {
		dt := p.domainType()
		if !p.at(grammar.TokDOT) {
			p.errorAt(p.cur(), "[G-023] expected '.' in identLiteralValue")
			return nil, false
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralValueExpr{Type: dt, Name: name, Span: dt.Span}, true
	}
	if n, ok := p.specNodeFollow(fn, followFieldValue); ok {
		return n, true
	}
	fn2 := func() (ast.Expr, bool) {
		tr := p.typeRule()
		dt := ast.TypeRef{Name: typeRefName(tr)}
		if !p.at(grammar.TokDOT) {
			p.errorAt(p.cur(), "[G-023] expected '.' in identLiteralValue")
			return nil, false
		}
		p.advance()
		name := p.qualifiedIdent()
		return &ast.IdentLiteralValueExpr{Type: dt, Name: name, Span: dt.Span}, true
	}
	return p.specNodeFollow(fn2, followFieldValue)
}

func (p *handParser) funcDecl() ast.Decl {
	start := p.cur().Span
	fn := p.funcHeaderDecl()
	fn.Body = p.codeBlock()
	fn.Span = handSpan(start, p.toks[p.pos-1].Span)
	return &fn
}

func (p *handParser) eventDecl() ast.Decl {
	start := p.cur().Span
	e := p.eventListenHeaderDecl()
	e.Body = p.codeBlock()
	e.Span = handSpan(start, p.toks[p.pos-1].Span)
	return &e
}

func (p *handParser) funcHeaderDecl() ast.FuncDecl {
	start := p.cur().Span
	async := false
	if p.at(grammar.TokASYNC) {
		async = true
		p.advance()
	}
	p.expect(grammar.TokFUNC, "G-021")
	nameSpan := p.cur().Span
	name := p.qualifiedIdent()
	sig := p.signature()
	return ast.FuncDecl{Name: name, Async: async, Params: sig.Params, Result: sig.Result, NameSpan: nameSpan, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) anonFuncHeaderDecl() ast.FuncTypeRef {
	async := false
	if p.at(grammar.TokASYNC) {
		async = true
		p.advance()
	}
	p.expect(grammar.TokFUNC, "G-050")
	sig := p.signature()
	return ast.FuncTypeRef{Async: async, Params: sig.Params, Result: sig.Result}
}

func (p *handParser) eventHeaderDecl() eventHeaderData {
	p.expect(grammar.TokEVENT, "G-021")
	name := p.qualifiedIdent()
	params := p.parametersRule()
	return eventHeaderData{Name: name, Params: params}
}

func (p *handParser) eventListenHeaderDecl() ast.EventDecl {
	start := p.cur().Span
	p.expect(grammar.TokEVENT, "G-023")
	q1 := p.qualifiedIdent()
	owner := ""
	name := q1
	if p.at(grammar.TokDOT) {
		p.advance()
		owner, name = q1, p.qualifiedIdent()
	}
	params := p.parametersRule()
	return ast.EventDecl{Name: name, QualifiedOwner: owner, Params: params, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) signature() signatureData {
	params := p.parametersWithOut()
	var result *ast.TypeRef
	if p.atDomainTypeStart() {
		tr := p.domainType()
		result = &tr
	}
	return signatureData{Params: params, Result: result}
}

func (p *handParser) parametersWithOut() []ast.Param {
	p.expect(grammar.TokL_PAREN, "G-024")
	var out []ast.Param
	if !p.at(grammar.TokR_PAREN) {
		for {
			out = append(out, p.parameterWithOutDecl())
			if !p.at(grammar.TokCOMMA) {
				break
			}
			p.advance()
		}
	}
	p.expect(grammar.TokR_PAREN, "G-024")
	return out
}

func (p *handParser) parameterWithOutDecl() ast.Param {
	start := p.cur().Span
	isOut := false
	if p.at(grammar.TokOUT) {
		p.expect(grammar.TokOUT, "G-025")
		p.expect(grammar.TokVAR, "G-025")
		isOut = true
	}
	name := p.qualifiedIdent()
	typ := p.domainType()
	var def ast.Expr
	if p.at(grammar.TokASSIGN) {
		p.advance()
		def = p.basicLit()
	}
	return ast.Param{Name: name, Type: typ, IsOut: isOut, Default: def, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

func (p *handParser) parametersRule() []ast.Param {
	p.expect(grammar.TokL_PAREN, "G-026")
	var out []ast.Param
	if !p.at(grammar.TokR_PAREN) {
		for {
			start := p.cur().Span
			name := p.qualifiedIdent()
			typ := p.domainType()
			out = append(out, ast.Param{Name: name, Type: typ, Span: handSpan(start, p.toks[p.pos-1].Span)})
			if !p.at(grammar.TokCOMMA) {
				break
			}
			p.advance()
		}
	}
	p.expect(grammar.TokR_PAREN, "G-026")
	return out
}

func (p *handParser) qualifiedIdent() string {
	if p.atGeneralIdent() {
		return p.advance().Text
	}
	p.errorAt(p.cur(), "[G-048] expected qualifiedIdent")
	return ""
}

func (p *handParser) generalIdent() string {
	return p.qualifiedIdent()
}

func (p *handParser) stringLit() string {
	if p.atAny(grammar.TokRAW_STRING_LIT, grammar.TokINTERPRETED_STRING_LIT) {
		raw := p.advance().Text
		if unq, err := strconv.Unquote(raw); err == nil {
			return unq
		}
		if len(raw) >= 2 {
			return raw[1 : len(raw)-1]
		}
		return raw
	}
	p.errorAt(p.cur(), "[G-052] expected string literal")
	return ""
}
