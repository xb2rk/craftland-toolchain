package bind

import (
	"encoding/json"
	"maps"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// EditorGen binds a declared enum to either its mirrored values or its
// declaration values according to the paired symbol's ID space.
func (c *GraphCtx) bindEditorEnum(expr *syntax.Node) (irpkg.TypedOperand, bool) {
	e := c.Editor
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
	if _, shadowed := c.value(owner); shadowed || c.Alloc.Types[owner] != 0 {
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

func (c *GraphCtx) editorEnumValues(qualifier, name string) (string, map[string]alloc.EnumValue) {
	r := c.Declarations()
	from := r.SourceModule(c.File)
	var module string
	var values map[string]alloc.EnumValue
	for _, entry := range r.EntriesFor("enum", name) {
		if entry.Module.Origin != EditorDeclaration || !r.Visible(from, entry.Module, qualifier, name) {
			continue
		}
		items := c.Editor.Enums[loader.SymbolSite(entry.Module.Path, name)]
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
func (c *GraphCtx) editorEnumCast(value irpkg.TypedOperand, target string) (string, bool) {
	e := c.Editor
	if e == nil {
		return "", false
	}
	qualifier, name, qualified := strings.Cut(target, ".")
	if !qualified {
		name, qualifier = qualifier, ""
	}
	store := e.EnumStorage[name]
	if store == 0 || c.Alloc.Types[name] != 0 {
		return "", false
	}
	if _, values := c.editorEnumValues(qualifier, name); values == nil {
		return "", false
	}
	allowed := value.HasRuntimeValue() || store == carrier.PinString && value.Typ == "string" || store == carrier.PinInt && value.Typ == "int"
	return name, allowed
}

func (c *GraphCtx) bindComponentView(n *syntax.Node) (irpkg.TypedOperand, bool) {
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
	id := c.ComponentType(text)
	if id == 0 {
		if _, _, _, graph := c.graphImport(text, true); !graph {
			return irpkg.TypedOperand{}, false
		}
	}
	host.Typ = "entity<" + text + ">"
	host.Source = syntax.SourceType{Text: host.Typ, File: c.File}
	host.ComponentView = id
	return host, true
}

func (c *GraphCtx) ComponentType(text string) uint64 {
	if d, local := c.visibleDecl("component", text); local {
		return c.Alloc.Types[d.Name]
	}
	qualifier, name := QualifiedDeclaration(text)
	var id uint64
	if c.Alloc.Types[name] == 0 {
		if c.Editor != nil {
			r := c.Declarations()
			if qualifier == "" || r.Visible(r.SourceModule(c.File), DeclarationModule{Origin: EditorDeclaration, Path: loader.EditorGenLibrary}, qualifier, name) {
				id = c.Editor.Components[name]
			}
		}
		if id == 0 {
			if d, ok := c.Declarations().External(c.File, BuiltinDeclaration, "component", text, true); ok {
				id = c.BS.ComponentMirror[d.File][name].ID
			}
			if id == 0 && qualifier == "" && c.BS.Components[name] {
				id = c.BS.TypesByName[name]
			}
		}
	}
	return id
}

func (c *GraphCtx) BindTypeValue(n *syntax.Node) (irpkg.TypedOperand, bool) {
	if expr := unwrapTo(n, syntax.KindTypeofExpr); expr != nil {
		typ := syntax.TypeAt(findChild(expr, syntax.KindDomainType), c.File)
		value := c.ResolveTypeLiteral(typ)
		return irpkg.TypedOperand{Typ: "Type", TypeValue: &value}, true
	}
	return irpkg.TypedOperand{}, false
}

// A type literal can refer to a registered type or to a structural type
// that the symbol pass must intern before graph serialization.
func (c *GraphCtx) ResolveTypeLiteral(typ syntax.SourceType) irpkg.TypeLiteral {
	if family, key, value, ok := typ.Collection(); ok {
		parts := []irpkg.TypeLiteral{c.boundTypeArgument(value)}
		if family == "Map" {
			parts = append([]irpkg.TypeLiteral{c.boundTypeArgument(key)}, parts...)
		}
		var names []string
		allObjects := true
		for _, part := range parts {
			names = append(names, part.Spelling)
			allObjects = allObjects && part.ID == carrier.PinObject && part.Kind == ""
		}
		spelling := family + "<" + strings.Join(names, ",") + ">"
		if allObjects {
			return irpkg.TypeLiteral{ID: AssemblyGenericFamily[family], Spelling: spelling}
		}
		sig, _ := json.Marshal(names)
		return irpkg.TypeLiteral{Kind: family, Key: family + string(sig), Spelling: spelling, Parts: parts}
	}
	if owner := componentName(typ.Text); owner != "" {
		class, component := c.entityReturnBinding(typ, c.Editor)
		if class == "" {
			class = "runtime:entity:Unresolved:" + owner
		}
		return irpkg.TypeLiteral{Kind: "entity", Key: class, Component: component, Spelling: "entity<" + c.typeLiteralSpelling(typ.File, owner) + ">"}
	}
	if id, ok := c.namedTypeID(typ.File, typ.Text); ok {
		return irpkg.TypeLiteral{ID: id, Spelling: c.typeLiteralSpelling(typ.File, typ.Text)}
	}
	return irpkg.TypeLiteral{ID: RetVoid, Spelling: typ.Text}
}

func (c *GraphCtx) boundTypeArgument(typ syntax.SourceType) irpkg.TypeLiteral {
	value := c.ResolveTypeLiteral(typ)
	if value.ID == RetVoid {
		// Stock interns distinct unresolved arguments inside a structural
		// type. The same spelling by itself produces the unresolved sentinel.
		value.ID = 0
		value.Kind = "unresolved"
		value.Key = "Unresolved:" + value.Spelling
	}
	return value
}

// A qualified and bare name share a structural key when they resolve to
// the same declaration at this site.
func (c *GraphCtx) typeLiteralSpelling(file, text string) string {
	if qualifier, name := QualifiedDeclaration(text); qualifier != "" {
		if qualifiedID, ok := c.namedTypeID(file, text); ok {
			if bareID, ok := c.namedTypeID(file, name); ok && bareID == qualifiedID {
				return name
			}
		}
	}
	return text
}

func (c *GraphCtx) typeLiteralID(value irpkg.TypeLiteral) uint64 {
	if value.Kind == "" {
		return value.ID
	}
	var parts []uint64
	for _, part := range value.Parts {
		parts = append(parts, c.typeLiteralID(part))
	}
	return c.internType(value.Key, value.Kind, parts)
}

func (c *GraphCtx) lowerTypeLiteral(value irpkg.TypeLiteral) *wire.Msg {
	id := c.typeLiteralID(value)
	if c.Facts != nil {
		value.RecordComponents(c.Facts)
	}
	operand := boxedTypeOrInt64(id)
	if c.TypeOperands != nil && id > c.Alloc.SeedEff && id <= alloc.StableMaxID && !c.Alloc.IsReserved(id) {
		c.TypeOperands[operand] = id
	}
	return operand
}

// Resolve names using the declaration site. Builtin ABI-only scalar and
// generic spellings still come from the pinned symbol mirror.
func (c *GraphCtx) namedTypeID(file, typ string) (uint64, bool) {
	qualifier, name := QualifiedDeclaration(typ)
	for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component", "funcpoint"} {
		if d, ok := c.visibleDeclAt(file, kind, typ); ok {
			id := c.Alloc.Types[d.Name]
			return id, id != 0
		}
	}
	if e := c.Editor; e != nil {
		r := c.Declarations()
		for _, kind := range [...]string{"type", "enum", "tuple", "alias", "component"} {
			if d, ok := r.External(file, EditorDeclaration, kind, typ, qualifier == "" && kind == "component"); ok {
				if id := e.Types[d.Name]; id != 0 {
					return id, true
				}
			}
		}
	}
	r := c.Declarations()
	if d, ok := r.External(file, BuiltinDeclaration, "enum", typ, true); ok {
		if id := c.BS.EnumsByFile[d.File][name]; id != 0 {
			return id, true
		}
	}
	if qualifier == "" {
		if id, ok := c.BS.TypesByName[name]; ok {
			return id, true
		}
		if id := c.BS.EnumsByName[name]; id != 0 {
			return id, true
		}
		return 0, name == "object"
	}
	if d, ok := r.External(file, BuiltinDeclaration, "component", typ, false); ok {
		id := c.BS.ComponentMirror[d.File][name].ID
		return id, id != 0
	}
	for _, kind := range [...]string{"type", "alias"} {
		if d, ok := r.External(file, BuiltinDeclaration, kind, typ, false); ok {
			if id, ok := c.BS.TypesByName[d.Name]; ok {
				return id, true
			}
		}
	}
	return 0, false
}
