package compiler

import (
	"encoding/json"
	"maps"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// EditorGen binds a declared enum to either its mirrored values or its
// declaration values according to the paired symbol's ID space.
func (c *graphCtx) bindEditorEnum(expr *syntax.Node) (irpkg.TypedOperand, bool) {
	e := c.editor
	if e == nil {
		return irpkg.TypedOperand{}, false
	}
	ts := allChan0(expr)
	if len(ts) != 3 && len(ts) != 5 {
		return irpkg.TypedOperand{}, false
	}
	var qualifier string
	if len(ts) == 5 {
		if ts[1].Tok != "." {
			return irpkg.TypedOperand{}, false
		}
		qualifier = ts[0].Tok
		ts = ts[2:]
	}
	if ts[1].Tok != "." {
		return irpkg.TypedOperand{}, false
	}
	owner, name := ts[0].Tok, ts[2].Tok
	if _, shadowed := c.value(owner); shadowed || c.alloc.Types[owner] != 0 {
		return irpkg.TypedOperand{}, false
	}
	if qualifier != "" {
		if _, shadowed := c.value(qualifier); shadowed {
			return irpkg.TypedOperand{}, false
		}
	}
	module, values := c.editorEnumValues(qualifier, owner)
	if values == nil {
		return irpkg.TypedOperand{}, false
	}
	v, ok := values[name]
	if !ok {
		return irpkg.TypedOperand{}, false
	}
	out := irpkg.TypedOperand{
		Typ: owner, Enum: &v, EnumBase: e.EnumBases[owner],
		Source: syntax.SourceType{Text: owner, File: module},
	}
	id := e.Types[owner]
	if e.EnumTypes[id] == owner {
		out.EnumLocal = id
		c.recordEnum(out, recordsBareEnumType(expr, qualifier))
	}
	return out, true
}

func (c *graphCtx) editorEnumValues(qualifier, name string) (string, map[string]alloc.EnumValue) {
	r := c.declarations()
	from := r.SourceModule(c.file)
	var module string
	var values map[string]alloc.EnumValue
	for _, entry := range r.EntriesFor("enum", name) {
		if entry.Module.Origin != bind.EditorDeclaration || !r.Visible(from, entry.Module, qualifier, name) {
			continue
		}
		items := c.editor.Enums[loader.SymbolSite(entry.Module.Path, name)]
		if items == nil {
			continue
		}
		if values != nil && !maps.Equal(values, items) {
			return "", nil
		}
		module, values = entry.Module.Path, items
	}
	return module, values
}

// A cast to a generated enum of the same scalar layout is a source type
// assertion. The stock caller retains the input value and its debug site.
func (c *graphCtx) editorEnumCast(value irpkg.TypedOperand, target string) (string, bool) {
	e := c.editor
	if e == nil {
		return "", false
	}
	qualifier, name, qualified := strings.Cut(target, ".")
	if !qualified {
		name, qualifier = qualifier, ""
	}
	store := e.EnumStorage[name]
	if store == 0 || c.alloc.Types[name] != 0 {
		return "", false
	}
	if _, values := c.editorEnumValues(qualifier, name); values == nil {
		return "", false
	}
	allowed := value.HasRuntimeValue() || store == scalarString && value.Typ == "string" || store == scalarInt && value.Typ == "int"
	return name, allowed
}

func (c *graphCtx) bindComponentView(n *syntax.Node) (irpkg.TypedOperand, bool) {
	if n == nil || n.Kind != syntax.KindExpression || len(n.Children) != 4 {
		return irpkg.TypedOperand{}, false
	}
	k := n.Children
	if k[1].Tok != "<" || k[2].Kind != syntax.KindDomainType || k[3].Tok != ">" {
		return irpkg.TypedOperand{}, false
	}
	text := tokTextJoined(k[2])
	host, ok := c.bindOperand(k[0])
	if !ok || !host.IsEntity() {
		return irpkg.TypedOperand{}, false
	}
	id := c.componentType(text)
	if id == 0 {
		if _, _, _, graph := c.graphImport(text, true); !graph {
			return irpkg.TypedOperand{}, false
		}
	}
	host.Typ = "entity<" + text + ">"
	host.Source = syntax.SourceType{Text: host.Typ, File: c.file}
	host.ComponentView = id
	return host, true
}

func (c *graphCtx) componentType(text string) uint64 {
	if d, local := c.visibleDecl("component", text); local {
		return c.alloc.Types[d.Name]
	}
	qualifier, name := bind.QualifiedDeclaration(text)
	var id uint64
	if c.alloc.Types[name] == 0 {
		if c.editor != nil {
			r := c.declarations()
			if qualifier == "" || r.Visible(r.SourceModule(c.file), bind.DeclarationModule{Origin: bind.EditorDeclaration, Path: loader.EditorGenLibrary}, qualifier, name) {
				id = c.editor.Components[name]
			}
		}
		if id == 0 {
			if d, ok := c.declarations().External(c.file, bind.BuiltinDeclaration, "component", text, true); ok {
				id = c.bs.ComponentMirror[d.File][name].ID
			}
			if id == 0 && qualifier == "" && c.bs.Components[name] {
				id = c.bs.TypesByName[name]
			}
		}
	}
	return id
}

func (c *graphCtx) bindTypeValue(n *syntax.Node) (irpkg.TypedOperand, bool) {
	if expr := unwrapTo(n, syntax.KindTypeofExpr); expr != nil {
		typ := syntax.TypeAt(findChild(expr, syntax.KindDomainType), c.file)
		value := c.resolveTypeLiteral(typ)
		return irpkg.TypedOperand{Typ: "Type", TypeValue: &value}, true
	}
	return irpkg.TypedOperand{}, false
}

// A type literal can refer to a registered type or to a structural type
// that the symbol pass must intern before graph serialization.
func (c *graphCtx) resolveTypeLiteral(typ syntax.SourceType) irpkg.TypeLiteral {
	if family, key, value, ok := typ.Collection(); ok {
		parts := []irpkg.TypeLiteral{c.boundTypeArgument(value)}
		if family == "Map" {
			parts = append([]irpkg.TypeLiteral{c.boundTypeArgument(key)}, parts...)
		}
		var names []string
		allObjects := true
		for _, part := range parts {
			names = append(names, part.Spelling)
			allObjects = allObjects && part.ID == scalarObject && part.Kind == ""
		}
		spelling := family + "<" + strings.Join(names, ",") + ">"
		if allObjects {
			return irpkg.TypeLiteral{ID: assemblyGenericFamily[family], Spelling: spelling}
		}
		sig, _ := json.Marshal(names)
		return irpkg.TypeLiteral{Kind: family, Key: family + string(sig), Spelling: spelling, Parts: parts}
	}
	if owner := componentName(typ.Text); owner != "" {
		class, component := c.entityReturnBinding(typ, c.editor)
		if class == "" {
			class = "runtime:entity:unresolved:" + owner
		}
		return irpkg.TypeLiteral{Kind: "entity", Key: class, Component: component, Spelling: "entity<" + c.typeLiteralSpelling(typ.File, owner) + ">"}
	}
	if id, ok := c.namedTypeID(typ.File, typ.Text); ok {
		return irpkg.TypeLiteral{ID: id, Spelling: c.typeLiteralSpelling(typ.File, typ.Text)}
	}
	return irpkg.TypeLiteral{ID: retVoid, Spelling: typ.Text}
}

func (c *graphCtx) boundTypeArgument(typ syntax.SourceType) irpkg.TypeLiteral {
	value := c.resolveTypeLiteral(typ)
	if value.ID == retVoid {
		// Stock interns distinct unresolved arguments inside a structural
		// type. The same spelling by itself produces the unresolved sentinel.
		value.ID = 0
		value.Kind = "unresolved"
		value.Key = "unresolved:" + value.Spelling
	}
	return value
}

// A qualified and bare name share a structural key when they resolve to
// the same declaration at this site.
func (c *graphCtx) typeLiteralSpelling(file, text string) string {
	if qualifier, name := bind.QualifiedDeclaration(text); qualifier != "" {
		if qualifiedID, ok := c.namedTypeID(file, text); ok {
			if bareID, ok := c.namedTypeID(file, name); ok && bareID == qualifiedID {
				return name
			}
		}
	}
	return text
}

func (c *graphCtx) typeLiteralID(value irpkg.TypeLiteral) uint64 {
	if value.Kind == "" {
		return value.ID
	}
	var parts []uint64
	for _, part := range value.Parts {
		parts = append(parts, c.typeLiteralID(part))
	}
	return c.internType(value.Key, value.Kind, parts)
}

func (c *graphCtx) lowerTypeLiteral(value irpkg.TypeLiteral) *wire.Msg {
	id := c.typeLiteralID(value)
	if c.facts != nil {
		value.RecordComponents(c.facts)
	}
	operand := boxedTypeOrInt64(id)
	if c.typeOperands != nil && id > c.alloc.SeedEff && id <= alloc.StableMaxID && !c.alloc.IsReserved(id) {
		c.typeOperands[operand] = id
	}
	return operand
}

// Resolve names using the declaration site. Builtin ABI-only scalar and
// generic spellings still come from the pinned symbol mirror.
func (c *graphCtx) namedTypeID(file, typ string) (uint64, bool) {
	qualifier, name := bind.QualifiedDeclaration(typ)
	for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component", "funcpoint"} {
		if d, ok := c.visibleDeclAt(file, kind, typ); ok {
			id := c.alloc.Types[d.Name]
			return id, id != 0
		}
	}
	if e := c.editor; e != nil {
		r := c.declarations()
		for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component"} {
			if d, ok := r.External(file, bind.EditorDeclaration, kind, typ, qualifier == "" && kind == "component"); ok {
				if id := e.Types[d.Name]; id != 0 {
					return id, true
				}
			}
		}
	}
	r := c.declarations()
	if d, ok := r.External(file, bind.BuiltinDeclaration, "enum", typ, true); ok {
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
	if d, ok := r.External(file, bind.BuiltinDeclaration, "component", typ, false); ok {
		id := c.bs.ComponentMirror[d.File][name].ID
		return id, id != 0
	}
	for _, kind := range [...]string{"type", "alias"} {
		if d, ok := r.External(file, bind.BuiltinDeclaration, kind, typ, false); ok {
			if id, ok := c.bs.TypesByName[d.Name]; ok {
				return id, true
			}
		}
	}
	return 0, false
}
