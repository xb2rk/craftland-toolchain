package parser

import (
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/lexer"
)

// Precedence levels mirror the stock grammar's alternative order
// (proven by the v1 parser's differential tests against ANTLR).
// Higher binds tighter. Cast/call/postfix sit above binary ops.
const (
	precOr      = 1
	precAnd     = 2
	precCmp     = 3
	precBitOr   = 4
	precBitXor  = 5
	precBitAnd  = 6
	precShift   = 7
	precAdd     = 8
	precMul     = 9
	precUnary   = 10
	precPostfix = 11
	precCall    = 12
	precCast    = 13
)

func binaryPrecedence(text string) int {
	switch text {
	case "||":
		return precOr
	case "&&":
		return precAnd
	case "==", "!=", "<", "<=", ">", ">=":
		return precCmp
	case "|":
		return precBitOr
	case "^":
		return precBitXor
	case "&":
		return precBitAnd
	case "<<", ">>":
		return precShift
	case "+", "-":
		return precAdd
	case "*", "/", "%":
		return precMul
	}
	return 0
}

func isStmtStarter(text string) bool {
	switch text {
	case "var", "return", "if", "else", "while", "for", "wait", "start", "break", "continue":
		return true
	}
	return declStarters[text]
}

var assignOps = map[string]bool{
	"=": true, "+=": true, "-=": true, "*=": true, "/=": true,
	"%=": true, "|=": true, "&=": true, "^=": true, "<<=": true, ">>=": true,
}

// parseExpression parses a Pratt expression with minimum precedence.
// Postfix forms (member/index/generic/call/composite) and the `as`
// cast are loop-handled at their precedence tiers, exactly like the
// stock grammar's postfix alternatives.
func (p *parser) parseExpression(minPrec int) *ast.Expr {
	left := p.parsePrefix()
	for {
		// Newline terminates the expression at statement level when
		// the next token would be a postfix continuation (call,
		// member, index, generic, composite, ++/--): stock treats
		// the newline as EOS there, so `now\n(_Spin as T)<T>.X = 1`
		// is two statements, not a call of `now`. Binary operators
		// and `as` may still continue across lines. Inside
		// brackets (nestedDepth > 0) newlines are insignificant.
		if p.nestedDepth == 0 && p.cur().NLBefore {
			switch p.cur().Text {
			case ".", "[", "<", "{", "(", "++", "--":
				return left
			}
		}
		// Cast binds tightest (precCast above call/postfix in the
		// stock alternatives): `x as T` attaches to the immediate
		// operand, including inside a larger binary expression.
		if minPrec <= precCast && p.cur().Kind == lexer.Ident && p.cur().Text == "as" {
			p.advance()
			typ := p.parseType()
			left = &ast.Expr{Kind: ast.ExprBinary, Op: "as", Left: left, Type: typ, Span: left.Span}
			continue
		}
		if minPrec <= precPostfix {
			if p.isText(".") {
				p.advance()
				name, _, _ := p.expectIdentOrLiteral("member name")
				if left.Kind == ast.ExprIdent && left != nil {
					left.Name += "." + name
				} else {
					left = &ast.Expr{Kind: ast.ExprMember, Target: left, Name: name, Span: left.Span}
				}
				continue
			}
			if p.isText("[") {
				p.advance()
				idx := p.parseNestedExpr()
				p.expect("]")
				left = &ast.Expr{Kind: ast.ExprIndex, Target: left, Index: idx, Span: left.Span}
				continue
			}
			if p.isText("<") && (left.Kind == ast.ExprIdent || left.Kind == ast.ExprCall || left.Kind == ast.ExprMember || left.Kind == ast.ExprIndex || left.Kind == ast.ExprGeneric || left.Kind == ast.ExprBinary) {
				if args, ok := p.tryGenericArgs(); ok {
					left = &ast.Expr{Kind: ast.ExprGeneric, Target: left, GenArgs: args, Span: left.Span}
					continue
				}
			}
			if p.isText("{") {
				if p.braceMode != braceNormal {
					// Head context: the '{' may be the block opener.
					// Speculatively parse composite entries and commit
					// only when they parse cleanly *and* an expression
					// continuation follows the closing brace (another
					// '{' for the real block, a binary/postfix
					// operator, a terminator inside brackets...).
					// A statement block misread as entries either
					// errors or ends at a non-continuation token, in
					// which case state is restored and the '{' is
					// left for the block parser.
					if typ, ok := p.headCompositeCandidate(left); ok {
						if elems, ok2 := p.tryBraceEntries(); ok2 {
							left = &ast.Expr{Kind: ast.ExprComposite, Type: typ, Elems: elems, Span: left.Span}
							continue
						}
					}
				} else if typ, ok := p.compositeTypeFor(left); ok {
					elems := p.parseBraceEntries()
					left = &ast.Expr{Kind: ast.ExprComposite, Type: typ, Elems: elems, Span: left.Span}
					continue
				}
			}
			if p.isText("++") || p.isText("--") {
				op := p.advance().Text
				left = &ast.Expr{Kind: ast.ExprUnary, Op: op, Operand: left, Postfix: true, Span: left.Span}
				continue
			}
		}
		if minPrec <= precCall && p.isText("(") {
			args := p.parseCallArgs()
			left = &ast.Expr{Kind: ast.ExprCall, Func: left, Args: args, Span: left.Span}
			continue
		}
		prec := binaryPrecedence(p.cur().Text)
		if prec == 0 || prec < minPrec {
			break
		}
		op := p.advance().Text
		rhs := p.parseExpression(prec + 1)
		left = &ast.Expr{Kind: ast.ExprBinary, Op: op, Left: left, Right: rhs, Span: left.Span}
	}
	return left
}

// expectIdentOrLiteral accepts identifiers and integer literals as
// member names (tuple-field style accesses like `.0` do not occur in
// FC samples, but literal member names are cheap to tolerate here
// and diagnose later if they matter).
func (p *parser) expectIdentOrLiteral(what string) (string, bool, bool) {
	t := p.cur()
	if t.Kind == lexer.Ident || t.Kind == lexer.IntLit {
		p.advance()
		return t.Text, true, true
	}
	p.errorf(t.Span, "expected %s, got %q", what, t.Text)
	return "", false, false
}

func (p *parser) parsePrefix() *ast.Expr {
	t := p.cur()
	switch t.Text {
	case "-", "+", "!", "++", "--", "~":
		if t.Kind == lexer.Symbol {
			p.advance()
			operand := p.parseExpression(precUnary)
			return &ast.Expr{Kind: ast.ExprUnary, Op: t.Text, Operand: operand, Span: t.Span}
		}
	}
	return p.parsePrimary()
}

func (p *parser) parsePrimary() *ast.Expr {
	t := p.cur()
	switch t.Kind {
	case lexer.IntLit:
		p.advance()
		return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitInt, Text: t.Text, Span: t.Span}
	case lexer.FloatLit:
		p.advance()
		return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitFloat, Text: t.Text, Span: t.Span}
	case lexer.StringLit:
		p.advance()
		return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitString, Text: t.Text, Span: t.Span}
	case lexer.RawStringLit:
		p.advance()
		return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitRawString, Text: t.Text, Span: t.Span}
	case lexer.ColorLit:
		p.advance()
		return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitColor, Text: t.Text, Span: t.Span}
	case lexer.Ident:
		switch t.Text {
		case "true", "false":
			p.advance()
			return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitBool, Text: t.Text, Span: t.Span}
		case "nil":
			p.advance()
			return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitNil, Text: t.Text, Span: t.Span}
		case "typeof":
			if p.peek().Text == "(" {
				p.advance()
				p.advance() // (
				typ := p.parseType()
				p.expect(")")
				return &ast.Expr{Kind: ast.ExprTypeOf, Type: typ, Span: t.Span}
			}
		case "func":
			if p.peek().Text == "(" {
				return p.parseFuncLit(t.Span)
			}
		}
		p.advance()
		return &ast.Expr{Kind: ast.ExprIdent, Name: t.Text, Span: t.Span}
	}
	if t.Text == "(" {
		p.advance()
		inner := p.parseNestedExpr()
		p.expect(")")
		return inner
	}
	if t.Text == "{" {
		elems := p.parseBraceEntries()
		return &ast.Expr{Kind: ast.ExprComposite, Elems: elems, Span: t.Span}
	}
	p.errorf(t.Span, "expected expression, got %q", t.Text)
	if !p.eof() {
		p.advance()
	}
	return &ast.Expr{Kind: ast.ExprLit, Lit: ast.LitInt, Text: "0", Span: t.Span}
}

func (p *parser) parseFuncLit(span contract.Span) *ast.Expr {
	p.advance() // func
	params := p.parseParams()
	e := &ast.Expr{Kind: ast.ExprFuncLit, Params: params, Span: span}
	if p.startsResultType() {
		e.Result = p.parseTypePrimary()
	}
	if p.isText("{") {
		e.Body = p.parseBlock()
	} else {
		p.errorf(p.cur().Span, "expected function literal body")
	}
	return e
}

// looksLikeTypeArgs is a cheap token-level pre-scan used before any
// speculative type parse: starting at the current '<', it checks
// that a matching '>' exists within a bounded window and that every
// intervening token could appear inside a type argument list
// (identifiers, commas, dots, nested brackets, parentheses for
// func types). Literals, '=', '{' and comparison operators reject
// immediately. This keeps comparison-heavy code (`a < b`, `x < 0`)
// from paying for a full speculative parse that will be thrown away.
func (p *parser) looksLikeTypeArgs() bool {
	depth := 0
	for i := 0; i < 200; i++ {
		t := p.at(i)
		if t.Kind == lexer.EOF {
			return false
		}
		switch t.Text {
		case "<":
			depth++
			continue
		case "<<":
			depth += 2
			continue
		case ">":
			depth--
			if depth == 0 {
				return true
			}
			continue
		case ">>":
			depth -= 2
			if depth <= 0 {
				return true
			}
			continue
		case ">=":
			return false
		}
		if i == 0 {
			continue // unreachable for a genuine '<', kept for safety
		}
		switch t.Kind {
		case lexer.IntLit, lexer.FloatLit, lexer.StringLit, lexer.RawStringLit, lexer.ColorLit:
			return false
		}
		switch t.Text {
		case ".", ",", "(", ")", "[", "]", "&", "|", "=", "?", ":":
			// plausible inside type arguments / func-type params
		default:
			if t.Kind != lexer.Ident {
				return false
			}
		}
	}
	return false
}

// tryGenericArgs speculatively parses `<Type,...>` after an ident.
// It commits only when a postfix continuation follows the closing
// '>'; otherwise the '<' is a comparison and state is restored.
func (p *parser) tryGenericArgs() ([]*ast.TypeExpr, bool) {
	if !p.looksLikeTypeArgs() {
		return nil, false
	}
	savePos, saveExtra, saveSteps := p.pos, p.extra, p.steps
	saveDiags := len(p.diags)
	if p.cur().Text == ">=" {
		return nil, false
	}
	if !p.splitConsume("<") {
		return nil, false
	}
	var args []*ast.TypeExpr
	for {
		args = append(args, p.parseType())
		if p.isText(",") {
			p.advance()
			continue
		}
		break
	}
	if !p.splitConsume(">") {
		p.pos, p.extra, p.steps = savePos, saveExtra, saveSteps
		p.diags = p.diags[:saveDiags]
		return nil, false
	}
	// Commit rule: a successfully closed <...> is a generic
	// instantiation unless what follows could only be the right
	// operand of a comparison (an operand-start token). Postfix
	// continuations (. ( { [ ++ --), binary/assignment operators,
	// the `as` cast keyword and terminators all commit generic —
	// e.g. `target<Collider> == nil` is component access compared
	// against nil, while `a < b > c` stays a comparison chain
	// because `c` can only be a comparison operand.
	next := p.cur()
	commit := true
	switch next.Kind {
	case lexer.Ident:
		// `as` casts commit. An ident that opens the next statement
		// also commits: `x = hud<T>\ny = 1` / `y<T>.Field = 1` are
		// complete generic-access expressions followed by a new
		// statement (the lexer discards newlines, so the following
		// token pattern is the only boundary signal available).
		commit = next.Text == "as" || isStmtStarter(next.Text) ||
			assignOps[p.peek().Text] || p.peek().Text == "<" ||
			p.peek().Text == "." || p.peek().Text == "[" ||
			p.peek().Text == "(" || p.peek().Text == "++" || p.peek().Text == "--"
	case lexer.IntLit, lexer.FloatLit, lexer.StringLit, lexer.RawStringLit, lexer.ColorLit:
		commit = false
	case lexer.Symbol:
		commit = next.Text != "-" && next.Text != "!"
	}
	if commit {
		p.diags = p.diags[:saveDiags]
		return args, true
	}
	p.pos, p.extra, p.steps = savePos, saveExtra, saveSteps
	p.diags = p.diags[:saveDiags]
	return nil, false
}

// compositeTypeFor converts a postfix head expression into the type
// of a composite literal, when one is plausible: a bare identifier
// (Vector3{...}, Record{...}) or a generic instantiation
// (List<int>{...}). In condition heads (noBracePostfix) only the
// generic form is unambiguous, so bare identifiers are refused there.
// headCompositeCandidate maps a head-context postfix head to its
// composite type when the head shape is plausible (bare ident or
// generic instantiation). Commit is decided by tryBraceEntries.
func (p *parser) headCompositeCandidate(left *ast.Expr) (*ast.TypeExpr, bool) {
	switch left.Kind {
	case ast.ExprIdent:
		return &ast.TypeExpr{Kind: ast.TypeNamed, Name: left.Name, Span: left.Span}, true
	case ast.ExprGeneric:
		if left.Target != nil && left.Target.Kind == ast.ExprIdent {
			return &ast.TypeExpr{Kind: ast.TypeGeneric, Name: left.Target.Name, Args: left.GenArgs, Span: left.Span}, true
		}
	}
	return nil, false
}

// tryBraceEntries speculatively parses `{ entries }` in a head
// context. It commits only on a clean parse followed by an
// expression-continuation token (see the call site for rationale).
func (p *parser) tryBraceEntries() ([]ast.BraceEntry, bool) {
	savePos, saveExtra, saveSteps := p.pos, p.extra, p.steps
	saveDiags := len(p.diags)
	elems := p.parseBraceEntries()
	if len(p.diags) != saveDiags {
		p.pos, p.extra, p.steps = savePos, saveExtra, saveSteps
		p.diags = p.diags[:saveDiags]
		return nil, false
	}
	next := p.cur()
	// Commit tokens are expression continuations that can follow a
	// composite in head position: another '{' (the real block), a
	// member/index/postfix, a binary operator, an assignment, or
	// `as`. Deliberately excluded: '(' and ',' — inside calls and
	// brackets the parser is in nested mode where this speculative
	// path never runs, and at head level a following '(' is the
	// next statement's parenthesized expression, not a call.
	commit := next.Text == "{" || next.Text == "." || next.Text == "[" ||
		next.Text == "++" || next.Text == "--" ||
		assignOps[next.Text] || binaryPrecedence(next.Text) > 0 ||
		(next.Kind == lexer.Ident && next.Text == "as")
	if !commit {
		p.pos, p.extra, p.steps = savePos, saveExtra, saveSteps
		p.diags = p.diags[:saveDiags]
		return nil, false
	}
	return elems, true
}

func (p *parser) compositeTypeFor(left *ast.Expr) (*ast.TypeExpr, bool) {
	switch left.Kind {
	case ast.ExprIdent:
		return &ast.TypeExpr{Kind: ast.TypeNamed, Name: left.Name, Span: left.Span}, true
	case ast.ExprGeneric:
		if left.Target == nil || left.Target.Kind != ast.ExprIdent {
			return nil, false
		}
		return &ast.TypeExpr{Kind: ast.TypeGeneric, Name: left.Target.Name, Args: left.GenArgs, Span: left.Span}, true
	}
	return nil, false
}

// parseBraceEntries parses `{ ... }` contents: positional values,
// `key: value` map entries and `name=value` named entries.
func (p *parser) parseBraceEntries() []ast.BraceEntry {
	p.expect("{")
	var elems []ast.BraceEntry
	for !p.eof() && !p.isText("}") {
		first := p.parseNestedExpr()
		entry := ast.BraceEntry{}
		if p.isText(":") {
			p.advance()
			entry.Key = first
			entry.Value = p.parseNestedExpr()
		} else if p.isText("=") {
			p.advance()
			entry.Key = first
			entry.Named = true
			entry.Value = p.parseNestedExpr()
		} else {
			entry.Value = first
		}
		elems = append(elems, entry)
		if p.isText(",") {
			p.advance()
			continue
		}
		break
	}
	p.expect("}")
	return elems
}

func (p *parser) parseCallArgs() []*ast.Expr {
	p.expect("(")
	var args []*ast.Expr
	for !p.eof() && !p.isText(")") {
		if p.isText("out") && p.peek().Text == "var" {
			span := p.cur().Span
			p.advance()
			p.advance()
			name, _, ok := p.expectIdent("out variable name")
			if !ok {
				break
			}
			args = append(args, &ast.Expr{Kind: ast.ExprOutVar, Name: name, Span: span})
		} else {
			args = append(args, p.parseNestedExpr())
		}
		if p.isText(",") {
			p.advance()
			continue
		}
		break
	}
	p.expect(")")
	return args
}
