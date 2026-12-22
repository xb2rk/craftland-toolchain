package compiler

import "craftland/compiler/internal/syntax"

import "strconv"

func (c *graphCtx) tupleDeclaration(typ string) (*syntax.Decl, bool) {
	return c.tupleDeclarationAt(c.file, typ)
}

func (c *graphCtx) tupleDeclarationAt(file, typ string) (*syntax.Decl, bool) {
	if typ == "" || typ == "object" || isEntity(typ) || c.bs.TypesByName[typ] != 0 || c.bs.EnumsByName[typ] != 0 {
		return nil, false
	}
	if _, _, _, collection := syntax.CollectionTypes(typ); collection {
		return nil, false
	}
	return c.visibleDeclAt(file, "tuple", typ)
}

// Tuple fields use their ordered declaration slot in the List ABI. The
// tuple shape still supplies the source type for chaining and assignment.
func (c *graphCtx) bindTupleField(n *syntax.Node) (collectionReadIR, bool) {
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return collectionReadIR{}, false
	}
	file := base.source.File
	if file == "" {
		file = c.file
	}
	d, ok := c.tupleDeclarationAt(file, base.typ)
	if !ok {
		return collectionReadIR{}, false
	}
	name := identOf(n.Children[2])
	ir := collectionReadIR{family: "List", base: base, position: c.pos(n.Children[1])}
	slot := 0
	for _, m := range d.Members {
		if m.Kind != "tuple-field" {
			continue
		}
		if m.Name == name {
			if ir.typ != "" || m.TypeText == "" {
				return collectionReadIR{}, false
			}
			ir.typ = m.TypeText
			ir.source = syntax.TypeAt(m.TypeNode, d.File)
			ir.key = typedOperand{typ: "int", literal: strconv.Itoa(slot)}
		}
		slot++
	}
	return ir, ir.typ != ""
}

func (c *graphCtx) bindTupleLiteral(expr *syntax.Node, expected string) (typedOperand, bool) {
	n := unwrapTo(expr, syntax.KindTupleV)
	if n == nil {
		return typedOperand{}, false
	}
	typ := tokTextJoined(findChild(n, syntax.KindTupleLiteralType))
	if typ == "" {
		typ = expected
	}
	d, ok := c.tupleDeclaration(typ)
	if !ok {
		return typedOperand{}, false
	}
	overrides := map[string]*syntax.Node{}
	for _, field := range findChildren(findChild(n, syntax.KindTupleNamedFieldList), syntax.KindTupleNamedField) {
		name := identOf(findChild(field, syntax.KindQualifiedIdent))
		value := findChild(field, syntax.KindExpression)
		if name == "" || value == nil || overrides[name] != nil {
			return typedOperand{}, false
		}
		overrides[name] = value
	}
	out := typedOperand{typ: typ, source: syntax.SourceType{Text: typ, File: c.file}, list: []typedOperand{}}
	for _, field := range d.Members {
		if field.Kind != "tuple-field" {
			continue
		}
		value := typedOperand{typ: field.TypeText, source: syntax.SourceType{Text: field.TypeText, File: d.File}, defaultValue: true}
		fieldType := syntax.TypeAt(field.TypeNode, d.File)
		if fieldType.Text == "" {
			fieldType.Text = field.TypeText
		}
		if source := overrides[field.Name]; source != nil {
			value, ok = c.bindTypedValue(source, fieldType)
			if !ok {
				return typedOperand{}, false
			}
			delete(overrides, field.Name)
		} else if field.InitNode != nil {
			value, ok = c.bindTupleDefault(d, field.InitNode, fieldType)
			if !ok {
				return typedOperand{}, false
			}
		}
		out.list = append(out.list, value)
	}
	return out, len(overrides) == 0
}

func (c *graphCtx) bindTupleDefault(d *syntax.Decl, expr *syntax.Node, expected syntax.SourceType) (typedOperand, bool) {
	if c.tupleDefaults[d] {
		return typedOperand{}, false
	}
	if c.tupleDefaults == nil {
		c.tupleDefaults = map[*syntax.Decl]bool{}
	}
	c.tupleDefaults[d] = true
	defer delete(c.tupleDefaults, d)
	declaration := *c
	declaration.file, declaration.display = d.File, displayPath(d.File)
	declaration.scope, declaration.owner = nil, ""
	return declaration.bindTypedValue(expr, expected)
}
