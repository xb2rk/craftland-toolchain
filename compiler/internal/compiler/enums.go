package compiler

import (
	"strconv"
	"strings"
)

type enumValue struct {
	name      string
	integer   int64
	str       string
	isString  bool
	localType uint64
}

func enumDecl(n *gnode) Decl {
	h := findChild(n, "defineEnumHeader")
	d := Decl{Kind: "enum", Name: domainTypeName(findChild(h, "domainType"))}
	for _, decorator := range findChildren(n, "decoratorForEnumDecl") {
		if element := findChild(decorator, "decoratorElementDecl"); element != nil {
			d.ElementType = tokTextJoined(findChild(element, "domainType"))
		}
		if accept := findChild(decorator, "decoratorAcceptDecl"); accept != nil {
			for _, typ := range findChildren(accept, "domainType") {
				d.acceptedTypes = append(d.acceptedTypes, tokTextJoined(typ))
			}
		}
	}
	blk := findChild(h, "enumBlock")
	if blk == nil {
		blk = findChild(n, "enumBlock")
	}
	var visit func(*gnode)
	visit = func(x *gnode) {
		if x == nil {
			return
		}
		if x.Rule == "enumStmt" {
			m := Member{Kind: "enum-member", Name: identOf(findChild(x, "qualifiedIdent"))}
			if lit := findChild(x, "basicLit"); lit != nil {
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
	if strings.HasPrefix(t, "\"") || strings.HasPrefix(t, "`") {
		return "string", true
	}
	if strings.HasPrefix(t, "#") {
		if _, ok := parseColorLiteral(t); !ok {
			return "", false
		}
		return "Color", true
	}
	if _, err := strconv.ParseInt(t, 0, 64); err != nil {
		return "", false
	}
	return "int", true
}

// enumCarrierKind infers the storage carrier from explicit member literals:
// strings -> string, color literals -> Color, otherwise int.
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
	if kind, ok := enumCarrierKind(d); ok && kind == "Color" {
		return "Color"
	}
	return ""
}

func enumValues(d Decl) ([]enumValue, uint64, bool) {
	kind, valid := enumCarrierKind(d)
	itemType := uint64(enumBaseInt)
	switch kind {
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
		default:
			if t != "" {
				v, err := strconv.ParseInt(t, 0, 64)
				if err != nil {
					valid = false
				} else {
					next = v
				}
			}
			value.integer = next
			next++
		}
		out = append(out, value)
	}
	return out, itemType, valid
}

type builtinEnum struct {
	file string
	decl Decl
}

func (bs *builtinSymbol) builtinEnum(fi *FileIndex, typeName string) (builtinEnum, bool) {
	qualifier, name, qualified := strings.Cut(typeName, ".")
	if !qualified {
		name = qualifier
	}
	matches := bs.enumDecls[name]
	if len(matches) != 1 {
		return builtinEnum{}, false
	}
	if !qualified {
		return matches[0], true
	}
	if fi == nil {
		return builtinEnum{}, false
	}
	visible := 0
	for _, im := range fi.Imports {
		if im.Alias == qualifier && im.Target == matches[0].file && (im.Ident == "" || im.Ident == name) {
			visible++
		}
	}
	return matches[0], visible == 1
}

// A scalar default looks up an enum value directly. An executable bare
// identifier also resolves its enum as a type in the current file.
func recordsBareEnumType(expr *gnode, qualifier string) bool {
	return qualifier == "" && expr.Rule != "identLiteralValue"
}

func (c *graphCtx) projectEnumType(file, typ string) (storage, declared uint64) {
	name := typ[strings.LastIndex(typ, ".")+1:]
	id := c.alloc.Types[name]
	if id == 0 {
		return 0, 0
	}
	d, ok := c.visibleDeclAt(file, "enum", typ)
	if !ok || d.ElementType != "" {
		return 0, 0
	}
	_, base, valid := enumValues(*d)
	if !valid {
		return 0, 0
	}
	switch base {
	case scalarInt, scalarString, scalarColor:
		return base, id
	}
	return 0, 0
}

func (c *graphCtx) builtinEnumStorage(file, typ string) uint64 {
	match, ok := c.bs.builtinEnum(c.idx.Files[file], typ)
	if !ok {
		return 0
	}
	if match.decl.ElementType != "" {
		return c.bs.TypesByName[match.decl.ElementType]
	}
	_, kind, valid := enumValues(match.decl)
	if valid && kind == enumBaseInt {
		return scalarInt
	}
	if valid && kind == scalarString {
		return scalarString
	}
	return 0
}

func (c *graphCtx) enumElement(file, typ string) string {
	if d, ok := c.visibleDeclAt(file, "enum", typ); ok {
		return enumBaseName(*d)
	}
	if e := c.alloc.editor; e != nil && e.enumBases[typ] != "" {
		return e.enumBases[typ]
	}
	if d, ok := c.bs.builtinEnum(c.idx.Files[file], typ); ok {
		return enumBaseName(d.decl)
	}
	return ""
}

func (c *graphCtx) enumAcceptsValue(file, typ string, value typedOperand) bool {
	d, ok := c.bs.builtinEnum(c.idx.Files[file], typ)
	if !ok {
		return false
	}
	actual := c.enumElement(value.source.file, value.typ)
	if actual == "" {
		actual = value.typ
	}
	for _, accepted := range d.decl.acceptedTypes {
		if accepted == actual || c.nominalAssignable(value.source.file, accepted, actual) {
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

func (c *graphCtx) bindEnum(expr *gnode, qualifier, typeName, item string) (typedOperand, bool) {
	if qualifier != "" {
		typeName = qualifier + "." + typeName
	}
	head, _, _ := strings.Cut(typeName, ".")
	if _, shadowed := c.value(head); shadowed {
		return typedOperand{}, false
	}
	d, ok := c.visibleDecl("enum", typeName)
	if !ok {
		match, visible := c.bs.builtinEnum(c.idx.Files[c.file], typeName)
		if !visible {
			return typedOperand{}, false
		}
		d = &match.decl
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
	if d.ElementType != "" {
		out.elementEnum = out.enumLocal
		if out.elementEnum == 0 {
			out.elementEnum = c.bs.EnumsByName[d.Name]
		}
		if c.alloc.editor != nil && out.enumLocal == 0 && out.elementEnum != 0 {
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
