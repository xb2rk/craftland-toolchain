// Hand-written recursive-descent parser for the FC grammar producing
// syntax.Node trees identical in shape to the ANTLR converter output
// (syntax.Build over the generated parser). Rules mirror
// grammar/FCGParser.g4 one to one; expression precedence follows the
// ANTLR alternative order. Production cutover is Lane 5; until then
// the ANTLR recognizer remains the oracle for differential tests.
package parser

import (
	"craftland/compiler/internal/syntax"
)

// HandSource parses FC source with the hand parser.
type HandSource struct{}

// Parse returns the Node tree and the total error count (lexer
// recognition errors plus parser errors), matching the ANTLR Source
// counting contract.
func (HandSource) Parse(text string) (*syntax.Node, int) {
	toks, lexErrs := LexHand(text)
	ch0 := toks[:0]
	for _, t := range toks {
		if t.Channel == 0 {
			ch0 = append(ch0, t)
		}
	}
	p := &handParser{toks: ch0, genericFirst: true}
	root := p.sourceFile()
	return root, lexErrs + p.errs
}

type handParser struct {
	toks []HandToken
	pos  int
	errs int
	// genericFirst selects the generic-postfix reading of '<' over
	// the comparison reading during speculative expression parses
	// (see parseExprRetry); it is reset to true between retries.
	genericFirst bool
	// noTuplePrefix disallows tuple-literal type prefixes while
	// reparsing if/while/for heads, where a '{' after the condition
	// head belongs to the codeBlock.
	noTuplePrefix bool
}

// Follow sets for expression retry acceptance, derived from the
// grammar contexts that consume the expression afterwards.
var (
	followTerm         = map[int]bool{TokSEMI: true, TokEOS: true, TokEOF: true, TokRCURLY: true}
	followCommaRParen  = map[int]bool{TokCOMMA: true, TokRPAREN: true}
	followCommaRCurly  = map[int]bool{TokCOMMA: true, TokRCURLY: true}
	followRParen       = map[int]bool{TokRPAREN: true}
	followRBracket     = map[int]bool{TokRBRACKET: true}
	followColon        = map[int]bool{TokCOLON: true}
	followComma        = map[int]bool{TokCOMMA: true}
	followLCurly       = map[int]bool{TokLCURLY: true}
	followCommaLCurly  = map[int]bool{TokCOMMA: true, TokLCURLY: true, TokRPAREN: true}
	followLCurlyRParen = map[int]bool{TokLCURLY: true, TokRPAREN: true}
)

var followStatement = func() map[int]bool {
	m := map[int]bool{TokPLUSPLUS: true, TokMINUSMINUS: true, TokASSIGN: true}
	for t := range followTerm {
		m[t] = true
	}
	for t := range compoundAssignTypes {
		m[t] = true
	}
	return m
}()

// parseExprRetry parses an expression under the uniform ambiguity
// procedure: try the generic-postfix reading of '<' first (ANTLR
// alternative order); if the parse does not finish cleanly at a
// follow token, rewind and reparse with the comparison reading.
// Nested entry points retry independently against their own follow
// sets. Only genuinely ambiguous inputs (both readings complete
// cleanly) can diverge from ANTLR's simulation tie-break.
func (p *handParser) parseExprRetry(follow map[int]bool) *syntax.Node {
	savePos, saveErrs := p.pos, p.errs
	p.genericFirst = true
	n := p.parseExpression(0)
	if p.errs == saveErrs && follow[p.cur().Type] {
		return n
	}
	p.pos, p.errs = savePos, saveErrs
	p.genericFirst = false
	n = p.parseExpression(0)
	p.genericFirst = true
	return n
}

// withTupleAllowed runs fn with tuple-literal prefixes allowed,
// restoring the enclosing noTuplePrefix state afterwards. Used when
// entering nested contexts (parens, call arguments, indexes, brace
// literals) inside a reparsed condition head.
func (p *handParser) withTupleAllowed(fn func()) {
	save := p.noTuplePrefix
	p.noTuplePrefix = false
	fn()
	p.noTuplePrefix = save
}

func (p *handParser) cur() HandToken {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}

func (p *handParser) peek(n int) HandToken {
	i := p.pos + n
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}

func (p *handParser) at(typ int) bool { return p.cur().Type == typ }

func (p *handParser) atAny(t ...int) bool {
	for _, typ := range t {
		if p.cur().Type == typ {
			return true
		}
	}
	return false
}

func (p *handParser) advance() HandToken {
	t := p.cur()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}

func termOf(t HandToken) *syntax.Node {
	return &syntax.Node{Kind: syntax.KindNone, Tok: t.Text, TokType: syntax.TokKind(t.Type), Channel: t.Channel, Line: t.Line, Col: t.Col}
}

func ruleNode(kind syntax.Kind, children ...*syntax.Node) *syntax.Node {
	n := &syntax.Node{Kind: kind}
	if len(children) > 0 {
		n.Children = children
	}
	return n
}

// expect consumes the current token if it has the expected type and
// returns its terminal node; otherwise it records an error and
// returns a synthetic terminal without consuming.
func (p *handParser) expect(typ int) *syntax.Node {
	t := p.cur()
	if t.Type == typ {
		p.advance()
		return termOf(t)
	}
	p.errs++
	return &syntax.Node{Kind: syntax.KindNone, TokType: syntax.TokKind(typ), Line: t.Line, Col: t.Col}
}

func (p *handParser) errorf() { p.errs++ }

var generalIdentTypes = map[int]bool{
	TokELEMENT: true, TokFROM: true, TokTYPE: true, TokCOLOR: true,
	TokLIST: true, TokMAP: true, TokENTITY: true, TokIDENTIFIER: true,
}

func (p *handParser) atGeneralIdent() bool { return generalIdentTypes[p.cur().Type] }

var reservedTypeWords = map[int]bool{
	TokOBJECT: true, TokBOOL: true, TokINT: true, TokINT64: true,
	TokFLOAT: true, TokSTRING: true, TokVECTOR2: true, TokVECTOR3: true,
	TokQUATERNION: true, TokLOCSTRING: true, TokSTRUCT: true, TokEXPORT: true,
}

func isReservedTypeWord(typ int) bool { return reservedTypeWords[typ] }

func (p *handParser) atDomainTypeStart() bool {
	t := p.cur().Type
	return isReservedTypeWord(t) || t == TokENTITY || t == TokLIST || t == TokMAP ||
		t == TokASYNC || t == TokFUNC || generalIdentTypes[t]
}

func (p *handParser) atAnonFuncStart() bool {
	return p.at(TokFUNC) || (p.at(TokASYNC) && p.peek(1).Type == TokFUNC)
}

// --- small rules ---

func (p *handParser) generalIdent() *syntax.Node {
	if p.atGeneralIdent() {
		return ruleNode(syntax.KindGeneralIdentifierToken, termOf(p.advance()))
	}
	p.errorf()
	return ruleNode(syntax.KindGeneralIdentifierToken,
		&syntax.Node{Kind: syntax.KindNone, TokType: syntax.TokIdentifier, Line: p.cur().Line, Col: p.cur().Col})
}

func (p *handParser) qualifiedIdent() *syntax.Node {
	return ruleNode(syntax.KindQualifiedIdent, p.generalIdent())
}

func (p *handParser) eos() *syntax.Node {
	if p.atAny(TokSEMI, TokEOS, TokEOF) {
		return ruleNode(syntax.KindEos, termOf(p.advance()))
	}
	if p.at(TokRCURLY) || p.at(TokRPAREN) {
		// closingBracket() predicate alternative: empty match.
		return ruleNode(syntax.KindEos)
	}
	p.errorf()
	return ruleNode(syntax.KindEos)
}

func (p *handParser) stringLit() *syntax.Node {
	if p.atAny(TokRAWSTRING, TokINTERPRETEDSTRING) {
		return ruleNode(syntax.KindString, termOf(p.advance()))
	}
	p.errorf()
	return ruleNode(syntax.KindString)
}

// --- types ---

func (p *handParser) domainType() *syntax.Node {
	var children []*syntax.Node
	if p.atGeneralIdent() && p.peek(1).Type == TokDOT {
		children = append(children, p.qualifiedIdent(), termOf(p.advance()))
	}
	children = append(children, p.typeRule())
	return ruleNode(syntax.KindDomainType, children...)
}

func (p *handParser) typeRule() *syntax.Node {
	switch {
	case p.at(TokENTITY) && p.peek(1).Type == TokLESS:
		return ruleNode(syntax.KindType, ruleNode(syntax.KindTypeReservedWord, p.entityT()))
	case p.at(TokLIST) && p.peek(1).Type == TokLESS:
		return ruleNode(syntax.KindType, ruleNode(syntax.KindTypeReservedWord, p.listT()))
	case p.at(TokMAP) && p.peek(1).Type == TokLESS:
		return ruleNode(syntax.KindType, ruleNode(syntax.KindTypeReservedWord, p.mapT()))
	case isReservedTypeWord(p.cur().Type):
		return ruleNode(syntax.KindType, ruleNode(syntax.KindTypeReservedWord, termOf(p.advance())))
	case p.atAnonFuncStart():
		return ruleNode(syntax.KindType, p.anonFuncHeaderDecl())
	case p.atGeneralIdent():
		return ruleNode(syntax.KindType, ruleNode(syntax.KindTypeNotReservedWord, p.generalIdent()))
	default:
		p.errorf()
		return ruleNode(syntax.KindType)
	}
}

func (p *handParser) entityT() *syntax.Node {
	return ruleNode(syntax.KindEntityT, p.expect(TokENTITY), p.expect(TokLESS), p.domainType(), p.expect(TokGREATER))
}

func (p *handParser) listT() *syntax.Node {
	return ruleNode(syntax.KindListT, p.expect(TokLIST), p.expect(TokLESS), p.domainType(), p.expect(TokGREATER))
}

func (p *handParser) mapT() *syntax.Node {
	return ruleNode(syntax.KindMapT, p.expect(TokMAP), p.expect(TokLESS), p.domainType(), p.expect(TokCOMMA), p.domainType(), p.expect(TokGREATER))
}

func (p *handParser) outVar() *syntax.Node {
	return ruleNode(syntax.KindOutVar, p.expect(TokOUT), p.expect(TokVAR))
}

func (p *handParser) parameterWithOutDecl() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokOUT) {
		children = append(children, p.outVar())
	}
	children = append(children, p.qualifiedIdent(), p.domainType())
	if p.at(TokASSIGN) {
		children = append(children, termOf(p.advance()), p.basicLit())
	}
	return ruleNode(syntax.KindParameterWithOutDecl, children...)
}

func (p *handParser) parametersWithOut() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLPAREN)}
	if !p.at(TokRPAREN) {
		for {
			children = append(children, p.parameterWithOutDecl())
			if !p.at(TokCOMMA) {
				break
			}
			children = append(children, termOf(p.advance()))
		}
	}
	children = append(children, p.expect(TokRPAREN))
	return ruleNode(syntax.KindParametersWithOut, children...)
}

func (p *handParser) parameterDecl() *syntax.Node {
	return ruleNode(syntax.KindParameterDecl, p.qualifiedIdent(), p.domainType())
}

func (p *handParser) parametersRule() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLPAREN)}
	if !p.at(TokRPAREN) {
		for {
			children = append(children, p.parameterDecl())
			if !p.at(TokCOMMA) {
				break
			}
			children = append(children, termOf(p.advance()))
		}
	}
	children = append(children, p.expect(TokRPAREN))
	return ruleNode(syntax.KindParameters, children...)
}

func (p *handParser) signature() *syntax.Node {
	children := []*syntax.Node{p.parametersWithOut()}
	if p.atDomainTypeStart() {
		children = append(children, ruleNode(syntax.KindResult, p.domainType()))
	}
	return ruleNode(syntax.KindSignature, children...)
}

func (p *handParser) funcHeaderDecl() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokASYNC) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokFUNC), p.qualifiedIdent(), p.signature())
	return ruleNode(syntax.KindFuncHeaderDecl, children...)
}

func (p *handParser) anonFuncHeaderDecl() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokASYNC) {
		children = append(children, termOf(p.advance()))
	}
	children = append(children, p.expect(TokFUNC), p.signature())
	return ruleNode(syntax.KindAnonFuncHeaderDecl, children...)
}

// --- literals and operands ---

func (p *handParser) basicLit() *syntax.Node {
	switch p.cur().Type {
	case TokNILLIT:
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindNil, termOf(p.advance())))
	case TokTRUE, TokFALSE:
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindBoolV, termOf(p.advance())))
	case TokMINUS:
		minus := termOf(p.advance())
		if p.at(TokDECIMALLIT) {
			return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindInteger, minus, termOf(p.advance())))
		}
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindFloat, minus, termOf(p.advance())))
	case TokDECIMALLIT, TokBINARYLIT, TokOCTALLIT, TokHEXLIT, TokIMAGINARYLIT, TokRUNELIT:
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindInteger, termOf(p.advance())))
	case TokFLOATLIT, TokHEXFLOATLIT:
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindFloat, termOf(p.advance())))
	case TokRAWSTRING, TokINTERPRETEDSTRING:
		return ruleNode(syntax.KindBasicLit, p.stringLit())
	case TokCOLORHEX:
		return ruleNode(syntax.KindBasicLit, ruleNode(syntax.KindColorV, termOf(p.advance())))
	case TokVECTOR2, TokVECTOR3, TokQUATERNION:
		return ruleNode(syntax.KindBasicLit, p.vectorV())
	default:
		p.errorf()
		return ruleNode(syntax.KindBasicLit)
	}
}

func (p *handParser) vectorV() *syntax.Node {
	children := []*syntax.Node{termOf(p.advance()), p.expect(TokLCURLY)}
	children = append(children, p.braceBody(func(p *handParser) *syntax.Node {
		return ruleNode(syntax.KindLiteralList, p.literalList()...)
	})...)
	children = append(children, p.expect(TokRCURLY))
	return ruleNode(syntax.KindVectorV, children...)
}

// braceBody parses the optional `body (COMMA eos)?` tail shared by
// vectorV/listV/tupleV/mapV after the opening brace.
func (p *handParser) braceBody(body func(p *handParser) *syntax.Node) []*syntax.Node {
	var children []*syntax.Node
	if !p.at(TokRCURLY) {
		p.withTupleAllowed(func() { children = append(children, body(p)) })
	}
	if p.at(TokCOMMA) {
		children = append(children, termOf(p.advance()), p.eos())
	}
	return children
}

func (p *handParser) literalList() []*syntax.Node {
	var children []*syntax.Node
	for {
		children = append(children, p.parseExprRetry(followCommaRCurly))
		if !p.at(TokCOMMA) || p.peek(1).Type == TokRCURLY {
			break
		}
		children = append(children, termOf(p.advance()))
	}
	return children
}

func (p *handParser) listV() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokLIST) {
		children = append(children, p.listT())
	}
	children = append(children, p.expect(TokLCURLY))
	children = append(children, p.braceBody(func(p *handParser) *syntax.Node {
		return ruleNode(syntax.KindLiteralList, p.literalList()...)
	})...)
	children = append(children, p.expect(TokRCURLY))
	return ruleNode(syntax.KindListV, children...)
}

func (p *handParser) tupleV() *syntax.Node {
	var children []*syntax.Node
	if p.atTupleLiteralTypeStart() {
		children = append(children, p.tupleLiteralType())
	}
	children = append(children, p.expect(TokLCURLY))
	children = append(children, p.braceBody(func(p *handParser) *syntax.Node {
		return ruleNode(syntax.KindTupleNamedFieldList, p.tupleNamedFieldList()...)
	})...)
	children = append(children, p.expect(TokRCURLY))
	return ruleNode(syntax.KindTupleV, children...)
}

func (p *handParser) atTupleLiteralTypeStart() bool {
	if !p.atGeneralIdent() {
		return false
	}
	if p.peek(1).Type == TokLCURLY {
		return true
	}
	return p.peek(1).Type == TokDOT && generalIdentTypes[p.peek(2).Type] && p.peek(3).Type == TokLCURLY
}

func (p *handParser) tupleLiteralType() *syntax.Node {
	var children []*syntax.Node
	if p.peek(1).Type == TokDOT {
		children = append(children, p.qualifiedIdent(), termOf(p.advance()))
	}
	children = append(children, ruleNode(syntax.KindTypeNotReservedWord, p.generalIdent()))
	return ruleNode(syntax.KindTupleLiteralType, children...)
}

func (p *handParser) tupleNamedFieldList() []*syntax.Node {
	var children []*syntax.Node
	for {
		children = append(children, p.tupleNamedField())
		if !p.at(TokCOMMA) || p.peek(1).Type == TokRCURLY {
			break
		}
		children = append(children, termOf(p.advance()))
	}
	return children
}

func (p *handParser) tupleNamedField() *syntax.Node {
	return ruleNode(syntax.KindTupleNamedField, p.qualifiedIdent(), p.expect(TokASSIGN), p.parseExprRetry(followCommaRCurly))
}

func (p *handParser) mapV() *syntax.Node {
	var children []*syntax.Node
	if p.at(TokMAP) {
		children = append(children, p.mapT())
	}
	children = append(children, p.expect(TokLCURLY))
	children = append(children, p.braceBody(func(p *handParser) *syntax.Node {
		return ruleNode(syntax.KindMapLiteralList, p.mapLiteralList()...)
	})...)
	children = append(children, p.expect(TokRCURLY))
	return ruleNode(syntax.KindMapV, children...)
}

func (p *handParser) mapLiteralList() []*syntax.Node {
	var children []*syntax.Node
	for {
		children = append(children, p.mapLiteralListItem())
		if !p.at(TokCOMMA) || p.peek(1).Type == TokRCURLY {
			break
		}
		children = append(children, termOf(p.advance()))
	}
	return children
}

func (p *handParser) mapLiteralListItem() *syntax.Node {
	return ruleNode(syntax.KindMapLiteralListItem, p.parseExprRetry(followColon), p.expect(TokCOLON), p.parseExprRetry(followCommaRCurly))
}

func (p *handParser) locStrV() *syntax.Node {
	return ruleNode(syntax.KindLocStrV,
		p.expect(TokLOCSTRING), p.expect(TokLCURLY),
		p.parseExprRetry(followComma), p.expect(TokCOMMA), p.listV(), p.expect(TokRCURLY))
}

// braceLiteralKind classifies a bare {...} operand by scanning the
// token slice: a COLON at brace depth 1 means map, an ASSIGN at depth
// 1 means tuple, otherwise list (ANTLR picks the first matching
// alternative: listV before tupleV before mapV).
func (p *handParser) braceLiteralKind() syntax.Kind {
	depth := 0
	kind := syntax.KindListV
	for i := p.pos; i < len(p.toks); i++ {
		t := p.toks[i].Type
		switch t {
		case TokLCURLY, TokLBRACKET, TokLPAREN:
			depth++
		case TokRCURLY, TokRBRACKET, TokRPAREN:
			depth--
			if depth == 0 {
				return kind
			}
		case TokCOLON:
			if depth == 1 {
				return syntax.KindMapV
			}
		case TokASSIGN:
			if depth == 1 && kind == syntax.KindListV {
				kind = syntax.KindTupleV
			}
		case TokEOF:
			return kind
		}
	}
	return kind
}

func (p *handParser) typeofExpr() *syntax.Node {
	return ruleNode(syntax.KindTypeofExpr, p.expect(TokTYPEOF), p.expect(TokLPAREN), p.domainType(), p.expect(TokRPAREN))
}

func (p *handParser) operand() *syntax.Node {
	switch {
	case p.at(TokTYPEOF):
		return ruleNode(syntax.KindOperand, p.typeofExpr())
	case p.atAny(TokTHISENTITY, TokGLOBALENTITY):
		return ruleNode(syntax.KindOperand, termOf(p.advance()))
	case p.at(TokLOCSTRING):
		return ruleNode(syntax.KindOperand, p.locStrV())
	case p.at(TokLCURLY):
		switch p.braceLiteralKind() {
		case syntax.KindMapV:
			return ruleNode(syntax.KindOperand, p.mapV())
		case syntax.KindTupleV:
			return ruleNode(syntax.KindOperand, p.tupleV())
		default:
			return ruleNode(syntax.KindOperand, p.listV())
		}
	case p.at(TokLIST) && p.peek(1).Type == TokLESS && p.specSucceeds(func(p *handParser) bool {
		p.listT()
		return p.at(TokLCURLY)
	}):
		return ruleNode(syntax.KindOperand, p.listV())
	case p.at(TokMAP) && p.peek(1).Type == TokLESS && p.specSucceeds(func(p *handParser) bool {
		p.mapT()
		return p.at(TokLCURLY)
	}):
		return ruleNode(syntax.KindOperand, p.mapV())
	case !p.noTuplePrefix && p.atTupleLiteralTypeStart():
		return ruleNode(syntax.KindOperand, p.tupleV())
	case p.atBasicLitStart():
		return ruleNode(syntax.KindOperand, p.basicLit())
	case p.atGeneralIdent():
		return ruleNode(syntax.KindOperand, p.qualifiedIdent())
	default:
		p.errorf()
		return ruleNode(syntax.KindOperand)
	}
}

func (p *handParser) atBasicLitStart() bool {
	switch p.cur().Type {
	case TokNILLIT, TokTRUE, TokFALSE, TokDECIMALLIT, TokBINARYLIT, TokOCTALLIT,
		TokHEXLIT, TokIMAGINARYLIT, TokRUNELIT, TokFLOATLIT, TokHEXFLOATLIT,
		TokRAWSTRING, TokINTERPRETEDSTRING, TokCOLORHEX,
		TokVECTOR2, TokVECTOR3, TokQUATERNION:
		return true
	case TokMINUS:
		n := p.peek(1).Type
		return n == TokDECIMALLIT || n == TokFLOATLIT || n == TokHEXFLOATLIT
	}
	return false
}

// specSucceeds runs fn on a speculative parse (restoring position and
// error count afterwards) and reports whether fn returned true.
func (p *handParser) specSucceeds(fn func(p *handParser) bool) bool {
	savePos, saveErrs := p.pos, p.errs
	ok := fn(p) && p.errs == saveErrs
	p.pos, p.errs = savePos, saveErrs
	return ok
}

// --- expressions ---

const (
	precLogicalOr  = 1
	precLogicalAnd = 2
	precCompare    = 3
	precBitOr      = 4
	precBitXor     = 5
	precBitAnd     = 6
	precShift      = 7
	precAdd        = 8
	precMul        = 9
	precUnary      = 10
	precPostfix    = 11
	precCall       = 12
	precCast       = 13
)

func (p *handParser) parseExpression(minPrec int) *syntax.Node {
	left := p.parsePrefix()
	for {
		if p.at(TokAS) && precCast >= minPrec {
			asTok := termOf(p.advance())
			dt := p.domainType()
			left = ruleNode(syntax.KindExpression, left, asTok, dt)
			continue
		}
		if p.at(TokLPAREN) && precCall >= minPrec {
			args := p.callArguments()
			children := append([]*syntax.Node{left}, args...)
			left = ruleNode(syntax.KindExpression, children...)
			continue
		}
		if precPostfix >= minPrec {
			if p.at(TokDOT) {
				dot := termOf(p.advance())
				left = ruleNode(syntax.KindExpression, left, dot, p.qualifiedIdent())
				continue
			}
			if p.at(TokLBRACKET) {
				left = ruleNode(syntax.KindExpression, left, p.indexRule())
				continue
			}
			if p.at(TokLESS) && p.peek(1).Type != TokLESS {
				if children, ok := p.tryGenericPostfix(); ok {
					left = ruleNode(syntax.KindExpression, append([]*syntax.Node{left}, children...)...)
					continue
				}
			}
		}
		prec, isShift := p.binaryOp()
		if prec == 0 || prec < minPrec {
			break
		}
		var opNode *syntax.Node
		if isShift {
			opNode = ruleNode(syntax.KindExpressionBitShiftOp, termOf(p.advance()), termOf(p.advance()))
		} else {
			opNode = termOf(p.advance())
		}
		rhs := p.parseExpression(prec + 1)
		left = ruleNode(syntax.KindExpression, left, opNode, rhs)
	}
	return left
}

func (p *handParser) binaryOp() (prec int, shift bool) {
	if p.at(TokLESS) && p.peek(1).Type == TokLESS {
		return precShift, true
	}
	if p.at(TokGREATER) && p.peek(1).Type == TokGREATER {
		return precShift, true
	}
	switch p.cur().Type {
	case TokLOGICALOR:
		return precLogicalOr, false
	case TokLOGICALAND:
		return precLogicalAnd, false
	case TokEQUALS, TokNOTEQUALS, TokLESS, TokLESSOREQUALS, TokGREATER, TokGREATEROREQUALS:
		return precCompare, false
	case TokOR:
		return precBitOr, false
	case TokXOR:
		return precBitXor, false
	case TokAND:
		return precBitAnd, false
	case TokPLUS, TokMINUS:
		return precAdd, false
	case TokSTAR, TokDIV, TokMOD:
		return precMul, false
	}
	return 0, false
}

// tryGenericPostfix speculatively parses `< domainType (, domainType)* >`.
// On success it returns the consumed children (without the left operand).
func (p *handParser) tryGenericPostfix() ([]*syntax.Node, bool) {
	if !p.genericFirst {
		return nil, false
	}
	savePos, saveErrs := p.pos, p.errs
	var children []*syntax.Node
	children = append(children, termOf(p.advance()))
	ok := true
	for {
		before := p.errs
		dt := p.domainType()
		if p.errs != before {
			ok = false
			break
		}
		children = append(children, dt)
		if p.at(TokCOMMA) {
			children = append(children, termOf(p.advance()))
			continue
		}
		break
	}
	if ok && p.at(TokGREATER) {
		children = append(children, termOf(p.advance()))
		return children, true
	}
	p.pos, p.errs = savePos, saveErrs
	return nil, false
}

func (p *handParser) callArguments() []*syntax.Node {
	children := []*syntax.Node{p.expect(TokLPAREN)}
	p.withTupleAllowed(func() { p.callArgumentList(&children) })
	children = append(children, p.expect(TokRPAREN))
	return children
}

func (p *handParser) callArgumentList(children *[]*syntax.Node) {
	if !p.at(TokRPAREN) {
		for {
			*children = append(*children, p.callArgument())
			if !p.at(TokCOMMA) {
				break
			}
			*children = append(*children, termOf(p.advance()))
			if p.at(TokRPAREN) {
				break
			}
		}
	}
}

func (p *handParser) callArgument() *syntax.Node {
	if p.at(TokOUT) && p.peek(1).Type == TokVAR {
		return ruleNode(syntax.KindOutVarArgExpr, p.outVar(), p.qualifiedIdent())
	}
	return p.parseExprRetry(followCommaRParen)
}

func (p *handParser) indexRule() *syntax.Node {
	lb := p.expect(TokLBRACKET)
	var inner *syntax.Node
	p.withTupleAllowed(func() { inner = p.parseExprRetry(followRBracket) })
	return ruleNode(syntax.KindIndex, lb, inner, p.expect(TokRBRACKET))
}

func (p *handParser) parsePrefix() *syntax.Node {
	if p.atAny(TokEXCLAMATION, TokBITNOT, TokPLUS, TokMINUS) {
		if p.at(TokMINUS) {
			switch p.peek(1).Type {
			case TokDECIMALLIT, TokFLOATLIT, TokHEXFLOATLIT:
				return p.parsePrimary()
			}
		}
		op := termOf(p.advance())
		operand := p.parseExpression(precUnary)
		return ruleNode(syntax.KindExpression, op, operand)
	}
	return p.parsePrimary()
}

func (p *handParser) parsePrimary() *syntax.Node {
	if p.at(TokLPAREN) {
		if p.peek(1).Type == TokOUT {
			children := []*syntax.Node{termOf(p.advance())}
			for {
				children = append(children, p.callArgument())
				if !p.at(TokCOMMA) {
					break
				}
				children = append(children, termOf(p.advance()))
			}
			children = append(children, p.expect(TokRPAREN))
			return ruleNode(syntax.KindExpression, children...)
		}
		lp := termOf(p.advance())
		var inner *syntax.Node
		p.withTupleAllowed(func() { inner = p.parseExprRetry(followRParen) })
		rp := p.expect(TokRPAREN)
		return ruleNode(syntax.KindExpression, lp, inner, rp)
	}
	return ruleNode(syntax.KindExpression, ruleNode(syntax.KindPrimaryExpr, p.operand()))
}

// --- statements ---

func (p *handParser) expressionStmt() *syntax.Node {
	// ANTLR always takes the expression alternative here; the
	// parenthesized form is expression's own paren alternative. The
	// retry follow set is the codeBlock opener (grammar FOLLOW).
	return ruleNode(syntax.KindExpressionStmt, p.parseExprRetry(followLCurly))
}

func (p *handParser) codeBlock() *syntax.Node {
	children := []*syntax.Node{p.expect(TokLCURLY)}
	if !p.at(TokRCURLY) {
		children = append(children, p.statementList())
	}
	children = append(children, p.expect(TokRCURLY))
	return ruleNode(syntax.KindCodeBlock, children...)
}

func (p *handParser) statementList() *syntax.Node {
	var children []*syntax.Node
	for !p.at(TokRCURLY) && !p.at(TokEOF) {
		before := p.pos
		if p.atAny(TokSEMI, TokEOS) {
			children = append(children, termOf(p.advance()))
		}
		children = append(children, p.statement())
		children = append(children, p.eos())
		if p.pos == before {
			p.advance()
		}
	}
	return ruleNode(syntax.KindStatementList, children...)
}

func (p *handParser) statement() *syntax.Node {
	var child *syntax.Node
	switch p.cur().Type {
	case TokVAR:
		child = p.localVarDecl()
	case TokRETURN:
		child = p.returnStmt()
	case TokBREAK:
		child = ruleNode(syntax.KindBreakStmt, termOf(p.advance()))
	case TokCONTINUE:
		child = ruleNode(syntax.KindContinueStmt, termOf(p.advance()))
	case TokIF:
		child = p.ifStmt()
	case TokFOR:
		child = p.forStmt()
	case TokWHILE:
		child = p.whileStmt()
	default:
		child = p.exprStatement()
	}
	return ruleNode(syntax.KindStatement, child)
}

func (p *handParser) canStartExpression() bool {
	switch p.cur().Type {
	case TokLPAREN, TokLCURLY, TokTYPEOF, TokTHISENTITY, TokGLOBALENTITY,
		TokLOCSTRING, TokEXCLAMATION, TokBITNOT, TokPLUS, TokMINUS,
		TokNILLIT, TokTRUE, TokFALSE, TokDECIMALLIT, TokBINARYLIT, TokOCTALLIT,
		TokHEXLIT, TokIMAGINARYLIT, TokRUNELIT, TokFLOATLIT, TokHEXFLOATLIT,
		TokRAWSTRING, TokINTERPRETEDSTRING, TokCOLORHEX,
		TokVECTOR2, TokVECTOR3, TokQUATERNION:
		return true
	}
	return p.atGeneralIdent()
}

func (p *handParser) returnStmt() *syntax.Node {
	children := []*syntax.Node{termOf(p.advance())}
	if p.canStartExpression() {
		children = append(children, p.parseExprRetry(followTerm))
	}
	return ruleNode(syntax.KindReturnStmt, children...)
}

func (p *handParser) localVarDecl() *syntax.Node {
	children := []*syntax.Node{termOf(p.advance()), p.qualifiedIdent()}
	if p.at(TokASSIGN) {
		children = append(children, termOf(p.advance()), p.assignRHS())
	} else {
		children = append(children, p.domainType())
		if p.at(TokASSIGN) {
			children = append(children, termOf(p.advance()), p.assignRHS())
		}
	}
	return ruleNode(syntax.KindLocalVarDecl, children...)
}

func (p *handParser) assignRHS() *syntax.Node {
	if p.atAnonFuncStart() {
		return p.anonFuncDecl()
	}
	return p.parseExprRetry(followTerm)
}

func (p *handParser) anonFuncDecl() *syntax.Node {
	return ruleNode(syntax.KindAnonFuncDecl, p.anonFuncHeaderDecl(), p.codeBlock())
}

var compoundAssignTypes = map[int]bool{
	TokPLUSASSIGN: true, TokMINUSASSIGN: true, TokSTARASSIGN: true,
	TokDIVASSIGN: true, TokMODASSIGN: true, TokANDASSIGN: true,
	TokXORASSIGN: true, TokORASSIGN: true, TokRSHIFTASSIGN: true,
	TokLSHIFTASSIGN: true,
}

// exprStatement parses the expression-led statement forms:
// varSelfModify, varModify, funcPointModify, funcCallStatement.
func (p *handParser) exprStatement() *syntax.Node {
	var prefix []*syntax.Node
	hasPrefix := false
	if p.atAny(TokSTART, TokWAIT) {
		prefix = append(prefix, termOf(p.advance()))
		hasPrefix = true
	}
	e := p.parseExprRetry(followStatement)
	if !hasPrefix {
		if p.atAny(TokPLUSPLUS, TokMINUSMINUS) {
			return ruleNode(syntax.KindVarSelfModify, e, termOf(p.advance()))
		}
		if compoundAssignTypes[p.cur().Type] {
			op := termOf(p.advance())
			return ruleNode(syntax.KindVarModify, e, op, p.parseExprRetry(followTerm))
		}
		if p.at(TokASSIGN) {
			op := termOf(p.advance())
			if p.atAnonFuncStart() {
				return ruleNode(syntax.KindFuncPointModify, e, op, p.anonFuncDecl())
			}
			return ruleNode(syntax.KindVarModify, e, op, p.parseExprRetry(followTerm))
		}
	}
	if isCallShape(e) {
		children := append(prefix, e.Children[0])
		children = append(children, e.Children[1:]...)
		return ruleNode(syntax.KindFuncCallStatement, children...)
	}
	p.errorf()
	if hasPrefix {
		return ruleNode(syntax.KindFuncCallStatement, append(prefix, e)...)
	}
	return e
}

func isCallShape(e *syntax.Node) bool {
	if e.Kind != syntax.KindExpression || len(e.Children) < 3 {
		return false
	}
	first := e.Children[0]
	second := e.Children[1]
	return first.Kind == syntax.KindExpression &&
		second.Kind == syntax.KindNone && second.TokType == syntax.TokLParen
}

func (p *handParser) ifStmt() *syntax.Node {
	children := []*syntax.Node{p.ifBranchStmt()}
	for p.at(TokELSE) {
		if p.peek(1).Type == TokIF {
			elseTok := termOf(p.advance())
			children = append(children, ruleNode(syntax.KindElseIfBranchStmt, elseTok, p.ifBranchStmt()))
			continue
		}
		children = append(children, ruleNode(syntax.KindElseBranchStmt, termOf(p.advance()), p.codeBlock()))
		break
	}
	return ruleNode(syntax.KindIfStmt, children...)
}

func (p *handParser) ifBranchStmt() *syntax.Node {
	savePos, saveErrs := p.pos, p.errs
	ifTok := p.expect(TokIF)
	head := p.expressionStmt()
	block := p.codeBlock()
	if p.errs == saveErrs {
		return ruleNode(syntax.KindIfBranchStmt, ifTok, head, block)
	}
	// The '{' after the head may have been eaten as a tuple literal:
	// reparse the head with tuple prefixes disallowed (the codeBlock
	// itself is unaffected).
	p.pos, p.errs = savePos, saveErrs
	p.noTuplePrefix = true
	ifTok = p.expect(TokIF)
	head = p.expressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return ruleNode(syntax.KindIfBranchStmt, ifTok, head, block)
}

func (p *handParser) forStmt() *syntax.Node {
	savePos, saveErrs := p.pos, p.errs
	forTok := p.expect(TokFOR)
	head := p.forExpressionStmt()
	block := p.codeBlock()
	if p.errs == saveErrs {
		return ruleNode(syntax.KindForStmt, forTok, head, block)
	}
	p.pos, p.errs = savePos, saveErrs
	p.noTuplePrefix = true
	forTok = p.expect(TokFOR)
	head = p.forExpressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return ruleNode(syntax.KindForStmt, forTok, head, block)
}

func (p *handParser) forExpressionStmt() *syntax.Node {
	if p.at(TokLPAREN) {
		lp := termOf(p.advance())
		inner := p.forExpression()
		rp := p.expect(TokRPAREN)
		return ruleNode(syntax.KindForExpressionStmt, lp, inner, rp)
	}
	return ruleNode(syntax.KindForExpressionStmt, p.forExpression())
}

func (p *handParser) forExpression() *syntax.Node {
	q1 := p.qualifiedIdent()
	if p.at(TokCOMMA) {
		comma := termOf(p.advance())
		q2 := p.qualifiedIdent()
		inTok := p.expect(TokIN)
		return ruleNode(syntax.KindForExpression, ruleNode(syntax.KindRangeClause, q1, comma, q2, inTok, p.parseExprRetry(followLCurlyRParen)))
	}
	assign := p.expect(TokASSIGN)
	e1 := p.parseExprRetry(followComma)
	comma := p.expect(TokCOMMA)
	e2 := p.parseExprRetry(followCommaLCurly)
	children := []*syntax.Node{q1, assign, e1, comma, e2}
	if p.at(TokCOMMA) {
		children = append(children, termOf(p.advance()), p.parseExprRetry(followLCurlyRParen))
	}
	return ruleNode(syntax.KindForExpression, ruleNode(syntax.KindForClause, children...))
}

func (p *handParser) whileStmt() *syntax.Node {
	savePos, saveErrs := p.pos, p.errs
	whileTok := p.expect(TokWHILE)
	head := p.expressionStmt()
	block := p.codeBlock()
	if p.errs == saveErrs {
		return ruleNode(syntax.KindWhileStmt, whileTok, head, block)
	}
	p.pos, p.errs = savePos, saveErrs
	p.noTuplePrefix = true
	whileTok = p.expect(TokWHILE)
	head = p.expressionStmt()
	p.noTuplePrefix = false
	block = p.codeBlock()
	return ruleNode(syntax.KindWhileStmt, whileTok, head, block)
}

// --- graph members ---

func (p *handParser) funcDecl() *syntax.Node {
	return ruleNode(syntax.KindFuncDecl, p.funcHeaderDecl(), p.codeBlock())
}

func (p *handParser) eventDecl() *syntax.Node {
	return ruleNode(syntax.KindEventDecl, p.eventListenHeaderDecl(), p.codeBlock())
}

func (p *handParser) eventListenHeaderDecl() *syntax.Node {
	children := []*syntax.Node{p.expect(TokEVENT)}
	q1 := p.qualifiedIdent()
	if p.at(TokDOT) {
		children = append(children, q1, termOf(p.advance()), p.qualifiedIdent())
	} else {
		children = append(children, q1)
	}
	children = append(children, p.parametersRule())
	return ruleNode(syntax.KindEventListenHeaderDecl, children...)
}

func (p *handParser) propertyDecl() *syntax.Node {
	var children []*syntax.Node
	children = append(children, p.decorators(decoratorForField)...)
	children = append(children, p.fieldDecl())
	return ruleNode(syntax.KindPropertyDecl, children...)
}

func (p *handParser) fieldDecl() *syntax.Node {
	children := []*syntax.Node{p.qualifiedIdent()}
	if p.at(TokASSIGN) {
		children = append(children, termOf(p.advance()), p.fieldValue())
	} else {
		children = append(children, p.domainType())
		if p.at(TokASSIGN) {
			children = append(children, termOf(p.advance()), p.fieldValue())
		}
	}
	return ruleNode(syntax.KindFieldDecl, children...)
}

// fieldValue parses (operand | identLiteralValue) for field defaults.
func (p *handParser) fieldValue() *syntax.Node {
	if node, ok := p.tryIdentLiteralValue(); ok {
		return node
	}
	return p.operand()
}

func (p *handParser) tryIdentLiteralValue() (*syntax.Node, bool) {
	isTerm := func(t int) bool {
		switch t {
		case TokSEMI, TokEOS, TokEOF, TokRCURLY, TokCOMMA:
			return true
		}
		return false
	}
	// Form: generalIdent DOT generalIdent TERM
	if p.atGeneralIdent() && p.peek(1).Type == TokDOT && generalIdentTypes[p.peek(2).Type] && isTerm(p.peek(3).Type) {
		dt := ruleNode(syntax.KindDomainType,
			ruleNode(syntax.KindType,
				ruleNode(syntax.KindTypeNotReservedWord, p.generalIdent())))
		dot := termOf(p.advance())
		q := p.qualifiedIdent()
		return ruleNode(syntax.KindIdentLiteralValue, dt, dot, q), true
	}
	// Form: generalIdent DOT generalIdent DOT generalIdent TERM
	if p.atGeneralIdent() && p.peek(1).Type == TokDOT && generalIdentTypes[p.peek(2).Type] &&
		p.peek(3).Type == TokDOT && generalIdentTypes[p.peek(4).Type] && isTerm(p.peek(5).Type) {
		dt := ruleNode(syntax.KindDomainType, p.qualifiedIdent(), termOf(p.advance()),
			ruleNode(syntax.KindType, ruleNode(syntax.KindTypeNotReservedWord, p.generalIdent())))
		dot := termOf(p.advance())
		q := p.qualifiedIdent()
		return ruleNode(syntax.KindIdentLiteralValue, dt, dot, q), true
	}
	// Form: reservedTypeWord DOT generalIdent TERM
	if isReservedTypeWord(p.cur().Type) && p.peek(1).Type == TokDOT &&
		generalIdentTypes[p.peek(2).Type] && isTerm(p.peek(3).Type) {
		dt := ruleNode(syntax.KindDomainType,
			ruleNode(syntax.KindType, ruleNode(syntax.KindTypeReservedWord, termOf(p.advance()))))
		dot := termOf(p.advance())
		q := p.qualifiedIdent()
		return ruleNode(syntax.KindIdentLiteralValue, dt, dot, q), true
	}
	return nil, false
}

// --- decorators ---

type decoratorContext int

const (
	decoratorForType decoratorContext = iota
	decoratorForAlias
	decoratorForEnum
	decoratorForEnumElement
	decoratorForComponent
	decoratorForFunc
	decoratorForEvent
	decoratorForGraphCtx
	decoratorForField
)

// decorators parses a (possibly empty) run of `decorator eos` pairs.
func (p *handParser) decorators(ctx decoratorContext) []*syntax.Node {
	var children []*syntax.Node
	for p.at(TokLBRACKET) {
		children = append(children, p.curDecorator(ctx), p.eos())
	}
	return children
}

func (p *handParser) curDecorator(ctx decoratorContext) *syntax.Node {
	return ruleNode(decoratorWrapperKind(ctx), p.decoratorBody())
}

func decoratorWrapperKind(ctx decoratorContext) syntax.Kind {
	switch ctx {
	case decoratorForType:
		return syntax.KindDecoratorForTypeDecl
	case decoratorForAlias:
		return syntax.KindDecoratorForAliasDecl
	case decoratorForEnum:
		return syntax.KindDecoratorForEnumDecl
	case decoratorForEnumElement:
		return syntax.KindDecoratorForEnumElementDecl
	case decoratorForComponent:
		return syntax.KindDecoratorForComponentDecl
	case decoratorForFunc:
		return syntax.KindDecoratorForFuncDecl
	case decoratorForEvent:
		return syntax.KindDecoratorForEventDecl
	case decoratorForGraphCtx:
		return syntax.KindDecoratorForGraph
	default:
		return syntax.KindDecoratorForFieldDecl
	}
}

func (p *handParser) decoratorBody() *syntax.Node {
	lb := p.expect(TokLBRACKET)
	switch p.cur().Type {
	case TokACCEPT:
		kw := termOf(p.advance())
		children := []*syntax.Node{lb, kw, p.domainType()}
		for p.at(TokCOMMA) {
			children = append(children, termOf(p.advance()), p.domainType())
		}
		children = append(children, p.expect(TokRBRACKET))
		return ruleNode(syntax.KindDecoratorAcceptDecl, children...)
	case TokELEMENT:
		kw := termOf(p.advance())
		dt := p.domainType()
		rb := p.expect(TokRBRACKET)
		return ruleNode(syntax.KindDecoratorElementDecl, lb, kw, dt, rb)
	case TokBRIDGING:
		kw := termOf(p.advance())
		rb := p.expect(TokRBRACKET)
		return ruleNode(syntax.KindDecoratorBridgingDecl, lb, kw, rb)
	case TokCOMBINE:
		kw := termOf(p.advance())
		children := []*syntax.Node{lb, kw, p.domainType()}
		for p.at(TokCOMMA) {
			children = append(children, termOf(p.advance()), p.domainType())
		}
		children = append(children, p.expect(TokRBRACKET))
		return ruleNode(syntax.KindDecoratorCombineDecl, children...)
	case TokREADONLY:
		kw := termOf(p.advance())
		rb := p.expect(TokRBRACKET)
		return ruleNode(syntax.KindDecoratorReadOnlyDecl, lb, kw, rb)
	default:
		if p.at(TokIDENTIFIER) {
			name := termOf(p.advance())
			rb := p.expect(TokRBRACKET)
			return ruleNode(syntax.KindDecoratorCustomDecl, lb, name, rb)
		}
		p.errorf()
		return ruleNode(syntax.KindDecoratorCustomDecl, lb)
	}
}

// --- alias statements (header) ---

func (p *handParser) aliasStmt() *syntax.Node {
	return p.parseAlias(1)
}

func (p *handParser) parseAlias(minPrec int) *syntax.Node {
	var left *syntax.Node
	if p.at(TokLPAREN) {
		lp := termOf(p.advance())
		inner := p.parseAlias(0)
		rp := p.expect(TokRPAREN)
		left = ruleNode(syntax.KindAliasStmt, lp, inner, rp)
	} else {
		left = ruleNode(syntax.KindAliasStmt, p.domainType())
	}
	for {
		prec := 0
		switch p.cur().Type {
		case TokOR:
			prec = 1
		case TokAND:
			prec = 2
		}
		if prec == 0 || prec < minPrec {
			break
		}
		op := termOf(p.advance())
		right := p.parseAlias(prec + 1)
		left = ruleNode(syntax.KindAliasStmt, left, op, right)
	}
	return left
}
