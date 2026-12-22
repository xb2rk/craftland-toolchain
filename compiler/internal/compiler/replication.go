package compiler

import (
	"strings"

	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// A source property reference names a component and a member. Its numeric
// operand comes only from this candidate's assembly allocation.
// Bind declarations visible in this file. Reject duplicate allocation names
// even when only one duplicate is imported, since the allocator keys by name.
func (c *graphCtx) visibleDecl(kind, qualified string) (*syntax.Decl, bool) {
	return c.visibleDeclAt(c.file, kind, qualified)
}

func (c *graphCtx) visibleDeclAt(file, kind, qualified string) (*syntax.Decl, bool) {
	qualifier, name := qualifiedDeclaration(qualified)
	if name == "" || strings.Contains(name, ".") {
		return nil, false
	}
	registry := c.declarations()
	from := registry.sourceModule(file)
	var matched *syntax.Decl
	declarations := 0
	identicalVisible := true
	for _, entry := range registry.entries[declarationKey{kind, name}] {
		if entry.module.origin != projectDeclaration {
			continue
		}
		declarations++
		if !registry.visible(from, entry.module, qualifier, name) {
			continue
		}
		d := entry.decl
		if matched == nil {
			matched = d
		} else if kind != "event" || d.Platform != matched.Platform || d.SigHash != matched.SigHash ||
			!c.sameParamTypes(d.Params, d.File, matched.Params, matched.File) {
			identicalVisible = false
		}
	}
	if matched == nil {
		return nil, false
	}
	// Event declarations are per-file headers. Hidden duplicates may differ;
	// only the declarations actually visible at this site must agree.
	if kind == "event" {
		return matched, identicalVisible
	}
	return matched, declarations == 1
}

func (c *graphCtx) bindProperty(expr *syntax.Node) (irpkg.PropertyIR, bool) {
	if expr == nil || expr.Kind != syntax.KindExpression || len(expr.Children) != 3 || expr.Children[1].Tok != "." {
		return irpkg.PropertyIR{}, false
	}
	sel, member := expr.Children[0], expr.Children[2]
	if len(sel.Children) != 4 || sel.Children[1].Tok != "<" || sel.Children[2].Kind != syntax.KindDomainType || sel.Children[3].Tok != ">" || member.Kind != syntax.KindQualifiedIdent {
		return irpkg.PropertyIR{}, false
	}
	owner := tokTextJoined(sel.Children[2])
	d, local := c.visibleDecl("component", owner)
	host, ok := c.bindOperand(sel.Children[0])
	if !ok || !host.IsEntity() {
		return irpkg.PropertyIR{}, false
	}
	name := identOf(member)
	if !local {
		pos := c.pos(expr.Children[1])
		if p, ok := c.bindEditorProperty(owner, name, pos, host); ok {
			return p, true
		}
		return c.bindBuiltinProperty(owner, name, pos, host)
	}
	fields := c.declarations().members[d][declarationKey{"field", name}]
	id := c.alloc.Props[d.Name+"."+name]
	if len(fields) != 1 || fields[0].TypeText == "" || id == 0 {
		return irpkg.PropertyIR{}, false
	}
	field := fields[0]
	pos := c.pos(expr.Children[1])
	c.checkPlatform(field.Platform, d.Name+"."+name, pos)
	c.recordBoundProperty(c.alloc.Types[d.Name], id)
	return irpkg.PropertyIR{Component: d.Name, Member: name, Source: syntax.SourceType{Text: field.TypeText, File: d.File, Node: field.TypeNode}, Position: pos, ID: id,
		Receiver: host, ReadOnly: field.ReadOnly}, true
}

func (c *graphCtx) bindEditorProperty(owner, name, pos string, host irpkg.TypedOperand) (irpkg.PropertyIR, bool) {
	e := c.editor
	if e == nil {
		return irpkg.PropertyIR{}, false
	}
	qualifier, owner := qualifiedDeclaration(owner)
	registry := c.declarations()
	library := ""
	if qualifier != "" {
		target := registry.qualifiedImport(registry.sourceModule(c.file), qualifier, owner)
		if target.origin != editorDeclaration {
			return irpkg.PropertyIR{}, false
		}
		library = target.path
	}
	// A same-named project declaration that failed scope/uniqueness
	// checks cannot be rescued by a similarly spelled editor symbol.
	if c.alloc.Types[owner] != 0 {
		return irpkg.PropertyIR{}, false
	}
	p, ok := e.findProp(library, owner, name)
	if !ok {
		return irpkg.PropertyIR{}, false
	}
	var readOnly bool
	if d, ok := registry.external(p.library, editorDeclaration, "component", p.component, false); ok {
		if fields := registry.members[d][declarationKey{"field", name}]; len(fields) == 1 {
			c.checkPlatform(fields[0].Platform, p.component+"."+p.name, pos)
			readOnly = fields[0].ReadOnly
		}
	}
	c.recordBoundProperty(p.owner, p.id)
	return irpkg.PropertyIR{Component: p.component, Member: p.name, Source: syntax.SourceType{Text: p.typ, File: p.library},
		Position: pos, ID: p.id, Receiver: host, ReadOnly: readOnly}, true
}

// A named property can be passed as a value without an entity receiver.
// Only the paired declarations with a proved ID are eligible here.
func (c *graphCtx) bindPropertyValue(qualifier, owner, member string) (irpkg.TypedOperand, bool) {
	head := owner
	if qualifier != "" {
		head, owner = qualifier, qualifier+"."+owner
	}
	if _, shadowed := c.value(head); shadowed {
		return irpkg.TypedOperand{}, false
	}
	p, ok := c.bindEditorProperty(owner, member, "", irpkg.TypedOperand{})
	if !ok {
		p, ok = c.bindBuiltinProperty(owner, member, "", irpkg.TypedOperand{})
	}
	return irpkg.TypedOperand{Typ: "Property", PropertyValue: p.ID}, ok
}

func (c *graphCtx) recordBoundProperty(owner, id uint64) {
	if f := c.graphFacts(); f != nil {
		f.Properties[alloc.BoundProperty{Owner: owner, ID: id}] = true
	}
}
func isEntity(typ string) bool {
	return typ == "entity" || (strings.HasPrefix(typ, "entity<") && strings.HasSuffix(typ, ">"))
}

func componentName(typ string) string {
	name, prefix := strings.CutPrefix(typ, "entity<")
	name, suffix := strings.CutSuffix(name, ">")
	if prefix && suffix {
		return name
	}
	return ""
}

func (c *graphCtx) entityComponentAssignable(file, want, actual string) bool {
	want, actual = componentName(want), componentName(actual)
	if want == "" || actual == "" {
		return false
	}
	seen := map[[2]string]bool{}
	var extends func(string, string) bool
	extends = func(at, name string) bool {
		key := [2]string{at, name}
		if seen[key] {
			return false
		}
		seen[key] = true
		if name == want {
			return true
		}
		bases := c.bs.ComponentBases[name]
		if d, ok := c.visibleDeclAt(at, "component", name); ok {
			at, bases = d.File, d.ComponentBases
		}
		for _, base := range bases {
			if extends(at, base) {
				return true
			}
		}
		return false
	}
	return extends(file, actual)
}

func int64Val(id uint64) *wire.Msg {
	return msg(map[int][]any{wire.VarValueFieldIsInt64: v64(1), wire.VarValueFieldInt64Value: v64(id)})
}

func boxedTypeOrInt64(id uint64) *wire.Msg {
	value := int64Val(id)
	if id == 0 {
		delete(value.V, wire.VarValueFieldInt64Value)
	}
	return value
}

func (c *graphCtx) lowerPropertyRead(p irpkg.PropertyIR) *wire.Msg {
	host := c.lowerOperand(p.Receiver)
	id, ok := c.bs.UniqueAPI("GetReplicationData")
	if host == nil || !ok {
		c.unres("replication-read:" + p.Component + "." + p.Member)
		return nil
	}
	return caller(p.Position, "Invoke GetReplicationData", id, []*wire.Msg{host, int64Val(p.ID)}, nil)
}

func (c *graphCtx) lowerPropertyWrite(p irpkg.PropertyIR, read irpkg.TypedOperand, mode int64, pos string) *wire.Msg {
	host, value := c.lowerOperand(p.Receiver), c.lowerOperand(read)
	id, ok := c.bs.UniqueAPI("SetReplicationData")
	if host == nil || value == nil || !ok {
		c.unres("replication-write:" + p.Component + "." + p.Member)
		return nil
	}
	return statementCaller(pos, "Invoke SetReplicationData", id, []*wire.Msg{host, int64Val(p.ID), value, intVal(mode)}, nil)
}

func (c *graphCtx) bindEvent(qualifier, name string) (loader.ListenerSignature, bool) {
	qualified := name
	if qualifier == "" {
		if _, shadowed := c.value(name); shadowed {
			return loader.ListenerSignature{}, false
		}
	} else {
		if _, shadowed := c.value(qualifier); shadowed {
			return loader.ListenerSignature{}, false
		}
		qualified = qualifier + "." + name
	}
	if d, ok := c.visibleDecl("event", qualified); ok {
		id := c.alloc.EventID(d.File, d.Name)
		file := d.File
		if file == "" {
			file = c.file
		}
		return loader.ListenerSignature{Module: file, ID: id, Params: d.Params, Platform: d.Platform}, id != 0
	}
	e := c.editor
	if e == nil || c.idx.Files[c.file] == nil || qualifier == "" && c.alloc.Events[name] != 0 {
		return loader.ListenerSignature{}, false
	}
	registry := c.declarations()
	d, found := registry.external(c.file, editorDeclaration, "event", qualified, false)
	if !found {
		return loader.ListenerSignature{}, false
	}
	sig, found := e.events[editorSymbolSite(d.File, name)]
	return sig, found
}
