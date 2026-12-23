// Package parser turns lexer tokens into the typed ast.File tree.
//
// The parser is a hand-written recursive-descent + Pratt parser. Two
// stock ambiguities shape its design:
//
//  1. Generics vs comparison: `a<b>` is a comparison, but
//     `subject<Peer>.Items` and `List<int>{...}` are generic
//     instantiations. The parser speculatively parses a type-argument
//     list after `<` and commits only when a postfix continuation
//     (. ( { [ ++ --) follows; otherwise it backtracks and the `<`
//     becomes a comparison operator. This mirrors the stock grammar's
//     ordered alternatives without a CST retry tree.
//
//  2. Condition heads vs brace literals: `if cond { ... }` — a `{`
//     after an identifier in a head is the block, not a composite
//     literal. Head expressions are parsed with brace postfixes
//     restricted to explicitly generic heads (`List<int>{...}`),
//     which is unambiguous, while bare `{...}` literals remain
//     available as primaries.
package parser

import (
	"fmt"
	"strconv"
	"strings"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/lexer"
)

// Parse parses one source file. It always returns a File (possibly
// partial) plus diagnostics; malformed input produces diagnostics
// with Code "parse-error" (lexer errors keep "lex-error") and the
// parser resynchronizes at declaration/statement boundaries.
func Parse(path, src string) (*ast.File, []contract.Diagnostic) {
	toks, diags := lexer.Lex(path, src)
	p := &parser{file: path, toks: toks, diags: append([]contract.Diagnostic(nil), diags...)}
	f := p.parseFile()
	return f, p.diags
}

type parser struct {
	file  string
	toks  []lexer.Token
	pos   int
	extra *lexer.Token // split-off remainder (e.g. second '>' of ">>")
	steps int

	diags []contract.Diagnostic
	// nestedDepth > 0 inside parentheses/call arguments/indexes/
	// brace entries: newlines are insignificant there, matching the
	// stock grammar's mode switch (EOS only matters at statement
	// level). Expression postfix continuations check NLBefore only
	// at depth 0.
	nestedDepth int
	// braceMode restricts composite-literal postfixes in
	// condition/header heads (see package doc point 2):
	//   braceNormal       — composites allowed after any head
	//   braceHeadNone     — no composite postfix (block follows)
	//   braceHeadGeneric  — composite only after a generic head
	//                       (for-each collections: `List<int>{...}`)
	braceMode int
}

const (
	braceNormal = iota
	braceHeadNone
	braceHeadGeneric
)

// --- token stream primitives ---

func (p *parser) cur() lexer.Token  { return p.at(0) }
func (p *parser) peek() lexer.Token { return p.at(1) }

func (p *parser) at(off int) lexer.Token {
	if p.extra != nil {
		if off == 0 {
			return *p.extra
		}
		off--
	}
	idx := p.pos + off
	if idx >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[idx]
}

func (p *parser) advance() lexer.Token {
	p.steps++
	if p.extra != nil {
		t := *p.extra
		p.extra = nil
		return t
	}
	t := p.toks[p.pos]
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func (p *parser) eof() bool { return p.cur().Kind == lexer.EOF }

// parserState is the full rewindable parser state for speculative
// parses. Every ambiguity in this grammar (generic vs comparison,
// composite vs block in heads, func-type result vs next field) uses
// the same speculate/commit mechanism below instead of bespoke
// save/restore code per call site.
type parserState struct {
	pos   int
	extra *lexer.Token
	steps int
	diags int
}

func (p *parser) snapshot() parserState {
	return parserState{pos: p.pos, extra: p.extra, steps: p.steps, diags: len(p.diags)}
}

func (p *parser) restore(s parserState) {
	p.pos, p.extra, p.steps = s.pos, s.extra, s.steps
	p.diags = p.diags[:s.diags]
}

// speculate runs parse and commits only when parse produced no new
// diagnostics and commit (evaluated in the post-parse state)
// returns true. On failure the parser state is fully restored and
// speculative diagnostics are discarded.
func (p *parser) speculate(parse func(), commit func() bool) bool {
	s := p.snapshot()
	parse()
	if len(p.diags) != s.diags || !commit() {
		p.restore(s)
		return false
	}
	p.diags = p.diags[:s.diags]
	return true
}

func (p *parser) isText(s string) bool { return p.cur().Text == s }

// splitConsume consumes `want` from the front of the current token,
// pushing any remainder back as a new token. This is how nested
// generics split ">>" into two '>' closers.
func (p *parser) splitConsume(want string) bool {
	t := p.cur()
	if t.Text == want {
		p.advance()
		return true
	}
	if strings.HasPrefix(t.Text, want) && len(t.Text) > len(want) {
		rem := t.Text[len(want):]
		sp := t.Span
		sp.Col += len(want)
		p.advance()
		p.extra = &lexer.Token{Kind: lexer.Symbol, Text: rem, Span: sp}
		return true
	}
	return false
}

func (p *parser) errorf(span contract.Span, format string, args ...any) {
	p.diags = append(p.diags, contract.Diagnostic{
		Severity: "error",
		File:     p.file,
		Span:     span,
		Code:     "parse-error",
		Message:  fmt.Sprintf(format, args...),
	})
}

// expect consumes the wanted symbol/keyword if present.
func (p *parser) expect(text string) bool {
	if p.splitConsume(text) {
		return true
	}
	if !p.eof() {
		p.errorf(p.cur().Span, "expected %q, got %q", text, p.cur().Text)
	} else {
		p.errorf(p.cur().Span, "expected %q, got end of file", text)
	}
	return false
}

// expectIdent consumes an identifier token.
func (p *parser) expectIdent(what string) (string, contract.Span, bool) {
	t := p.cur()
	if t.Kind != lexer.Ident {
		p.errorf(t.Span, "expected %s, got %q", what, t.Text)
		return "", t.Span, false
	}
	p.advance()
	return t.Text, t.Span, true
}

func (p *parser) skipSemicolons() {
	for p.isText(";") {
		p.advance()
	}
}

// --- file / imports / declarations ---

func (p *parser) parseFile() *ast.File {
	f := &ast.File{Path: p.file}
	for !p.eof() {
		p.skipSemicolons()
		if p.eof() {
			break
		}
		if p.isText("import") {
			if imp, ok := p.parseImport(); ok {
				f.Imports = append(f.Imports, imp)
			}
			continue
		}
		before := p.steps
		decs := p.parseDecorators()
		if d := p.parseDecl(decs); d != nil {
			f.Decls = append(f.Decls, d)
		}
		if p.steps == before {
			// Guarantee progress on garbage input.
			p.errorf(p.cur().Span, "unexpected token %q", p.cur().Text)
			p.advance()
		}
	}
	return f
}

func decodeStringLiteral(raw string) string {
	if len(raw) >= 2 && raw[0] == '`' {
		return raw[1 : len(raw)-1]
	}
	if unq, err := strconv.Unquote(raw); err == nil {
		return unq
	}
	// Fallback: strip quotes and resolve the common escapes only.
	s := strings.Trim(raw, `"`)
	repl := strings.NewReplacer(`\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`, `\\`, `\`)
	return repl.Replace(s)
}

func (p *parser) parseImport() (ast.Import, bool) {
	span := p.advance().Span // import
	imp := ast.Import{Span: span}
	if p.cur().Kind == lexer.StringLit {
		imp.Target = decodeStringLiteral(p.advance().Text)
		if p.isText("as") {
			p.advance()
			alias, _, ok := p.expectIdent("import alias")
			if !ok {
				return imp, false
			}
			imp.Alias = alias
		}
		return imp, true
	}
	// Selective form: import Member as Alias from "path"
	member, _, ok := p.expectIdent("imported member")
	if !ok {
		p.syncToDeclStart()
		return imp, false
	}
	imp.Member = member
	// Stock also writes the alias-less selective form
	// (`import Res from "..."`); the member then names itself.
	imp.Alias = member
	if p.isText("as") {
		p.advance()
		alias, _, ok := p.expectIdent("import alias")
		if !ok {
			p.syncToDeclStart()
			return imp, false
		}
		imp.Alias = alias
	}
	if !p.expectIdentText("from") {
		p.syncToDeclStart()
		return imp, false
	}
	if p.cur().Kind != lexer.StringLit {
		p.errorf(p.cur().Span, "expected import path string, got %q", p.cur().Text)
		p.syncToDeclStart()
		return imp, false
	}
	imp.Target = decodeStringLiteral(p.advance().Text)
	return imp, true
}

func (p *parser) expectIdentText(text string) bool {
	if p.cur().Kind == lexer.Ident && p.cur().Text == text {
		p.advance()
		return true
	}
	p.errorf(p.cur().Span, "expected %q, got %q", text, p.cur().Text)
	return false
}

func (p *parser) parseDecorators() []ast.Decorator {
	var decs []ast.Decorator
	for p.isText("[") {
		span := p.advance().Span
		name, _, ok := p.expectIdent("decorator name")
		if !ok {
			p.syncPastBracket()
			continue
		}
		dec := ast.Decorator{Name: name, Span: span}
		// Decorator arguments are comma-separated types:
		// [combine A, B, C], [element float], [accept Vector3].
		for !p.isText("]") && !p.eof() {
			dec.Types = append(dec.Types, p.parseType())
			if p.isText(",") {
				p.advance()
				continue
			}
			break
		}
		p.expect("]")
		decs = append(decs, dec)
	}
	return decs
}

func (p *parser) syncPastBracket() {
	for !p.eof() && !p.isText("]") {
		p.advance()
	}
	p.expect("]")
}

var declStarters = map[string]bool{
	"import": true, "define": true, "alias": true, "enum": true,
	"component": true, "tuple": true, "event": true, "func": true,
	"graph": true, "static": true, "abstract": true, "partial": true,
	"async": true, "declare": true, "[": true,
}

func (p *parser) syncToDeclStart() {
	// Recovery at file level intentionally ignores brace depth:
	// garbage between declarations may contain unbalanced '{'
	// (e.g. `{{{`) that would otherwise swallow every following
	// declaration. We stop at the first token that plausibly starts
	// a declaration (keyword + the token shape that must follow).
	for !p.eof() {
		if p.isDeclStart() {
			return
		}
		p.advance()
	}
}

func (p *parser) isDeclStart() bool {
	t := p.cur()
	if t.Text == "[" {
		return true
	}
	if !declStarters[t.Text] {
		return false
	}
	next := p.peek()
	switch t.Text {
	case "component", "tuple", "enum", "graph", "define", "alias", "event":
		return next.Kind == lexer.Ident
	case "func":
		return next.Kind == lexer.Ident
	case "async":
		return next.Text == "func"
	case "import":
		return next.Kind == lexer.StringLit || next.Kind == lexer.Ident
	case "declare":
		return next.Text == "graph" || next.Text == "static"
	case "static", "abstract", "partial":
		return next.Kind == lexer.Ident || next.Text == "["
	}
	return true
}

// expectQualifiedName consumes Ident ('.' Ident)* — used for event
// names, which stock allows to be alias-qualified inside a graph
// (`event Contract.RegistryPing(...)` implements an imported event).
func (p *parser) expectQualifiedName(what string) (string, contract.Span, bool) {
	name, span, ok := p.expectIdent(what)
	if !ok {
		return "", span, false
	}
	for p.isText(".") && p.peek().Kind == lexer.Ident {
		p.advance()
		name += "." + p.advance().Text
	}
	return name, span, true
}

func (p *parser) parseDecl(decs []ast.Decorator) *ast.Decl {
	d := &ast.Decl{Decorators: decs, Span: p.cur().Span}
	// Modifiers may interleave with further decorators.
	for {
		switch p.cur().Text {
		case "static":
			d.Static = true
			p.advance()
		case "abstract":
			d.Abstract = true
			p.advance()
		case "partial":
			d.Partial = true
			p.advance()
		case "[":
			d.Decorators = append(d.Decorators, p.parseDecorators()...)
		default:
			goto kindSwitch
		}
	}
kindSwitch:
	if p.isText("declare") {
		// `declare [static] graph Name { ... }` — EditorGen's
		// external graph declarations (Res, package graphs).
		p.advance()
		d.Declare = true
		if p.isText("static") {
			d.Static = true
			p.advance()
		}
		if !p.isText("graph") {
			p.errorf(p.cur().Span, "expected \"graph\" after declare, got %q", p.cur().Text)
			p.syncToDeclStart()
			return nil
		}
		return p.parseGraphDecl(d)
	}
	switch {
	case p.cur().Kind == lexer.Ident && p.cur().Text == "define":
		p.advance()
		d.Kind = ast.DeclDefine
		name, span, ok := p.expectIdent("defined type name")
		if !ok {
			p.syncToDeclStart()
			return nil
		}
		d.Name, d.Span = name, span
		p.expect(":")
		d.Target = p.parseType()
	case p.cur().Kind == lexer.Ident && p.cur().Text == "alias":
		p.advance()
		d.Kind = ast.DeclAlias
		name, span, ok := p.expectIdent("alias name")
		if !ok {
			p.syncToDeclStart()
			return nil
		}
		d.Name, d.Span = name, span
		p.expect("=")
		d.Target = p.parseType()
	case p.isText("enum"):
		return p.parseEnumDecl(d)
	case p.isText("component"):
		return p.parseComponentLike(d, ast.DeclComponent)
	case p.isText("tuple"):
		return p.parseComponentLike(d, ast.DeclTuple)
	case p.isText("event"):
		p.advance()
		d.Kind = ast.DeclEvent
		name, span, ok := p.expectQualifiedName("event name")
		if !ok {
			p.syncToDeclStart()
			return nil
		}
		d.Name, d.Span = name, span
		d.Params = p.parseParams()
		if p.isText("{") {
			d.Body = p.parseBlock()
		}
	case p.isText("async") || p.isText("func"):
		return p.parseTopFunc(d)
	case p.isText("graph"):
		return p.parseGraphDecl(d)
	default:
		p.errorf(p.cur().Span, "unexpected declaration starting with %q", p.cur().Text)
		p.syncToDeclStart()
		return nil
	}
	return d
}

func (p *parser) parseEnumDecl(d *ast.Decl) *ast.Decl {
	p.advance() // enum
	d.Kind = ast.DeclEnum
	name, span, ok := p.expectIdent("enum name")
	if !ok {
		p.syncToDeclStart()
		return nil
	}
	d.Name, d.Span = name, span
	if !p.expect("{") {
		p.syncToDeclStart()
		return nil
	}
	for !p.eof() && !p.isText("}") {
		p.skipSemicolons()
		if p.isText("}") || p.isText(",") {
			p.advance()
			continue
		}
		decs := p.parseDecorators()
		mname, mspan, ok := p.expectIdent("enum member name")
		if !ok {
			p.syncToEnumMember()
			continue
		}
		m := &ast.Member{Kind: ast.MemberEnumValue, Name: mname, Span: mspan, Decorators: decs}
		if p.isText("=") {
			p.advance()
			m.Init = p.parseExpression(0)
		}
		d.Members = append(d.Members, m)
		if p.isText(",") {
			p.advance()
		}
	}
	p.expect("}")
	return d
}

func (p *parser) syncToEnumMember() {
	for !p.eof() && !p.isText("}") && !p.isText(",") {
		p.advance()
	}
}

func (p *parser) parseComponentLike(d *ast.Decl, kind ast.DeclKind) *ast.Decl {
	p.advance() // component | tuple
	d.Kind = kind
	name, span, ok := p.expectIdent("declaration name")
	if !ok {
		p.syncToDeclStart()
		return nil
	}
	d.Name, d.Span = name, span
	if !p.expect("{") {
		p.syncToDeclStart()
		return nil
	}
	for !p.eof() && !p.isText("}") {
		p.skipSemicolons()
		if p.isText("}") {
			break
		}
		before := p.steps
		beforeDiags := len(p.diags)
		if m := p.parseFieldOrFuncMember(); m != nil {
			d.Members = append(d.Members, m)
		}
		if len(p.diags) > beforeDiags {
			p.syncInBody()
		}
		if p.steps == before {
			p.advance()
		}
		if p.isText(",") {
			p.advance()
		}
	}
	p.expect("}")
	return d
}

func (p *parser) parseGraphDecl(d *ast.Decl) *ast.Decl {
	p.advance() // graph
	d.Kind = ast.DeclGraph
	name, span, ok := p.expectIdent("graph name")
	if !ok {
		p.syncToDeclStart()
		return nil
	}
	d.Name, d.Span = name, span
	if !p.expect("{") {
		p.syncToDeclStart()
		return nil
	}
	for !p.eof() && !p.isText("}") {
		p.skipSemicolons()
		if p.isText("}") {
			break
		}
		before := p.steps
		beforeDiags := len(p.diags)
		if m := p.parseFieldOrFuncMember(); m != nil {
			d.Members = append(d.Members, m)
		}
		if len(p.diags) > beforeDiags {
			p.syncInBody()
		}
		if p.steps == before {
			p.advance()
		}
		if p.isText(",") {
			p.advance()
		}
	}
	p.expect("}")
	return d
}

// parseFieldOrFuncMember parses one member of a component/tuple/graph
// body: a decorated field, a func, or an event with body.
func (p *parser) parseFieldOrFuncMember() *ast.Member {
	decs := p.parseDecorators()
	if p.isText("event") {
		kw := p.advance()
		name, span, ok := p.expectQualifiedName("event name")
		if !ok {
			p.syncInBody()
			return nil
		}
		m := &ast.Member{Kind: ast.MemberEvent, Name: name, Span: span, Decorators: decs}
		_ = kw
		m.Params = p.parseParams()
		if p.isText("{") {
			m.Body = p.parseBlock()
		} else {
			p.errorf(p.cur().Span, "event %s expects a body", name)
		}
		return m
	}
	if p.isText("async") || p.isText("func") {
		async := false
		if p.isText("async") {
			async = true
			p.advance()
		}
		if !p.expect("func") {
			p.syncInBody()
			return nil
		}
		name, span, ok := p.expectIdent("function name")
		if !ok {
			p.syncInBody()
			return nil
		}
		m := &ast.Member{Kind: ast.MemberFunc, Name: name, Span: span, Decorators: decs, Async: async}
		m.Params = p.parseParams()
		if p.startsResultType() {
			m.Result = p.parseType()
		}
		if p.isText("{") {
			m.Body = p.parseBlock()
		}
		return m
	}
	// Field: Name [Type] [= Init]
	name, span, ok := p.expectIdent("field name")
	if !ok {
		p.syncInBody()
		return nil
	}
	m := &ast.Member{Kind: ast.MemberField, Name: name, Span: span, Decorators: decs}
	if !p.isText("=") && !p.isText("}") && !p.eof() {
		m.Type = p.parseType()
	}
	if p.isText("=") {
		p.advance()
		m.Init = p.parseExpression(0)
	}
	return m
}

func (p *parser) parseTopFunc(d *ast.Decl) *ast.Decl {
	d.Kind = ast.DeclFunc
	if p.isText("async") {
		d.Async = true
		p.advance()
	}
	p.expect("func")
	name, span, ok := p.expectIdent("function name")
	if !ok {
		p.syncToDeclStart()
		return nil
	}
	d.Name, d.Span = name, span
	d.Params = p.parseParams()
	if p.startsResultType() {
		d.Result = p.parseType()
	}
	if p.isText("{") {
		d.Body = p.parseBlock()
	}
	return d
}

func (p *parser) syncInBody() {
	// Skip to the next plausible member boundary: block end, a
	// decorator, a func/event/async keyword, or an identifier that
	// looks like `Name Type`, `Name =` or `Name<` (field starts).
	// Stopping at *any* identifier (the previous behaviour) made
	// recovery land mid-declaration and cascade.
	depth := 0
	for !p.eof() {
		t := p.cur()
		if depth == 0 && (t.Text == "}" || p.isMemberStart()) {
			return
		}
		switch t.Text {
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

func (p *parser) isMemberStart() bool {
	t := p.cur()
	if t.Text == "[" {
		return true
	}
	if t.Kind != lexer.Ident {
		return false
	}
	switch t.Text {
	case "func", "async", "event":
		return true
	}
	next := p.peek()
	return next.Kind == lexer.Ident || next.Text == "=" || next.Text == "<" || next.Text == "func"
}

// startsResultType reports whether the current token can begin a
// result type (as opposed to a following declaration or body).
func (p *parser) startsResultType() bool {
	t := p.cur()
	if t.Text == "(" {
		return true
	}
	if t.Kind != lexer.Ident {
		return false
	}
	if t.Text == "func" {
		// `func (` starts a func type; `func name` starts a decl.
		return p.peek().Text == "("
	}
	return !declStarters[t.Text] && t.Text != "async"
}

// funcTypeResult parses an optional func-type result speculatively.
// The ambiguity: in a field like `_Tick func(ms int)` followed by a
// field `_Brief func() string`, the token after the parameter list
// is the *next field's name*, not a result type. Commit rule: the
// candidate stands unless the following token opens a func-type
// (`func(`), which can only be the next field's type — meaning the
// candidate just consumed that field's name.
func (p *parser) funcTypeResult() *ast.TypeExpr {
	if !p.startsResultType() {
		return nil
	}
	var result *ast.TypeExpr
	ok := p.speculate(func() {
		result = p.parseTypePrimary()
	}, func() bool {
		return !(p.cur().Kind == lexer.Ident && p.cur().Text == "func" && p.peek().Text == "(")
	})
	if !ok {
		return nil
	}
	return result
}

// --- types ---

func (p *parser) parseType() *ast.TypeExpr {
	first := p.parseIntersection()
	if !p.isText("|") {
		return first
	}
	parts := []*ast.TypeExpr{first}
	for p.isText("|") {
		p.advance()
		parts = append(parts, p.parseIntersection())
	}
	return &ast.TypeExpr{Kind: ast.TypeUnion, Parts: parts, Span: first.Span}
}

func (p *parser) parseIntersection() *ast.TypeExpr {
	first := p.parseTypePrimary()
	if !p.isText("&") {
		return first
	}
	parts := []*ast.TypeExpr{first}
	for p.isText("&") {
		p.advance()
		parts = append(parts, p.parseTypePrimary())
	}
	return &ast.TypeExpr{Kind: ast.TypeIntersect, Parts: parts, Span: first.Span}
}

func (p *parser) parseTypePrimary() *ast.TypeExpr {
	t := p.cur()
	if t.Text == "(" {
		p.advance()
		inner := p.parseType()
		p.expect(")")
		return inner
	}
	if t.Kind == lexer.Ident && t.Text == "async" && p.peek().Text == "func" && p.at(2).Text == "(" {
		p.advance() // async
		p.advance() // func
		params := p.parseParams()
		ft := &ast.TypeExpr{Kind: ast.TypeFunc, Params: params, Span: t.Span, Async: true}
		ft.Result = p.funcTypeResult()
		return ft
	}
	if t.Kind == lexer.Ident && t.Text == "func" && p.peek().Text == "(" {
		p.advance()
		params := p.parseParams()
		ft := &ast.TypeExpr{Kind: ast.TypeFunc, Params: params, Span: t.Span}
		ft.Result = p.funcTypeResult()
		return ft
	}
	if t.Kind != lexer.Ident {
		p.errorf(t.Span, "expected type, got %q", t.Text)
		if !p.eof() && t.Text != "}" && t.Text != "," && t.Text != ")" {
			p.advance()
		}
		return &ast.TypeExpr{Kind: ast.TypeNamed, Name: "?", Span: t.Span}
	}
	p.advance()
	name := t.Text
	for p.isText(".") {
		// A '.' at type position that starts a float literal is not
		// a qualifier; qualified names need an ident after the dot.
		if p.peek().Kind != lexer.Ident {
			break
		}
		p.advance() // .
		name += "." + p.advance().Text
	}
	if args, ok := p.tryTypeArgs(); ok {
		return &ast.TypeExpr{Kind: ast.TypeGeneric, Name: name, Args: args, Span: t.Span}
	}
	return &ast.TypeExpr{Kind: ast.TypeNamed, Name: name, Span: t.Span}
}

// tryTypeArgs speculatively parses `<Type,...>` in type position.
// It commits only on a clean close; otherwise the '<' belongs to an
// outer comparison (e.g. the cast in `x as int < 0`, where `int` is
// the whole type and `< 0` is a comparison), and the speculative
// attempt is discarded wholesale by speculate().
func (p *parser) tryTypeArgs() ([]*ast.TypeExpr, bool) {
	if p.cur().Text == ">=" {
		return nil, false
	}
	if !p.looksLikeTypeArgs() {
		return nil, false
	}
	var args []*ast.TypeExpr
	closed := false
	ok := p.speculate(func() {
		if !p.splitConsume("<") || p.eof() {
			return
		}
		for {
			args = append(args, p.parseType())
			if p.isText(",") {
				p.advance()
				continue
			}
			break
		}
		if p.cur().Text == ">=" {
			return
		}
		closed = p.splitConsume(">")
	}, func() bool {
		return closed
	})
	if !ok {
		return nil, false
	}
	return args, true
}

func (p *parser) parseParams() []ast.Param {
	if !p.expect("(") {
		return nil
	}
	var params []ast.Param
	for !p.eof() && !p.isText(")") {
		params = append(params, p.parseParam())
		if p.isText(",") {
			p.advance()
			continue
		}
		break
	}
	p.expect(")")
	return params
}

func (p *parser) parseParam() ast.Param {
	prm := ast.Param{Span: p.cur().Span}
	if p.isText("out") && p.peek().Text == "var" {
		outSpan := p.cur().Span
		p.advance()
		p.advance()
		prm.Out = true
		name, span, ok := p.expectIdent("parameter name")
		if !ok {
			return prm
		}
		// Out parameters key their wire position strings by the
		// `out` keyword token, not the name token.
		prm.Name, prm.NameSpan, prm.Span = name, span, outSpan
		prm.Type = p.parseType()
	} else {
		// Named parameters are `name Type`; type-only parameters
		// (func types) are just `Type`. Speculatively read a name
		// then a type; on failure rewind and read a bare type. The
		// rewound attempt suppresses its diagnostics.
		save := p.snapshot()
		if name, span, ok := p.tryIdentName(); ok {
			if typ := p.tryParseType(); typ != nil {
				prm.Name, prm.Span, prm.NameSpan, prm.Type = name, span, span, typ
			} else {
				p.restore(save)
				prm.Type = p.parseType()
			}
		} else {
			prm.Type = p.parseType()
		}
	}
	if p.isText("=") {
		p.advance()
		prm.Default = p.parseExpression(0)
	}
	return prm
}

func (p *parser) tryIdentName() (string, contract.Span, bool) {
	t := p.cur()
	if t.Kind != lexer.Ident {
		return "", t.Span, false
	}
	// A lone identifier followed by a terminator is a type-only
	// parameter, not a name missing its type.
	next := p.peek()
	if next.Text == "," || next.Text == ")" || next.Text == "=" {
		return "", t.Span, false
	}
	p.advance()
	return t.Text, t.Span, true
}

// tryParseType parses a type only if one plausibly starts here;
// returns nil (having consumed nothing) otherwise. Used by the
// named-parameter speculation where any error means "rewind".
func (p *parser) tryParseType() *ast.TypeExpr {
	t := p.cur()
	if t.Kind != lexer.Ident && t.Text != "(" {
		return nil
	}
	before := len(p.diags)
	typ := p.parseType()
	if len(p.diags) != before {
		return nil
	}
	return typ
}
