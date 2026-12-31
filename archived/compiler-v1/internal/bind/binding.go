package bind

// Value scopes, operand binding and symbolic output declarations.

import (
	"craftland/compiler/internal/carrier"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
	"maps"
)

// Restored in V2-3d: these GraphCtx helpers were inside the excised
// valueScope/valueSymbol definition block in binding.go; they are bind
// behavior, not IR vocabulary.
func (c *GraphCtx) declareSlot(name, typ, pos string) {
	c.declareTypedSlot(name, syntax.SourceType{Text: typ, File: c.File}, pos)
}

func (c *GraphCtx) declareTypedSlot(name string, typ syntax.SourceType, pos string) {
	if _, exists := c.Scope.Values[name]; exists || name == "" {
		c.unres("duplicate local:" + name)
		return
	}
	c.Scope.Values[name] = irpkg.ValueSymbol{Kind: irpkg.LocalSlot, Owner: c.Owner, Name: name, Typ: typ.Text, Position: pos, Slot: c.NextSlot, Source: typ}
	c.NextSlot++
}

func (c *GraphCtx) value(name string) (irpkg.ValueSymbol, bool) {
	if s, ok := c.Scope.Find(name); ok {
		return s, true
	}
	if pos, m := c.fieldPos(name); m != nil {
		typ := c.graphMemberType(c.File, c.Owner, m)
		return irpkg.ValueSymbol{Kind: irpkg.GraphField, Owner: c.Owner, Name: m.Name, Typ: typ.Text, Position: pos, Source: typ}, true
	}
	return irpkg.ValueSymbol{}, false
}

func (c *GraphCtx) graphMemberType(file, owner string, m *syntax.Member) syntax.SourceType {
	if m.TypeNode != nil {
		return syntax.TypeAt(m.TypeNode, file)
	}
	// Implicitly typed fields can contain any of the explicitly typed
	// initializer forms. Use declaration syntax, including nested type arguments.
	for _, shape := range []struct{ value, typ syntax.Kind }{{syntax.KindListV, syntax.KindListT}, {syntax.KindMapV, syntax.KindMapT}, {syntax.KindTupleV, syntax.KindDomainType}} {
		if typ := findChild(unwrapTo(m.InitNode, shape.value), shape.typ); typ != nil {
			return syntax.TypeAt(typ, file)
		}
	}
	typ := syntax.SourceType{Text: carrier.Table.LiteralKind(m.InitText), File: file}
	if typ.Text != "" || m.InitNode == nil || c.FieldTypes == nil {
		return typ
	}
	key := fieldTypeKey{file, m.Name}
	if cached, ok := c.FieldTypes[key]; ok {
		return cached
	}
	// Cache the declaration's type, including the unresolved sentinel used
	// while resolving it, so inference cannot recurse through field cycles.
	c.FieldTypes[key] = typ
	binder := *c
	binder.File, binder.Display, binder.Owner, binder.Scope = file, displayPath(file), owner, nil
	if op, ok := binder.bindExpectedType(m.InitNode, typ); ok {
		typ = op.Source
		typ.Text = op.Typ
		if typ.File == "" {
			typ.File = file
		}
		c.FieldTypes[key] = typ
	}
	return typ
}

// The call AST retains source syntax. Resolved targets and operand types
// travel through a separate IR record consumed by wire lowering.
type callSyntax struct {
	name, qualifier, position string
	builtinPosition           string
	args                      []*syntax.Node
	mode                      irpkg.CallMode
	receiver                  *irpkg.TypedOperand
	indirect                  *irpkg.TypedOperand
}

func (c *GraphCtx) operandType(expr *syntax.Node) string {
	op, _ := c.bindOperand(expr)
	return op.Typ
}

func (c *GraphCtx) bindOperand(expr *syntax.Node) (irpkg.TypedOperand, bool) {
	return c.bindExpectedOperand(expr, "")
}

// Bind a later expression against the declarations produced by earlier
// operands. The overlay is private to this binding attempt. The enclosing
// statement commits effects only after binding has selected the call.
func (c *GraphCtx) bindAfter(prefix []irpkg.TypedOperand, expr *syntax.Node, expected string) (irpkg.TypedOperand, bool) {
	return c.bindAfterType(prefix, expr, syntax.SourceType{Text: expected, File: c.File})
}

func (c *GraphCtx) bindAfterType(prefix []irpkg.TypedOperand, expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	scope, next := c.Scope, c.NextSlot
	for _, op := range prefix {
		for out := range op.OutputDeclarations() {
			if out.Typ == "" {
				continue
			}
			if c.Scope == scope {
				if scope == nil {
					return irpkg.TypedOperand{}, false
				}
				c.Scope = &irpkg.ValueScope{Parent: scope.Parent, Values: maps.Clone(scope.Values)}
				defer func() { c.Scope, c.NextSlot = scope, next }()
			}
			if _, duplicate := c.Scope.Values[out.OutName]; duplicate {
				return irpkg.TypedOperand{}, false
			}
			c.declareTypedSlot(out.OutName, out.Source, out.Position)
		}
	}
	return c.bindExpectedType(expr, expected)
}

func (c *GraphCtx) bindExpectedOperand(expr *syntax.Node, expected string) (irpkg.TypedOperand, bool) {
	return c.bindExpectedType(expr, syntax.SourceType{Text: expected, File: c.File})
}

func (c *GraphCtx) bindExpectedType(expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	if expr == nil {
		return irpkg.TypedOperand{}, false
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) == 3 &&
		expr.Children[0].Tok == "(" && expr.Children[2].Tok == ")" {
		return c.bindExpectedType(expr.Children[1], expected)
	}
	if loc := unwrapTo(expr, syntax.KindLocStrV); loc != nil {
		text, ok := c.bindOperand(findChild(loc, syntax.KindExpression))
		args, valid := c.bindExpectedOperand(findChild(loc, syntax.KindListV), "List<object>")
		if ok && text.Typ == "string" && valid && args.List != nil {
			return irpkg.TypedOperand{Typ: "LocString", LocString: &irpkg.LocStringIR{Text: text, Arguments: args}}, true
		}
		return irpkg.TypedOperand{}, false
	}
	if v := unwrapTo(expr, syntax.KindVectorV); v != nil {
		return c.bindVectorLiteral(v)
	}
	if literal := unwrapTo(expr, syntax.KindBasicLit); literal != nil {
		raw := tokTextJoined(literal)
		if typ := carrier.Table.LiteralKind(raw); typ != "" {
			if (typ == "int" || typ == "float") && expected.Text != "" && c.isBigFloatType(expected.File, expected.Text) {
				typ = "BigFloat"
			}
			return irpkg.TypedOperand{Typ: typ, Position: c.pos(tokAt(literal)), Literal: raw}, true
		}
	}
	tokens := allChan0(expr)
	if len(tokens) == 1 {
		raw := tokens[0].Tok
		pos := c.pos(tokens[0])
		if sym, ok := c.value(raw); ok {
			return irpkg.TypedOperand{Typ: sym.Typ, Source: sym.Source, Position: pos, Symbol: sym}, sym.Typ != ""
		}
		if raw == "thisEntity" {
			return irpkg.TypedOperand{Typ: "entity<Entity>", Position: pos, Entity: raw}, true
		}
		if raw == "globalEntity" {
			return irpkg.TypedOperand{Typ: "entity<Global>", Position: pos, Entity: raw}, true
		}
		if raw == "nil" {
			return irpkg.TypedOperand{Typ: "nil", IsNil: true, Position: pos}, true
		}
		if typ := carrier.Table.LiteralKind(raw); typ != "" {
			return irpkg.TypedOperand{Typ: typ, Position: pos, Literal: raw}, true
		}
		if sig, ok := c.bindEvent("", raw); ok {
			return c.eventOperand(sig.ID), true
		}
		if operand, ok := c.bindGraphRef(raw); ok {
			return operand, true
		}
		return c.bindFunctionValue("", raw, nil, expected)
	}
	if p, ok := c.bindProperty(expr); ok {
		return irpkg.TypedOperand{Typ: p.Source.Text, Source: p.Source, Property: &p}, true
	}
	if p, ok := c.bindGraphField(expr); ok {
		return irpkg.TypedOperand{Typ: p.Typ, Source: p.Source, GraphField: &p}, true
	}
	if readIR, ok := c.bindCollectionRead(expr); ok {
		return irpkg.TypedOperand{Typ: readIR.Typ, Source: readIR.Source, CollectionRead: &readIR}, true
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
	if v, ok := c.BindTypeValue(expr); ok {
		return v, true
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) == 3 && expr.Children[1].Tok == "as" {
		value, ok := c.bindOperand(expr.Children[0])
		if !ok {
			return irpkg.TypedOperand{}, false
		}
		return c.bindCast(value, syntax.TypeAt(expr.Children[2], c.File))
	}
	if len(tokens) == 3 && tokens[1].Tok == "." {
		if sig, ok := c.bindEvent(tokens[0].Tok, tokens[2].Tok); ok {
			return c.eventOperand(sig.ID), true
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
	if op, ok := c.bindTupleLiteral(expr, expected.Text); ok {
		return op, true
	}
	if op, ok := c.bindOperator(expr); ok {
		return op, true
	}
	if expr.Kind == syntax.KindExpression && len(expr.Children) >= 3 && expr.Children[1].Tok == "(" {
		if s, ok := c.callTarget(expr.Children[0]); ok {
			collectCallArgs(&s, expr.Children[1:])
			if ir, ok := c.bindCall(s); ok {
				return irpkg.TypedOperand{Typ: ir.Result.Text, Source: ir.Result, Call: &ir}, true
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
				return irpkg.TypedOperand{Typ: ir.Result.Text, Source: ir.Result, Call: &ir}, true
			}
		}
	}
	return irpkg.TypedOperand{}, false
}

func (c *GraphCtx) eventOperand(id uint64) irpkg.TypedOperand {
	if facts := c.graphFacts(); facts != nil {
		facts.Events[id] = true
	}
	return irpkg.TypedOperand{Typ: "EventID", Event: id}
}

// Assertions keep the representation of an evaluated operand. The binder
// must still replace its full type, including collection and loader.Callable shape.
