package compiler

import (
	"encoding/json"
	"maps"
	"strings"

	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

// EditorGen binds a declared enum to either its mirrored values or its
// declaration values according to the paired symbol's ID space.
func (c *graphCtx) bindEditorEnum(expr *syntax.Node) (typedOperand, bool) {
	e := c.editor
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
	module, values := c.editorEnumValues(qualifier, owner)
	if values == nil {
		return typedOperand{}, false
	}
	v, ok := values[name]
	if !ok {
		return typedOperand{}, false
	}
	out := typedOperand{
		typ: owner, enum: &v, enumBase: e.enumBases[owner],
		source: syntax.SourceType{Text: owner, File: module},
	}
	id := e.types[owner]
	if e.enumTypes[id] == owner {
		out.enumLocal = id
		c.recordEnum(out, recordsBareEnumType(expr, qualifier))
	}
	return out, true
}

func (c *graphCtx) editorEnumValues(qualifier, name string) (string, map[string]alloc.EnumValue) {
	r := c.declarations()
	from := r.sourceModule(c.file)
	var module string
	var values map[string]alloc.EnumValue
	for _, entry := range r.entries[declarationKey{"enum", name}] {
		if entry.module.origin != editorDeclaration || !r.visible(from, entry.module, qualifier, name) {
			continue
		}
		items := c.editor.enums[editorSymbolSite(entry.module.path, name)]
		if items == nil {
			continue
		}
		if values != nil && !maps.Equal(values, items) {
			return "", nil
		}
		module, values = entry.module.path, items
	}
	return module, values
}

// A cast to a generated enum of the same scalar layout is a source type
// assertion. The stock caller retains the input value and its debug site.
func (c *graphCtx) editorEnumCast(value typedOperand, target string) (string, bool) {
	e := c.editor
	if e == nil {
		return "", false
	}
	qualifier, name, qualified := strings.Cut(target, ".")
	if !qualified {
		name, qualifier = qualifier, ""
	}
	store := e.enumStorage[name]
	if store == 0 || c.alloc.Types[name] != 0 {
		return "", false
	}
	if _, values := c.editorEnumValues(qualifier, name); values == nil {
		return "", false
	}
	allowed := value.hasRuntimeValue() || store == scalarString && value.typ == "string" || store == scalarInt && value.typ == "int"
	return name, allowed
}

func (c *graphCtx) bindComponentView(n *syntax.Node) (typedOperand, bool) {
	if n == nil || n.Kind != syntax.KindExpression || len(n.Children) != 4 {
		return typedOperand{}, false
	}
	k := n.Children
	if k[1].Tok != "<" || k[2].Kind != syntax.KindDomainType || k[3].Tok != ">" {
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
	host.source = syntax.SourceType{Text: host.typ, File: c.file}
	host.componentView = id
	return host, true
}

func (c *graphCtx) componentType(text string) uint64 {
	if d, local := c.visibleDecl("component", text); local {
		return c.alloc.Types[d.Name]
	}
	qualifier, name := qualifiedDeclaration(text)
	var id uint64
	if c.alloc.Types[name] == 0 {
		if c.editor != nil {
			r := c.declarations()
			if qualifier == "" || r.visible(r.sourceModule(c.file), declarationModule{editorDeclaration, editorGenLibrary}, qualifier, name) {
				id = c.editor.components[name]
			}
		}
		if id == 0 {
			if d, ok := c.declarations().external(c.file, builtinDeclaration, "component", text, true); ok {
				id = c.bs.ComponentMirror[d.File][name].ID
			}
			if id == 0 && qualifier == "" && c.bs.Components[name] {
				id = c.bs.TypesByName[name]
			}
		}
	}
	return id
}

func (c *graphCtx) bindTypeValue(n *syntax.Node) (typedOperand, bool) {
	if expr := unwrapTo(n, syntax.KindTypeofExpr); expr != nil {
		typ := syntax.TypeAt(findChild(expr, syntax.KindDomainType), c.file)
		value := c.resolveTypeLiteral(typ)
		return typedOperand{typ: "Type", typeValue: &value}, true
	}
	return typedOperand{}, false
}

// A type literal can refer to a registered type or to a structural type
// that the symbol pass must intern before graph serialization.
type typeLiteral struct {
	id        uint64
	kind, key string
	spelling  string
	parts     []typeLiteral
	component uint64
}

func (c *graphCtx) resolveTypeLiteral(typ syntax.SourceType) typeLiteral {
	if family, key, value, ok := typ.Collection(); ok {
		parts := []typeLiteral{c.boundTypeArgument(value)}
		if family == "Map" {
			parts = append([]typeLiteral{c.boundTypeArgument(key)}, parts...)
		}
		var names []string
		allObjects := true
		for _, part := range parts {
			names = append(names, part.spelling)
			allObjects = allObjects && part.id == scalarObject && part.kind == ""
		}
		spelling := family + "<" + strings.Join(names, ",") + ">"
		if allObjects {
			return typeLiteral{id: assemblyGenericFamily[family], spelling: spelling}
		}
		sig, _ := json.Marshal(names)
		return typeLiteral{kind: family, key: family + string(sig), spelling: spelling, parts: parts}
	}
	if owner := componentName(typ.Text); owner != "" {
		class, component := c.entityReturnBinding(typ, c.editor)
		if class == "" {
			class = "runtime:entity:unresolved:" + owner
		}
		return typeLiteral{kind: "entity", key: class, component: component, spelling: "entity<" + c.typeLiteralSpelling(typ.File, owner) + ">"}
	}
	if id, ok := c.namedTypeID(typ.File, typ.Text); ok {
		return typeLiteral{id: id, spelling: c.typeLiteralSpelling(typ.File, typ.Text)}
	}
	return typeLiteral{id: retVoid, spelling: typ.Text}
}

func (c *graphCtx) boundTypeArgument(typ syntax.SourceType) typeLiteral {
	value := c.resolveTypeLiteral(typ)
	if value.id == retVoid {
		// Stock interns distinct unresolved arguments inside a structural
		// type. The same spelling by itself produces the unresolved sentinel.
		value.id = 0
		value.kind = "unresolved"
		value.key = "unresolved:" + value.spelling
	}
	return value
}

// A qualified and bare name share a structural key when they resolve to
// the same declaration at this site.
func (c *graphCtx) typeLiteralSpelling(file, text string) string {
	if qualifier, name := qualifiedDeclaration(text); qualifier != "" {
		if qualifiedID, ok := c.namedTypeID(file, text); ok {
			if bareID, ok := c.namedTypeID(file, name); ok && bareID == qualifiedID {
				return name
			}
		}
	}
	return text
}

func (c *graphCtx) typeLiteralID(value typeLiteral) uint64 {
	if value.kind == "" {
		return value.id
	}
	var parts []uint64
	for _, part := range value.parts {
		parts = append(parts, c.typeLiteralID(part))
	}
	return c.internType(value.key, value.kind, parts)
}

func (c *graphCtx) lowerTypeLiteral(value typeLiteral) *wire.Msg {
	id := c.typeLiteralID(value)
	if c.facts != nil {
		value.recordTypeLiteralComponents(c.facts)
	}
	operand := boxedTypeOrInt64(id)
	if c.typeOperands != nil && id > c.alloc.SeedEff && id <= alloc.StableMaxID && !c.alloc.IsReserved(id) {
		c.typeOperands[operand] = id
	}
	return operand
}

func (value typeLiteral) recordTypeLiteralComponents(facts *alloc.Facts) {
	if value.component != 0 {
		facts.Components[value.component] = true
	}
	for _, part := range value.parts {
		part.recordTypeLiteralComponents(facts)
	}
}

// Resolve names using the declaration site. Builtin ABI-only scalar and
// generic spellings still come from the pinned symbol mirror.
func (c *graphCtx) namedTypeID(file, typ string) (uint64, bool) {
	qualifier, name := qualifiedDeclaration(typ)
	for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component", "funcpoint"} {
		if d, ok := c.visibleDeclAt(file, kind, typ); ok {
			id := c.alloc.Types[d.Name]
			return id, id != 0
		}
	}
	if e := c.editor; e != nil {
		r := c.declarations()
		for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component"} {
			if d, ok := r.external(file, editorDeclaration, kind, typ, qualifier == "" && kind == "component"); ok {
				if id := e.types[d.Name]; id != 0 {
					return id, true
				}
			}
		}
	}
	r := c.declarations()
	if d, ok := r.external(file, builtinDeclaration, "enum", typ, true); ok {
		if id := c.bs.EnumsByFile[d.File][name]; id != 0 {
			return id, true
		}
	}
	if qualifier == "" {
		if id, ok := c.bs.TypesByName[name]; ok {
			return id, true
		}
		if id := c.bs.EnumsByName[name]; id != 0 {
			return id, true
		}
		return 0, name == "object"
	}
	if d, ok := r.external(file, builtinDeclaration, "component", typ, false); ok {
		id := c.bs.ComponentMirror[d.File][name].ID
		return id, id != 0
	}
	for _, kind := range [...]string{"type", "alias"} {
		if d, ok := r.external(file, builtinDeclaration, kind, typ, false); ok {
			if id, ok := c.bs.TypesByName[d.Name]; ok {
				return id, true
			}
		}
	}
	return 0, false
}
