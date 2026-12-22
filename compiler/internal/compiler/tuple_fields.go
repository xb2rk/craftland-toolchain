package compiler

import irpkg "craftland/compiler/internal/ir"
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
func (c *graphCtx) bindTupleField(n *syntax.Node) (irpkg.CollectionReadIR, bool) {
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return irpkg.CollectionReadIR{}, false
	}
	file := base.Source.File
	if file == "" {
		file = c.file
	}
	d, ok := c.tupleDeclarationAt(file, base.Typ)
	if !ok {
		return irpkg.CollectionReadIR{}, false
	}
	name := identOf(n.Children[2])
	ir := irpkg.CollectionReadIR{Family: "List", Base: base, Position: c.pos(n.Children[1])}
	slot := 0
	for _, m := range d.Members {
		if m.Kind != "tuple-field" {
			continue
		}
		if m.Name == name {
			if ir.Typ != "" || m.TypeText == "" {
				return irpkg.CollectionReadIR{}, false
			}
			ir.Typ = m.TypeText
			ir.Source = syntax.TypeAt(m.TypeNode, d.File)
			ir.Key = irpkg.TypedOperand{Typ: "int", Literal: strconv.Itoa(slot)}
		}
		slot++
	}
	return ir, ir.Typ != ""
}

func (c *graphCtx) bindTupleLiteral(expr *syntax.Node, expected string) (irpkg.TypedOperand, bool) {
	n := unwrapTo(expr, syntax.KindTupleV)
	if n == nil {
		return irpkg.TypedOperand{}, false
	}
	typ := tokTextJoined(findChild(n, syntax.KindTupleLiteralType))
	if typ == "" {
		typ = expected
	}
	d, ok := c.tupleDeclaration(typ)
	if !ok {
		return irpkg.TypedOperand{}, false
	}
	overrides := map[string]*syntax.Node{}
	for _, field := range findChildren(findChild(n, syntax.KindTupleNamedFieldList), syntax.KindTupleNamedField) {
		name := identOf(findChild(field, syntax.KindQualifiedIdent))
		value := findChild(field, syntax.KindExpression)
		if name == "" || value == nil || overrides[name] != nil {
			return irpkg.TypedOperand{}, false
		}
		overrides[name] = value
	}
	out := irpkg.TypedOperand{Typ: typ, Source: syntax.SourceType{Text: typ, File: c.file}, List: []irpkg.TypedOperand{}}
	for _, field := range d.Members {
		if field.Kind != "tuple-field" {
			continue
		}
		value := irpkg.TypedOperand{Typ: field.TypeText, Source: syntax.SourceType{Text: field.TypeText, File: d.File}, DefaultValue: true}
		fieldType := syntax.TypeAt(field.TypeNode, d.File)
		if fieldType.Text == "" {
			fieldType.Text = field.TypeText
		}
		if source := overrides[field.Name]; source != nil {
			value, ok = c.bindTypedValue(source, fieldType)
			if !ok {
				return irpkg.TypedOperand{}, false
			}
			delete(overrides, field.Name)
		} else if field.InitNode != nil {
			value, ok = c.bindTupleDefault(d, field.InitNode, fieldType)
			if !ok {
				return irpkg.TypedOperand{}, false
			}
		}
		out.List = append(out.List, value)
	}
	return out, len(overrides) == 0
}

func (c *graphCtx) bindTupleDefault(d *syntax.Decl, expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	if c.tupleDefaults[d] {
		return irpkg.TypedOperand{}, false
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
