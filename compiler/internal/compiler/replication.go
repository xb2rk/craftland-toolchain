package compiler

import (
	"strings"

	wire "craftland/compiler/internal/compwire"
)

// A source property reference names a component and a member. Its numeric
// operand comes only from this candidate's assembly allocation.
type propertyIR struct {
	component, member, typ, position string
	id                               uint64
	receiver                         typedOperand
	readOnly                         bool
}

// Bind declarations visible in this file. Reject duplicate allocation names
// even when only one duplicate is imported, since the allocator keys by name.
func (c *graphCtx) visibleDecl(kind, qualified string) (*Decl, bool) {
	return c.visibleDeclAt(c.file, kind, qualified)
}

func (c *graphCtx) visibleDeclAt(file, kind, qualified string) (*Decl, bool) {
	qualifier, name, ok := strings.Cut(qualified, ".")
	if !ok {
		qualifier, name = "", qualifier
	}
	if name == "" || strings.Contains(name, ".") {
		return nil, false
	}
	visible := map[string]bool{}
	if qualifier == "" {
		visible[file] = true
	}
	fi := c.idx.Files[file]
	if fi == nil {
		return nil, false
	}
	for _, im := range fi.Imports {
		if qualifier != "" && im.Alias != qualifier {
			continue
		}
		if im.Ident != "" && im.Ident != name {
			continue
		}
		if target := resolveImportTarget(file, im.Target, c.idx); target != "" {
			visible[target] = true
		}
	}
	var matched *Decl
	declarations, visibleMatches := 0, 0
	identicalVisible := true
	for path, entry := range c.idx.Files {
		for i := range entry.Decls {
			d := &entry.Decls[i]
			if d.Kind != kind || d.Name != name {
				continue
			}
			declarations++
			if !visible[path] {
				continue
			}
			visibleMatches++
			if matched == nil {
				matched = d
				continue
			}
			if kind != "event" || d.SigHash != matched.SigHash ||
				!c.sameParamTypes(d.Params, d.file, matched.Params, matched.file) {
				identicalVisible = false
			}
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

func (c *graphCtx) bindProperty(expr *gnode) (propertyIR, bool) {
	if expr == nil || expr.Rule != "expression" || len(expr.Children) != 3 || expr.Children[1].Tok != "." {
		return propertyIR{}, false
	}
	sel, member := expr.Children[0], expr.Children[2]
	if len(sel.Children) != 4 || sel.Children[1].Tok != "<" || sel.Children[2].Rule != "domainType" || sel.Children[3].Tok != ">" || member.Rule != "qualifiedIdent" {
		return propertyIR{}, false
	}
	owner := tokTextJoined(sel.Children[2])
	d, local := c.visibleDecl("component", owner)
	host, ok := c.bindOperand(sel.Children[0])
	if !ok || !host.isEntity() {
		return propertyIR{}, false
	}
	name := identOf(member)
	if !local {
		pos := c.pos(expr.Children[1])
		if p, ok := c.bindEditorProperty(owner, name, pos, host); ok {
			return p, true
		}
		return c.bindBuiltinProperty(owner, name, pos, host)
	}
	var typ string
	for _, field := range d.Members {
		if field.Kind == "field" && field.Name == name {
			if typ != "" {
				return propertyIR{}, false
			}
			typ = field.TypeText
		}
	}
	id := c.alloc.Props[d.Name+"."+name]
	if typ == "" || id == 0 {
		return propertyIR{}, false
	}
	c.recordBoundProperty(c.alloc.Types[d.Name], id)
	return propertyIR{component: d.Name, member: name, typ: typ, position: c.pos(expr.Children[1]), id: id, receiver: host}, true
}

func (c *graphCtx) bindEditorProperty(owner, name, pos string, host typedOperand) (propertyIR, bool) {
	e := c.alloc.editor
	if e == nil {
		return propertyIR{}, false
	}
	if alias, ident, ok := strings.Cut(owner, "."); ok {
		matched := false
		for _, im := range c.idx.Files[c.file].Imports {
			if im.Alias == alias {
				if matched || im.Target != editorGenLibrary {
					return propertyIR{}, false
				}
				matched = true
			}
		}
		if !matched {
			return propertyIR{}, false
		}
		owner = ident
	}
	// A same-named project declaration that failed scope/uniqueness
	// checks cannot be rescued by a similarly spelled editor symbol.
	if c.alloc.Types[owner] != 0 {
		return propertyIR{}, false
	}
	p, ok := e.findProp(owner, name)
	if !ok {
		return propertyIR{}, false
	}
	c.recordBoundProperty(p.owner, p.id)
	return propertyIR{component: p.component, member: p.name, typ: p.typ, position: pos, id: p.id, receiver: host}, true
}

// A named property can be passed as a value without an entity receiver.
// Only the paired declarations with a proved ID are eligible here.
func (c *graphCtx) bindPropertyValue(qualifier, owner, member string) (typedOperand, bool) {
	head := owner
	if qualifier != "" {
		head, owner = qualifier, qualifier+"."+owner
	}
	if _, shadowed := c.value(head); shadowed {
		return typedOperand{}, false
	}
	p, ok := c.bindEditorProperty(owner, member, "", typedOperand{})
	if !ok {
		p, ok = c.bindBuiltinProperty(owner, member, "", typedOperand{})
	}
	return typedOperand{typ: "Property", propertyValue: p.id}, ok
}

func (c *graphCtx) recordBoundProperty(owner, id uint64) {
	if f := c.graphFacts(); f != nil {
		f.properties[boundProperty{owner: owner, id: id}] = true
	}
}
func isEntity(typ string) bool {
	return typ == "entity" || (strings.HasPrefix(typ, "entity<") && strings.HasSuffix(typ, ">"))
}

func componentBases(n *gnode) []string {
	var bases []string
	for _, decorator := range findChildren(n, "decoratorForComponentDecl") {
		if combine := findChild(decorator, "decoratorCombineDecl"); combine != nil {
			for _, child := range combine.Children {
				if child.Rule == "domainType" || child.Rule == "qualifiedIdent" {
					bases = append(bases, tokTextJoined(child))
				}
			}
		}
	}
	return bases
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
		bases := c.bs.componentBases[name]
		if d, ok := c.visibleDeclAt(at, "component", name); ok {
			at, bases = d.file, d.componentBases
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

func (c *graphCtx) lowerPropertyRead(p propertyIR) *wire.Msg {
	host := c.lowerOperand(p.receiver)
	id, ok := c.bs.uniqueAPI("GetReplicationData")
	if host == nil || !ok {
		c.unres("replication-read:" + p.component + "." + p.member)
		return nil
	}
	return caller(p.position, "Invoke GetReplicationData", id, []*wire.Msg{host, int64Val(p.id)}, nil)
}

func (c *graphCtx) lowerPropertyWrite(p propertyIR, read typedOperand, assignment, pos string) *wire.Msg {
	mode, allowed := propertyAssignmentMode(p.typ, assignment)
	if !allowed || p.readOnly {
		c.unres("replication-assignment:" + assignment + ":" + p.component + "." + p.member)
		return nil
	}
	if !c.assignmentCompatible(p.typ, read) {
		c.unres("replication-value:" + p.component + "." + p.member)
		return nil
	}
	host, value := c.lowerOperand(p.receiver), c.lowerOperand(read)
	id, ok := c.bs.uniqueAPI("SetReplicationData")
	if host == nil || value == nil || !ok {
		c.unres("replication-write:" + p.component + "." + p.member)
		return nil
	}
	return statementCaller(pos, "Invoke SetReplicationData", id, []*wire.Msg{host, int64Val(p.id), value, intVal(mode)}, nil)
}

func (bs *builtinSymbol) uniqueAPI(name string) (uint64, bool) {
	var seen uint64
	for _, list := range bs.APIsByFile {
		if id := list[name]; id != 0 {
			if seen != 0 && seen != id {
				return 0, false
			}
			seen = id
		}
	}
	return seen, seen != 0
}

func (c *graphCtx) bindEvent(qualifier, name string) (uint64, []Param, string, bool) {
	qualified := name
	if qualifier == "" {
		if _, shadowed := c.value(name); shadowed {
			return 0, nil, "", false
		}
	} else {
		if _, shadowed := c.value(qualifier); shadowed {
			return 0, nil, "", false
		}
		qualified = qualifier + "." + name
	}
	if d, ok := c.visibleDecl("event", qualified); ok {
		id := c.alloc.eventID(d.file, d.Name)
		file := d.file
		if file == "" {
			file = c.file
		}
		return id, d.Params, file, id != 0
	}
	e := c.alloc.editor
	fi := c.idx.Files[c.file]
	if e == nil || fi == nil || qualifier == "" && c.alloc.Events[name] != 0 {
		return 0, nil, "", false
	}
	sig, found := e.events[name]
	if !found {
		return 0, nil, "", false
	}
	visible := 0
	for _, im := range fi.Imports {
		if im.Target == sig.module && (qualifier == "" || im.Alias == qualifier) && (im.Ident == "" || im.Ident == name) {
			visible++
		}
	}
	return sig.id, sig.params, editorGenLibrary, visible == 1
}
