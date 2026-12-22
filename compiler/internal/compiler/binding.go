package compiler

// Value scopes, operand binding and symbolic output declarations.

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/syntax"
	"maps"
)

type storableKind uint8

const (
	localSlot storableKind = iota + 1
	graphField
)

// A resolved value has declaration identity, not just a spelling.
type valueSymbol struct {
	kind                       storableKind
	owner, name, typ, position string
	slot                       int
	source                     sourceType
}

type valueScope struct {
	parent   *valueScope
	values   map[string]valueSymbol
	baseSlot int
}

func newValueScope(parent *valueScope) *valueScope {
	return &valueScope{parent: parent, values: map[string]valueSymbol{}}
}

func (s *valueScope) find(name string) (valueSymbol, bool) {
	for at := s; at != nil; at = at.parent {
		if v, ok := at.values[name]; ok {
			return v, true
		}
	}
	return valueSymbol{}, false
}

func (c *graphCtx) declareSlot(name, typ, pos string) {
	c.declareTypedSlot(name, sourceType{text: typ, file: c.file}, pos)
}

func (c *graphCtx) declareTypedSlot(name string, typ sourceType, pos string) {
	if _, exists := c.scope.values[name]; exists || name == "" {
		c.unres("duplicate local:" + name)
		return
	}
	c.scope.values[name] = valueSymbol{kind: localSlot, owner: c.owner, name: name, typ: typ.text, position: pos, slot: c.nextSlot, source: typ}
	c.nextSlot++
}

func (c *graphCtx) value(name string) (valueSymbol, bool) {
	if s, ok := c.scope.find(name); ok {
		return s, true
	}
	if pos, m := c.fieldPos(name); m != nil {
		typ := c.graphMemberType(c.file, c.owner, m)
		return valueSymbol{kind: graphField, owner: c.owner, name: m.Name, typ: typ.text, position: pos, source: typ}, true
	}
	return valueSymbol{}, false
}

type fieldTypeKey struct{ file, name string }

func (c *graphCtx) graphMemberType(file, owner string, m *syntax.Member) sourceType {
	if m.TypeNode != nil {
		return typeAt(m.TypeNode, file)
	}
	// Implicitly typed fields can contain any of the explicitly typed
	// initializer forms. Use declaration syntax, including nested type arguments.
	for _, shape := range []struct{ value, typ syntax.Kind }{{syntax.KindListV, syntax.KindListT}, {syntax.KindMapV, syntax.KindMapT}, {syntax.KindTupleV, syntax.KindDomainType}} {
		if typ := findChild(unwrapTo(m.InitNode, shape.value), shape.typ); typ != nil {
			return typeAt(typ, file)
		}
	}
	typ := sourceType{text: primitiveLiteralType(m.InitText), file: file}
	if typ.text != "" || m.InitNode == nil || c.fieldTypes == nil {
		return typ
	}
	key := fieldTypeKey{file, m.Name}
	if cached, ok := c.fieldTypes[key]; ok {
		return cached
	}
	// Cache the declaration's type, including the unresolved sentinel used
	// while resolving it, so inference cannot recurse through field cycles.
	c.fieldTypes[key] = typ
	binder := *c
	binder.file, binder.display, binder.owner, binder.scope = file, displayPath(file), owner, nil
	if op, ok := binder.bindExpectedType(m.InitNode, typ); ok {
		typ = op.source
		typ.text = op.typ
		if typ.file == "" {
			typ.file = file
		}
		c.fieldTypes[key] = typ
	}
	return typ
}

// The call AST retains source syntax. Resolved targets and operand types
// travel through a separate IR record consumed by wire lowering.
type callSyntax struct {
	name, qualifier, position string
	builtinPosition           string
	args                      []*syntax.Node
	mode                      callMode
	receiver                  *typedOperand
	indirect                  *typedOperand
}

type callMode uint8

const (
	callExpression callMode = iota
	callStatement
	callStart
	callWait
)

type callable struct {
	file, owner, name, position, result string
	graphID                             string
	params                              []syntax.Param
	apiID                               uint64
	builtin                             bool
	async                               bool
	resultType                          *syntax.Node
	platform                            string
}

type callIR struct {
	target   callable
	result   sourceType // effective result of the operation, independent of mode
	resultID uint64
	position string
	operands []typedOperand
	mode     callMode
	receiver *typedOperand
	indirect *typedOperand
}

type typedOperand struct {
	typ, position  string
	source         sourceType
	symbol         valueSymbol
	literal        string
	list           []typedOperand
	entries        []mapEntry
	event          uint64
	outName        string
	enum           *alloc.EnumValue
	enumBase       string
	typeValue      *typeLiteral
	propertyValue  uint64
	functionValue  *functionValue
	graphRef       string
	enumLocal      uint64
	elementEnum    uint64
	property       *propertyIR
	graphField     *graphFieldIR
	collectionRead *collectionReadIR
	isNil          bool
	nilCast        bool
	componentView  uint64
	call           *callIR
	operator       *operatorIR
	locString      *locStringIR
	defaultValue   bool
	entity         string
}

func (c *graphCtx) operandType(expr *syntax.Node) string {
	op, _ := c.bindOperand(expr)
	return op.typ
}

func (c *graphCtx) bindOperand(expr *syntax.Node) (typedOperand, bool) {
	return c.bindExpectedOperand(expr, "")
}

// Bind a later expression against the declarations produced by earlier
// operands. The overlay is private to this binding attempt. The enclosing
// statement commits effects only after binding has selected the call.
func (c *graphCtx) bindAfter(prefix []typedOperand, expr *syntax.Node, expected string) (typedOperand, bool) {
	return c.bindAfterType(prefix, expr, sourceType{text: expected, file: c.file})
}

func (c *graphCtx) bindAfterType(prefix []typedOperand, expr *syntax.Node, expected sourceType) (typedOperand, bool) {
	scope, next := c.scope, c.nextSlot
	for _, op := range prefix {
		for out := range op.outputDeclarations() {
			if out.typ == "" {
				continue
			}
			if c.scope == scope {
				if scope == nil {
					return typedOperand{}, false
				}
				c.scope = &valueScope{parent: scope.parent, values: maps.Clone(scope.values)}
				defer func() { c.scope, c.nextSlot = scope, next }()
			}
			if _, duplicate := c.scope.values[out.outName]; duplicate {
				return typedOperand{}, false
			}
			c.declareTypedSlot(out.outName, out.source, out.position)
		}
	}
	return c.bindExpectedType(expr, expected)
}

// Outputs become visible after evaluating the call's input operands.
func (op typedOperand) outputDeclarations() func(func(typedOperand) bool) {
	return func(yield func(typedOperand) bool) { op.walkOutputDeclarations(yield) }
}

func (op typedOperand) walkOutputDeclarations(yield func(typedOperand) bool) bool {
	visit := func(children ...typedOperand) bool {
		for _, child := range children {
			if !child.walkOutputDeclarations(yield) {
				return false
			}
		}
		return true
	}
	switch {
	case op.call != nil:
		ir := op.call
		receiver := ir.inputReceiver()
		if receiver != nil && !visit(*receiver) || !visit(ir.operands...) {
			return false
		}
		for _, arg := range ir.operands {
			if arg.outName != "" && !yield(arg) {
				return false
			}
		}
	case op.operator != nil:
		return visit(op.operator.left, op.operator.right)
	case op.property != nil:
		return visit(op.property.receiver)
	case op.graphField != nil && op.graphField.receiver != nil:
		return visit(*op.graphField.receiver)
	case op.collectionRead != nil:
		return visit(op.collectionRead.base, op.collectionRead.key)
	case op.functionValue != nil && op.functionValue.receiver != nil:
		return visit(*op.functionValue.receiver)
	case op.locString != nil:
		return visit(op.locString.text, op.locString.arguments)
	case op.list != nil:
		return visit(op.list...)
	case op.entries != nil:
		for _, entry := range op.entries {
			if !visit(entry.key, entry.value) {
				return false
			}
		}
	}
	return true
}

func (c *graphCtx) bindExpectedOperand(expr *syntax.Node, expected string) (typedOperand, bool) {
	return c.bindExpectedType(expr, sourceType{text: expected, file: c.file})
}

func (c *graphCtx) bindExpectedType(expr *syntax.Node, expected sourceType) (typedOperand, bool) {
	if expr == nil {
		return typedOperand{}, false
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) == 3 &&
		expr.Children[0].Tok == "(" && expr.Children[2].Tok == ")" {
		return c.bindExpectedType(expr.Children[1], expected)
	}
	if loc := unwrapTo(expr, syntax.KindLocStrV); loc != nil {
		text, ok := c.bindOperand(findChild(loc, syntax.KindExpression))
		args, valid := c.bindExpectedOperand(findChild(loc, syntax.KindListV), "List<object>")
		if ok && text.typ == "string" && valid && args.list != nil {
			return typedOperand{typ: "LocString", locString: &locStringIR{text, args}}, true
		}
		return typedOperand{}, false
	}
	if v := unwrapTo(expr, syntax.KindVectorV); v != nil {
		return c.bindVectorLiteral(v)
	}
	if literal := unwrapTo(expr, syntax.KindBasicLit); literal != nil {
		raw := tokTextJoined(literal)
		if typ := primitiveLiteralType(raw); typ != "" {
			if (typ == "int" || typ == "float") && expected.text != "" && c.isBigFloatType(expected.file, expected.text) {
				typ = "BigFloat"
			}
			return typedOperand{typ: typ, position: c.pos(tokAt(literal)), literal: raw}, true
		}
	}
	tokens := allChan0(expr)
	if len(tokens) == 1 {
		raw := tokens[0].Tok
		pos := c.pos(tokens[0])
		if sym, ok := c.value(raw); ok {
			return typedOperand{typ: sym.typ, source: sym.source, position: pos, symbol: sym}, sym.typ != ""
		}
		if raw == "thisEntity" {
			return typedOperand{typ: "entity<Entity>", position: pos, entity: raw}, true
		}
		if raw == "globalEntity" {
			return typedOperand{typ: "entity<Global>", position: pos, entity: raw}, true
		}
		if raw == "nil" {
			return typedOperand{typ: "nil", isNil: true, position: pos}, true
		}
		if typ := primitiveLiteralType(raw); typ != "" {
			return typedOperand{typ: typ, position: pos, literal: raw}, true
		}
		if sig, ok := c.bindEvent("", raw); ok {
			return c.eventOperand(sig.id), true
		}
		if operand, ok := c.bindGraphRef(raw); ok {
			return operand, true
		}
		return c.bindFunctionValue("", raw, nil, expected)
	}
	if p, ok := c.bindProperty(expr); ok {
		return typedOperand{typ: p.source.text, source: p.source, property: &p}, true
	}
	if p, ok := c.bindGraphField(expr); ok {
		return typedOperand{typ: p.typ, source: p.source, graphField: &p}, true
	}
	if ir, ok := c.bindCollectionRead(expr); ok {
		return typedOperand{typ: ir.typ, source: ir.source, collectionRead: &ir}, true
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) == 3 && expr.Children[1].Tok == "." &&
		expr.Children[2].Kind == syntax.KindQualifiedIdent {
		if qualifier, receiver, ok := c.projectSelector(expr.Children[0]); ok {
			if value, ok := c.bindFunctionValue(qualifier, identOf(expr.Children[2]), receiver, expected); ok {
				return value, true
			}
		}
	}
	if v, ok := c.bindVectorAxis(expr); ok {
		return v, true
	}
	if v, ok := c.bindComponentView(expr); ok {
		return v, true
	}
	if v, ok := c.bindEditorEnum(expr); ok {
		return v, true
	}
	if v, ok := c.bindTypeValue(expr); ok {
		return v, true
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) == 3 && expr.Children[1].Tok == "as" {
		value, ok := c.bindOperand(expr.Children[0])
		if !ok {
			return typedOperand{}, false
		}
		return c.bindCast(value, typeAt(expr.Children[2], c.file))
	}
	if len(tokens) == 3 && tokens[1].Tok == "." {
		if sig, ok := c.bindEvent(tokens[0].Tok, tokens[2].Tok); ok {
			return c.eventOperand(sig.id), true
		}
		if v, ok := c.bindEnum(expr, "", tokens[0].Tok, tokens[2].Tok); ok {
			return v, true
		}
		if v, ok := c.bindPropertyValue("", tokens[0].Tok, tokens[2].Tok); ok {
			return v, true
		}
	}
	if len(tokens) == 5 && tokens[1].Tok == "." && tokens[3].Tok == "." {
		if v, ok := c.bindEnum(expr, tokens[0].Tok, tokens[2].Tok, tokens[4].Tok); ok {
			return v, true
		}
		if v, ok := c.bindPropertyValue(tokens[0].Tok, tokens[2].Tok, tokens[4].Tok); ok {
			return v, true
		}
	}
	if op, ok := c.bindCollectionLiteral(expr, expected); ok {
		return op, true
	}
	if op, ok := c.bindTupleLiteral(expr, expected.text); ok {
		return op, true
	}
	if op, ok := c.bindOperator(expr); ok {
		return op, true
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) >= 3 && expr.Children[1].Tok == "(" {
		if s, ok := c.callTarget(expr.Children[0]); ok {
			collectCallArgs(&s, expr.Children[1:])
			if ir, ok := c.bindCall(s); ok {
				return typedOperand{typ: ir.result.text, source: ir.result, call: &ir}, true
			}
		}
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) >= 4 &&
		expr.Children[1].Tok == "." && expr.Children[2].Kind == syntax.KindQualifiedIdent && expr.Children[3].Tok == "(" {
		left, name := expr.Children[0], expr.Children[2]
		if qualifier, receiver, ok := c.projectSelector(left); ok {
			s := callSyntax{name: identOf(name), qualifier: qualifier, receiver: receiver,
				position: c.pos(tokAt(name)), builtinPosition: c.pos(tokAt(left))}
			collectCallArgs(&s, expr.Children[3:])
			if ir, ok := c.bindCall(s); ok {
				return typedOperand{typ: ir.result.text, source: ir.result, call: &ir}, true
			}
		}
	}
	return typedOperand{}, false
}

func (c *graphCtx) eventOperand(id uint64) typedOperand {
	if facts := c.graphFacts(); facts != nil {
		facts.Events[id] = true
	}
	return typedOperand{typ: "EventID", event: id}
}

// Assertions keep the representation of an evaluated operand. The binder
// must still replace its full type, including collection and callable shape.
