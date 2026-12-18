package compiler

import "strings"

// EditorGen binds a declared enum to either its mirrored values or its
// declaration values according to the paired symbol's ID space.
func (c *graphCtx) bindEditorEnum(expr *gnode) (typedOperand, bool) {
	e := c.alloc.editor
	if e == nil {
		return typedOperand{}, false
	}
	ts := allChan0(expr)
	if len(ts) != 3 && len(ts) != 5 {
		return typedOperand{}, false
	}
	var qualifier string
	if len(ts) == 5 {
		if ts[1].Tok != "." {
			return typedOperand{}, false
		}
		qualifier = ts[0].Tok
		ts = ts[2:]
	}
	if ts[1].Tok != "." {
		return typedOperand{}, false
	}
	owner, name := ts[0].Tok, ts[2].Tok
	if _, shadowed := c.value(owner); shadowed || c.alloc.Types[owner] != 0 {
		return typedOperand{}, false
	}
	if qualifier != "" {
		if _, shadowed := c.value(qualifier); shadowed {
			return typedOperand{}, false
		}
	}
	if !c.editorEnumVisible(qualifier, owner) {
		return typedOperand{}, false
	}
	v, ok := e.enums[owner][name]
	if !ok {
		return typedOperand{}, false
	}
	srcFile := c.file
	if e.types[owner] != 0 {
		srcFile = editorGenLibrary
	}
	out := typedOperand{
		typ: owner, enum: &v, enumBase: e.enumBases[owner],
		source: sourceType{text: owner, file: srcFile},
	}
	id := e.types[owner]
	if e.enumTypes[id] == owner {
		out.enumLocal = id
		c.recordEnum(out, recordsBareEnumType(expr, qualifier))
	}
	return out, true
}

func (c *graphCtx) editorEnumVisible(qualifier, name string) bool {
	fi := c.idx.Files[c.file]
	if fi == nil {
		return false
	}
	visible := 0
	for _, im := range fi.Imports {
		if qualifier != "" && im.Alias != qualifier {
			continue
		}
		if im.Target == editorGenLibrary && (im.Ident == "" || im.Ident == name) {
			visible++
		}
	}
	return visible == 1
}

// A cast to a generated enum of the same scalar layout is a source type
// assertion. The stock caller retains the input value and its debug site.
func (c *graphCtx) editorEnumCast(value typedOperand, target string) (string, bool) {
	e := c.alloc.editor
	if e == nil {
		return "", false
	}
	qualifier, name, qualified := strings.Cut(target, ".")
	if !qualified {
		name, qualifier = qualifier, ""
	}
	store := e.enumStorage[name]
	if store == 0 || c.alloc.Types[name] != 0 || !c.editorEnumVisible(qualifier, name) {
		return "", false
	}
	allowed := value.hasRuntimeValue() || store == scalarString && value.typ == "string" || store == scalarInt && value.typ == "int"
	return name, allowed
}

func (c *graphCtx) bindComponentView(n *gnode) (typedOperand, bool) {
	if n == nil || n.Rule != "expression" || len(n.Children) != 4 {
		return typedOperand{}, false
	}
	k := n.Children
	if k[1].Tok != "<" || k[2].Rule != "domainType" || k[3].Tok != ">" {
		return typedOperand{}, false
	}
	text := tokTextJoined(k[2])
	host, ok := c.bindOperand(k[0])
	if !ok || !host.isEntity() {
		return typedOperand{}, false
	}
	id := c.componentType(text)
	if id == 0 {
		if _, _, _, graph := c.graphImport(text, true); !graph {
			return typedOperand{}, false
		}
	}
	host.typ = "entity<" + text + ">"
	host.source = sourceType{text: host.typ, file: c.file}
	host.componentView = id
	return host, true
}

func (c *graphCtx) componentType(text string) uint64 {
	if d, local := c.visibleDecl("component", text); local {
		return c.alloc.Types[d.Name]
	}
	var id uint64
	if !strings.Contains(text, ".") && c.alloc.Types[text] == 0 {
		if c.alloc.editor != nil {
			id = c.alloc.editor.components[text]
		}
		if id == 0 && c.bs.components[text] {
			id = c.bs.TypesByName[text]
		}
	}
	return id
}

func (c *graphCtx) bindTypeValue(n *gnode) (typedOperand, bool) {
	if expr := unwrapTo(n, "typeofExpr"); expr != nil {
		if id, ok := c.literalTypeID(tokTextJoined(findChild(expr, "domainType"))); ok {
			return typedOperand{typ: "Type", typeValue: &id}, true
		}
	}
	return typedOperand{}, false
}

func (c *graphCtx) literalTypeID(typ string) (uint64, bool) {
	if id := c.componentType(typ); id != 0 {
		return id, true
	}
	if family, key, value, ok := collectionTypes(typ); ok {
		if family == "List" {
			typ = "List<" + value + ">"
		} else {
			typ = "Map<" + key + ", " + value + ">"
		}
	}
	if id, ok := c.bs.TypesByName[typ]; ok {
		return id, true
	}
	if id, ok := c.bs.EnumsByName[typ]; ok {
		return id, true
	}
	if _, ok := c.bindGraphRef(typ); ok {
		// typeof on a graph import produces the stock unresolved type
		// sentinel, rather than a component or a script registration ID.
		return retVoid, true
	}
	if e := c.alloc.editor; e != nil {
		qualifier, name, qualified := strings.Cut(typ, ".")
		if !qualified {
			name, qualifier = qualifier, ""
		}
		if id := e.types[name]; id != 0 && e.enumTypes[id] == name && c.editorEnumVisible(qualifier, name) {
			return id, true
		}
	}
	return 0, typ == "object"
}
