package compiler

import (
	"fmt"
	"path/filepath"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

const (
	opInvokeGraphFunc uint64 = 1012
	opStartGraphFunc  uint64 = 1013
	opSetGraphField   uint64 = 2002
	opGetGraphField   uint64 = 2003
	opThisEntity      uint64 = 10000
	opGlobalEntity    uint64 = 10002
)

type graphFieldIR struct {
	gid, member, typ, position                          string
	qualifierPosition, selectorPosition, memberPosition string
	receiver                                            *typedOperand
	source                                              sourceType
	external                                            bool
	self                                                bool
}

func (c *graphCtx) graphImport(qualifier string, instance bool) (*FileIndex, *Decl, string, bool) {
	if qualifier == "" || c.alloc == nil || c.alloc.editor == nil {
		return nil, nil, "", false
	}
	if !instance {
		if _, shadowed := c.value(qualifier); shadowed {
			return nil, nil, "", false
		}
	}
	caller := c.idx.Files[c.file]
	if caller == nil {
		return nil, nil, "", false
	}
	if qualifier == c.owner {
		for i := range caller.Decls {
			d := &caller.Decls[i]
			if d.Kind == "graph" && d.Name == qualifier && d.IsStatic != instance {
				gid, err := c.alloc.editor.blobID(c.file)
				return caller, d, gid, err == nil
			}
		}
	}
	var target string
	for _, im := range caller.Imports {
		if im.Alias != qualifier {
			continue
		}
		if target != "" || im.Ident != "" {
			return nil, nil, "", false
		}
		target = manifestImportTarget(c.file, im.Target, c.idx)
		if filepath.Ext(target) != ".fcg" {
			return nil, nil, "", false
		}
	}
	fi := c.idx.Files[target]
	if fi == nil || fi.ParseErrs != 0 {
		return nil, nil, "", false
	}
	for i, d := range fi.Decls {
		if d.Kind == "graph" && d.IsStatic != instance {
			gid, err := c.alloc.editor.blobID(target)
			return fi, &fi.Decls[i], gid, err == nil
		}
	}
	return nil, nil, "", false
}

func (c *graphCtx) bindGraphRef(name string) (typedOperand, bool) {
	if _, _, id, ok := c.graphImport(name, true); ok {
		return typedOperand{typ: "ScriptID", graphRef: id}, true
	}
	if _, _, id, ok := c.graphImport(name, false); ok {
		return typedOperand{typ: "StaticScriptID", graphRef: id}, true
	}
	return typedOperand{}, false
}

func (c *graphCtx) graphProjection(qualifier string, receiver *typedOperand) (*FileIndex, *Decl, string, bool) {
	file, graph, id, ok := c.graphImport(qualifier, receiver != nil)
	if !ok && receiver != nil && receiver.entity == "globalEntity" {
		return c.graphImport(qualifier, false)
	}
	return file, graph, id, ok
}
func (c *graphCtx) projectSelector(left *gnode) (string, *typedOperand, bool) {
	if alias := bareValueName(left); alias != "" {
		return alias, nil, true
	}
	if left == nil || left.Rule != "expression" || len(left.Children) != 4 {
		return "", nil, false
	}
	k := left.Children
	if k[1].Tok != "<" || k[2].Rule != "domainType" || k[3].Tok != ">" {
		return "", nil, false
	}
	receiver, ok := c.bindOperand(k[0])
	if !ok || !receiver.isEntity() {
		return "", nil, false
	}
	return tokTextJoined(k[2]), &receiver, true
}

func (c *graphCtx) bindGraphField(n *gnode) (graphFieldIR, bool) {
	if n == nil || n.Rule != "expression" || len(n.Children) != 3 || n.Children[1].Tok != "." {
		return graphFieldIR{}, false
	}
	left, dot, right := n.Children[0], n.Children[1], n.Children[2]
	if right.Rule != "qualifiedIdent" {
		return graphFieldIR{}, false
	}
	qualifier, receiver, linked := c.projectSelector(left)
	if !linked {
		return graphFieldIR{}, false
	}
	name := identOf(right)
	field := graphFieldIR{member: name, qualifierPosition: c.pos(tokAt(left)),
		selectorPosition: c.pos(dot), memberPosition: c.pos(tokAt(right)), receiver: receiver}
	fi, d, gid, ok := c.graphProjection(qualifier, receiver)
	if !ok {
		if receiver != nil {
			return graphFieldIR{}, false
		}
		g, member, known := c.bindEditorGraphField(qualifier, name)
		field.gid, field.typ, field.position, field.external = g.id, member.typ, member.id, known
		field.source = sourceType{text: member.typ, file: c.file}
		return field, known
	}
	field.gid = gid
	field.self = fi.Path == c.file
	for _, m := range d.Members {
		if m.Kind != "field" || m.Name != name {
			continue
		}
		typ := c.graphMemberType(fi.Path, d.Name, &m)
		if field.typ != "" || typ.text == "" {
			return graphFieldIR{}, false
		}
		field.typ, field.source = typ.text, typ
		field.position = fmt.Sprintf("%s:%d:%d", displayPath(fi.Path), m.Line, m.Col)
	}
	return field, field.typ != ""
}

func (c *graphCtx) runtimeEntity(name, pos string) *wire.Msg {
	op, label := opThisEntity, "Invoke ThisEntity"
	if name == "globalEntity" {
		op, label = opGlobalEntity, "Invoke GetGlobalEntity"
	}
	f := caller(pos, label, op, nil, nil)
	if c.alloc.editor != nil {
		tid := c.alloc.internType("runtime:"+name, "entity", nil)
		f.V[wire.FuncCallerFieldReturnType] = v64(tid)
	}
	return f
}

func (c *graphCtx) lowerGraphField(field graphFieldIR) *wire.Msg {
	args := c.fieldAddress(field, field.selectorPosition)
	if args == nil {
		return nil
	}
	pos := field.memberPosition
	if field.receiver != nil {
		pos = field.selectorPosition
	}
	return caller(pos, "Invoke GetGraphProperty", opGetGraphField, args, nil)
}

func (c *graphCtx) lowerGraphFieldWrite(field graphFieldIR, v typedOperand, assignment string) *wire.Msg {
	// Stock addresses writes to a declaration in the current graph by
	// its local field key, including qualified writes through a receiver.
	if field.self {
		return c.lowerValueWrite(valueSymbol{kind: graphField, name: field.member, typ: field.typ,
			position: field.position, source: field.source}, field.qualifierPosition, v, assignment)
	}
	mode, ok := propertyAssignmentMode(field.typ, assignment)
	if field.external || !ok || !c.assignmentCompatibleAt(field.source.file, field.typ, v) {
		c.unres("graph-field-write:" + field.member)
		return nil
	}
	rhs := c.lowerOperand(v)
	if rhs == nil {
		return nil
	}
	args := c.fieldAddress(field, field.qualifierPosition)
	if args == nil {
		return nil
	}
	args = append(args, rhs, intVal(mode))
	return statementCaller(field.qualifierPosition, "Invoke SetGraphProperty", opSetGraphField, args, nil)
}

func (c *graphCtx) fieldAddress(field graphFieldIR, pos string) []*wire.Msg {
	receiver := c.graphReceiver(field.receiver, pos)
	if receiver == nil {
		return nil
	}
	return []*wire.Msg{receiver, strVal(field.gid), strVal(field.position)}
}

func (c *graphCtx) graphReceiver(receiver *typedOperand, pos string) *wire.Msg {
	if receiver != nil {
		return c.lowerOperand(*receiver)
	}
	return funcVal(c.runtimeEntity("globalEntity", pos))
}

func propertyAssignmentMode(typ, assignment string) (int64, bool) {
	if assignment == "=" {
		return 0, true
	}
	op := binaryOperators[strings.TrimSuffix(assignment, "=")]
	return op.selector, strings.HasSuffix(assignment, "=") &&
		(op.op == opArithmetic && (typ == "int" || typ == "int64" || typ == "float") || op.op == opBitwiseCommon && typ == "int")
}
