package bind

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
	"strings"
)

// A scalar default looks up an enum value directly. An executable bare
// identifier also resolves its enum as a type in the current file.
func recordsBareEnumType(expr *syntax.Node, qualifier string) bool {
	return qualifier == "" && expr.Kind != syntax.KindIdentLiteralValue
}

func (c *GraphCtx) projectEnumType(file, typ string) (storage, declared uint64) {
	name := typ[strings.LastIndex(typ, ".")+1:]
	id := c.Alloc.Types[name]
	if id == 0 {
		return 0, 0
	}
	d, ok := c.visibleDeclAt(file, "enum", typ)
	if !ok {
		return 0, 0
	}
	_, base, valid := carrier.DecodeEnumValues(*d)
	if !valid || (d.ElementType != "" && c.BS.TypesByName[d.ElementType] != base) {
		return 0, 0
	}
	return base, id
}

func (c *GraphCtx) builtinEnumStorage(file, typ string) uint64 {
	match, ok := c.Declarations().External(file, BuiltinDeclaration, "enum", typ, true)
	if !ok {
		return 0
	}
	if match.ElementType != "" {
		return c.BS.TypesByName[match.ElementType]
	}
	_, kind, valid := carrier.DecodeEnumValues(*match)
	if valid {
		return kind
	}
	return 0
}

func (c *GraphCtx) enumElement(file, typ string) string {
	return c.enumElementType(file, typ).Text
}

func (c *GraphCtx) enumElementType(file, typ string) syntax.SourceType {
	if d, ok := c.visibleDeclAt(file, "enum", typ); ok {
		return syntax.SourceType{Text: carrier.EnumBaseName(*d), File: d.File}
	}
	if e := c.Editor; e != nil {
		if d, ok := c.Declarations().External(file, EditorDeclaration, "enum", typ, true); ok {
			if base := e.EnumBases[d.Name]; base != "" {
				return syntax.SourceType{Text: base, File: d.File}
			}
		}
	}
	if d, ok := c.Declarations().External(file, BuiltinDeclaration, "enum", typ, true); ok {
		return syntax.SourceType{Text: carrier.EnumBaseName(*d), File: d.File}
	}
	return syntax.SourceType{}
}

func (c *GraphCtx) enumAcceptsValue(file, typ string, value irpkg.TypedOperand) bool {
	d, ok := c.Declarations().External(file, BuiltinDeclaration, "enum", typ, true)
	if !ok {
		return false
	}
	file = value.Source.File
	if file == "" {
		file = c.File
	}
	actual := c.enumElementType(file, value.Typ)
	if actual.Text == "" {
		actual = syntax.SourceType{Text: value.Typ, File: file}
	}
	for _, accepted := range d.AcceptedTypes {
		if c.declarationAssignable(syntax.SourceType{Text: accepted, File: d.File}, actual) {
			return true
		}
	}
	return false
}

func (c *GraphCtx) enumScalar(file, typ string) string {
	id, _ := c.projectEnumType(file, typ)
	if e := c.Editor; id == 0 && e != nil {
		id = e.EnumStorage[typ]
	}
	if id == 0 {
		id = c.builtinEnumStorage(file, typ)
	}
	switch id {
	case carrier.PinInt:
		return "int"
	case carrier.PinString:
		return "string"
	}
	return ""
}

func (c *GraphCtx) bindEnum(expr *syntax.Node, qualifier, typeName, item string) (irpkg.TypedOperand, bool) {
	if qualifier != "" {
		typeName = qualifier + "." + typeName
	}
	head, _, _ := strings.Cut(typeName, ".")
	if _, shadowed := c.value(head); shadowed {
		return irpkg.TypedOperand{}, false
	}
	d, ok := c.visibleDecl("enum", typeName)
	if !ok {
		match, visible := c.Declarations().External(c.File, BuiltinDeclaration, "enum", typeName, false)
		if !visible {
			return irpkg.TypedOperand{}, false
		}
		d = match
	}
	items, _, valid := carrier.DecodeEnumValues(*d)
	if !valid {
		return irpkg.TypedOperand{}, false
	}
	var value *alloc.EnumValue
	for i, v := range items {
		if v.Name == item {
			if value != nil {
				return irpkg.TypedOperand{}, false
			}
			value = &items[i]
		}
	}
	if value == nil {
		return irpkg.TypedOperand{}, false
	}
	srcFile := d.File
	if srcFile == "" {
		srcFile = c.File
	}
	out := irpkg.TypedOperand{
		Typ: d.Name, Enum: value, EnumBase: carrier.EnumBaseName(*d),
		EnumLocal: c.Alloc.Types[d.Name], Source: syntax.SourceType{Text: d.Name, File: srcFile},
	}
	if d.ElementType != "" && out.EnumLocal == 0 {
		out.ElementEnum = c.BS.EnumsByFile[d.File][d.Name]
		if c.Editor != nil && out.ElementEnum != 0 {
			witness, ok := c.Alloc.ElementWitness(d.Name + "." + item)
			if !ok {
				return irpkg.TypedOperand{}, false
			}
			out.Enum = &witness
		}
	}
	c.recordEnum(out, recordsBareEnumType(expr, qualifier))
	return out, true
}
