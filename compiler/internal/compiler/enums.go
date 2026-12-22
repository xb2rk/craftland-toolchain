package compiler

import (
	"craftland/compiler/internal/syntax"
	"strconv"
	"strings"
)

type enumValue struct {
	name      string
	integer   int64
	str       string
	isString  bool
	localType uint64
	literal   string
	carrier   string
}

func enumDecl(n *syntax.Node) Decl {
	h := findChild(n, syntax.KindDefineEnumHeader)
	d := Decl{Kind: "enum", Name: domainTypeName(findChild(h, syntax.KindDomainType))}
	for _, decorator := range findChildren(n, syntax.KindDecoratorForEnumDecl) {
		if element := findChild(decorator, syntax.KindDecoratorElementDecl); element != nil {
			d.ElementType = tokTextJoined(findChild(element, syntax.KindDomainType))
		}
		if accept := findChild(decorator, syntax.KindDecoratorAcceptDecl); accept != nil {
			for _, typ := range findChildren(accept, syntax.KindDomainType) {
				d.acceptedTypes = append(d.acceptedTypes, tokTextJoined(typ))
			}
		}
	}
	blk := findChild(h, syntax.KindEnumBlock)
	if blk == nil {
		blk = findChild(n, syntax.KindEnumBlock)
	}
	var visit func(*syntax.Node)
	visit = func(x *syntax.Node) {
		if x == nil {
			return
		}
		if x.Kind == syntax.KindEnumStmt {
			m := Member{Kind: "enum-member", Name: identOf(findChild(x, syntax.KindQualifiedIdent))}
			if lit := findChild(x, syntax.KindBasicLit); lit != nil {
				m.SigHash = hashNode(lit)
				m.InitHash = m.SigHash
				m.InitText = tokTextJoined(lit)
			}
			d.Members = append(d.Members, m)
			return
		}
		for _, ch := range x.Children {
			visit(ch)
		}
	}
	visit(blk)
	return d
}

// enumLiteralCarrier classifies one explicit enum value literal by its
// language carrier. Stock rejects an enum mixing carrier kinds.
func enumLiteralCarrier(lit string) (string, bool) {
	t := strings.TrimSpace(lit)
	if t == "" {
		return "", true
	}
	if kind := primitiveLiteralType(t); kind != "" {
		if kind == "int" {
			n, _ := parseIntegerLiteral(t)
			// OB56 can box int64 in a graph, but its enum assembly encoder
			// only accepts the narrower integer literal carrier.
			if n != int64(int32(n)) {
				return "", false
			}
		}
		return kind, true
	}
	kind, _, _ := strings.Cut(t, "{")
	if kind == "Vector2" || kind == "Vector3" {
		values, ok := parseFloatList(t)
		return kind, ok && len(values) == vectorArity(kind)
	}
	return "", false
}

// enumCarrierKind infers the common literal carrier. Empty integer members
// follow the stock auto-increment path.
func enumCarrierKind(d Decl) (string, bool) {
	kind := ""
	for _, m := range d.Members {
		t := strings.TrimSpace(m.InitText)
		if t == "" {
			continue
		}
		next, ok := enumLiteralCarrier(t)
		if !ok {
			return "", false
		}
		if kind == "" {
			kind = next
		} else if kind != next {
			return "", false
		}
	}
	if kind == "" {
		kind = "int"
	}
	return kind, true
}

func enumBaseName(d Decl) string {
	if d.ElementType != "" {
		return d.ElementType
	}
	if kind, ok := enumCarrierKind(d); ok && kind != "int" && kind != "string" {
		return kind
	}
	return ""
}

func enumValues(d Decl) ([]enumValue, uint64, bool) {
	kind, valid := enumCarrierKind(d)
	itemType := uint64(enumBaseInt)
	switch kind {
	case "bool":
		itemType = scalarBool
	case "float":
		itemType = scalarFloat
	case "Vector2":
		itemType = scalarVector2
	case "Vector3":
		itemType = scalarVector3
	case "string":
		itemType = scalarString
	case "Color":
		itemType = scalarColor
	}
	var out []enumValue
	var next int64
	for _, m := range d.Members {
		t := strings.TrimSpace(m.InitText)
		value := enumValue{name: m.Name, isString: kind == "string"}
		switch kind {
		case "string":
			if t != "" {
				v, err := strconv.Unquote(t)
				if err != nil {
					valid = false
				}
				value.str = v
			}
		case "Color":
			if t == "" {
				valid = false
			} else if v, ok := parseColorLiteral(t); !ok {
				valid = false
			} else {
				value.integer = v
			}
		case "int":
			if t != "" {
				v, ok := parseIntegerLiteral(t)
				if !ok {
					valid = false
				} else {
					next = v
				}
			}
			value.integer = next
			next++
		default:
			value.literal, value.carrier = t, kind
			valid = valid && t != ""
		}
		out = append(out, value)
	}
	return out, itemType, valid
}

// A scalar default looks up an enum value directly. An executable bare
// identifier also resolves its enum as a type in the current file.
func recordsBareEnumType(expr *syntax.Node, qualifier string) bool {
	return qualifier == "" && expr.Kind != syntax.KindIdentLiteralValue
}

func (c *graphCtx) projectEnumType(file, typ string) (storage, declared uint64) {
	name := typ[strings.LastIndex(typ, ".")+1:]
	id := c.alloc.Types[name]
	if id == 0 {
		return 0, 0
	}
	d, ok := c.visibleDeclAt(file, "enum", typ)
	if !ok {
		return 0, 0
	}
	_, base, valid := enumValues(*d)
	if !valid || (d.ElementType != "" && c.bs.TypesByName[d.ElementType] != base) {
		return 0, 0
	}
	return base, id
}

func (c *graphCtx) builtinEnumStorage(file, typ string) uint64 {
	match, ok := c.declarations().external(file, builtinDeclaration, "enum", typ, true)
	if !ok {
		return 0
	}
	if match.ElementType != "" {
		return c.bs.TypesByName[match.ElementType]
	}
	_, kind, valid := enumValues(*match)
	if valid {
		return kind
	}
	return 0
}

func (c *graphCtx) enumElement(file, typ string) string {
	return c.enumElementType(file, typ).text
}

func (c *graphCtx) enumElementType(file, typ string) sourceType {
	if d, ok := c.visibleDeclAt(file, "enum", typ); ok {
		return sourceType{text: enumBaseName(*d), file: d.file}
	}
	if e := c.alloc.editor; e != nil {
		if d, ok := c.declarations().external(file, editorDeclaration, "enum", typ, true); ok {
			if base := e.enumBases[d.Name]; base != "" {
				return sourceType{text: base, file: d.file}
			}
		}
	}
	if d, ok := c.declarations().external(file, builtinDeclaration, "enum", typ, true); ok {
		return sourceType{text: enumBaseName(*d), file: d.file}
	}
	return sourceType{}
}

func (c *graphCtx) enumAcceptsValue(file, typ string, value typedOperand) bool {
	d, ok := c.declarations().external(file, builtinDeclaration, "enum", typ, true)
	if !ok {
		return false
	}
	file = value.source.file
	if file == "" {
		file = c.file
	}
	actual := c.enumElementType(file, value.typ)
	if actual.text == "" {
		actual = sourceType{text: value.typ, file: file}
	}
	for _, accepted := range d.acceptedTypes {
		if c.declarationAssignable(sourceType{text: accepted, file: d.file}, actual) {
			return true
		}
	}
	return false
}

func (c *graphCtx) enumScalar(file, typ string) string {
	id, _ := c.projectEnumType(file, typ)
	if e := c.alloc.editor; id == 0 && e != nil {
		id = e.enumStorage[typ]
	}
	if id == 0 {
		id = c.builtinEnumStorage(file, typ)
	}
	switch id {
	case scalarInt:
		return "int"
	case scalarString:
		return "string"
	}
	return ""
}

func (c *graphCtx) bindEnum(expr *syntax.Node, qualifier, typeName, item string) (typedOperand, bool) {
	if qualifier != "" {
		typeName = qualifier + "." + typeName
	}
	head, _, _ := strings.Cut(typeName, ".")
	if _, shadowed := c.value(head); shadowed {
		return typedOperand{}, false
	}
	d, ok := c.visibleDecl("enum", typeName)
	if !ok {
		match, visible := c.declarations().external(c.file, builtinDeclaration, "enum", typeName, false)
		if !visible {
			return typedOperand{}, false
		}
		d = match
	}
	items, _, valid := enumValues(*d)
	if !valid {
		return typedOperand{}, false
	}
	var value *enumValue
	for i, v := range items {
		if v.name == item {
			if value != nil {
				return typedOperand{}, false
			}
			value = &items[i]
		}
	}
	if value == nil {
		return typedOperand{}, false
	}
	srcFile := d.file
	if srcFile == "" {
		srcFile = c.file
	}
	out := typedOperand{
		typ: d.Name, enum: value, enumBase: enumBaseName(*d),
		enumLocal: c.alloc.Types[d.Name], source: sourceType{text: d.Name, file: srcFile},
	}
	if d.ElementType != "" && out.enumLocal == 0 {
		out.elementEnum = c.bs.EnumsByFile[d.file][d.Name]
		if c.alloc.editor != nil && out.elementEnum != 0 {
			witness, ok := c.alloc.elements[d.Name+"."+item]
			if !ok {
				return typedOperand{}, false
			}
			out.enum = &witness
		}
	}
	c.recordEnum(out, recordsBareEnumType(expr, qualifier))
	return out, true
}
