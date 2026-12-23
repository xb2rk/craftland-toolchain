package bind

import (
	"fmt"
	"path/filepath"
	"strings"

	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

// Opcode constants live in opcodes.go.

func (c *GraphCtx) graphImport(qualifier string, instance bool) (*syntax.FileIndex, *syntax.Decl, string, bool) {
	if qualifier == "" || c.Alloc == nil {
		return nil, nil, "", false
	}
	if !instance {
		if _, shadowed := c.value(qualifier); shadowed {
			return nil, nil, "", false
		}
	}
	caller := c.Idx.Files[c.File]
	if caller == nil {
		return nil, nil, "", false
	}
	if qualifier == c.Owner {
		for i := range caller.Decls {
			d := &caller.Decls[i]
			if d.Kind == "graph" && d.Name == qualifier && d.IsStatic != instance {
				GID, err := CandidateGraphID(c.File, c.Editor)
				return caller, d, GID, err == nil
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
		target = ManifestImportTarget(c.File, im.Target, c.Idx.SyntaxIndex())
		if filepath.Ext(target) != ".fcg" {
			return nil, nil, "", false
		}
	}
	fi := c.Idx.Files[target]
	if fi == nil || fi.ParseErrs != 0 {
		return nil, nil, "", false
	}
	for i, d := range fi.Decls {
		if d.Kind == "graph" && d.IsStatic != instance {
			GID, err := CandidateGraphID(target, c.Editor)
			return fi, &fi.Decls[i], GID, err == nil
		}
	}
	return nil, nil, "", false
}

func (c *GraphCtx) bindGraphRef(name string) (irpkg.TypedOperand, bool) {
	if _, _, id, ok := c.graphImport(name, true); ok {
		return irpkg.TypedOperand{Typ: "ScriptID", GraphRef: id}, true
	}
	if _, _, id, ok := c.graphImport(name, false); ok {
		return irpkg.TypedOperand{Typ: "StaticScriptID", GraphRef: id}, true
	}
	return irpkg.TypedOperand{}, false
}

func (c *GraphCtx) graphProjection(qualifier string, receiver *irpkg.TypedOperand) (*syntax.FileIndex, *syntax.Decl, string, bool) {
	file, graph, id, ok := c.graphImport(qualifier, receiver != nil)
	if !ok && receiver != nil && receiver.Entity == "globalEntity" {
		return c.graphImport(qualifier, false)
	}
	return file, graph, id, ok
}
func (c *GraphCtx) projectSelector(left *syntax.Node) (string, *irpkg.TypedOperand, bool) {
	if alias := bareValueName(left); alias != "" {
		return alias, nil, true
	}
	if left == nil || left.Kind != syntax.KindExpression || len(left.Children) != 4 {
		return "", nil, false
	}
	k := left.Children
	if k[1].Tok != "<" || k[2].Kind != syntax.KindDomainType || k[3].Tok != ">" {
		return "", nil, false
	}
	receiver, ok := c.bindOperand(k[0])
	if !ok || !receiver.IsEntity() {
		return "", nil, false
	}
	return tokTextJoined(k[2]), &receiver, true
}

func (c *GraphCtx) bindGraphField(n *syntax.Node) (irpkg.GraphFieldIR, bool) {
	if n == nil || n.Kind != syntax.KindExpression || len(n.Children) != 3 || n.Children[1].Tok != "." {
		return irpkg.GraphFieldIR{}, false
	}
	left, dot, right := n.Children[0], n.Children[1], n.Children[2]
	if right.Kind != syntax.KindQualifiedIdent {
		return irpkg.GraphFieldIR{}, false
	}
	qualifier, receiver, linked := c.projectSelector(left)
	if !linked {
		return irpkg.GraphFieldIR{}, false
	}
	name := identOf(right)
	field := irpkg.GraphFieldIR{Member: name, QualifierPosition: c.pos(tokAt(left)),
		SelectorPosition: c.pos(dot), MemberPosition: c.pos(tokAt(right)), Receiver: receiver}
	fi, d, GID, ok := c.graphProjection(qualifier, receiver)
	if !ok {
		if receiver != nil {
			return irpkg.GraphFieldIR{}, false
		}
		g, member, known := c.bindEditorGraphField(qualifier, name)
		field.GID, field.Typ, field.Position, field.External = g.ID, member.Typ, member.ID, known
		field.Source = syntax.SourceType{Text: member.Typ, File: c.File}
		return field, known
	}
	field.GID = GID
	field.Self = fi.Path == c.File
	for _, m := range d.Members {
		if m.Kind != "field" || m.Name != name {
			continue
		}
		typ := c.graphMemberType(fi.Path, d.Name, &m)
		if field.Typ != "" || typ.Text == "" {
			return irpkg.GraphFieldIR{}, false
		}
		field.Typ, field.Source = typ.Text, typ
		field.Position = fmt.Sprintf("%s:%d:%d", displayPath(fi.Path), m.Line, m.Col)
	}
	return field, field.Typ != ""
}

func (c *GraphCtx) runtimeEntity(name, pos string) *wire.Msg {
	op, label := c.Opcodes.ThisEntity, "Invoke ThisEntity"
	if name == "globalEntity" {
		op, label = c.Opcodes.GlobalEntity, "Invoke GetGlobalEntity"
	}
	f := wire.Caller(pos, label, op, nil, nil)
	if c.Editor != nil {
		tid := c.internType("runtime:"+name, "entity", nil)
		f.V[wire.FuncCallerFieldReturnType] = wire.V64(tid)
	}
	return f
}

func (c *GraphCtx) lowerGraphField(field irpkg.GraphFieldIR) *wire.Msg {
	args := c.fieldAddress(field, field.SelectorPosition)
	if args == nil {
		return nil
	}
	pos := field.MemberPosition
	if field.Receiver != nil {
		pos = field.SelectorPosition
	}
	return wire.Caller(pos, "Invoke GetGraphProperty", c.Opcodes.GetGraphField, args, nil)
}

func (c *GraphCtx) lowerGraphFieldWrite(field irpkg.GraphFieldIR, v irpkg.TypedOperand, assignment string) *wire.Msg {
	// Stock addresses writes to a declaration in the current graph by
	// its local field key, including qualified writes through a receiver.
	if field.Self {
		return c.lowerValueWrite(irpkg.ValueSymbol{Kind: irpkg.GraphField, Name: field.Member, Typ: field.Typ,
			Position: field.Position, Source: field.Source}, field.QualifierPosition, v, assignment)
	}
	mode, ok := propertyAssignmentMode(field.Typ, assignment, c.Opcodes)
	if field.External || !ok || !c.assignmentCompatibleAt(field.Source.File, field.Typ, v) {
		c.unres("graph-field-write:" + field.Member)
		return nil
	}
	rhs := c.LowerOperand(v)
	if rhs == nil {
		return nil
	}
	args := c.fieldAddress(field, field.QualifierPosition)
	if args == nil {
		return nil
	}
	args = append(args, rhs, wire.VarValueInt(mode))
	return statementCaller(field.QualifierPosition, "Invoke SetGraphProperty", c.Opcodes.SetGraphField, args, nil)
}

func (c *GraphCtx) fieldAddress(field irpkg.GraphFieldIR, pos string) []*wire.Msg {
	receiver := c.graphReceiver(field.Receiver, pos)
	if receiver == nil {
		return nil
	}
	return []*wire.Msg{receiver, wire.VarValueString(field.GID), wire.VarValueString(field.Position)}
}

func (c *GraphCtx) graphReceiver(receiver *irpkg.TypedOperand, pos string) *wire.Msg {
	if receiver != nil {
		return c.LowerOperand(*receiver)
	}
	return wire.FuncVal(c.runtimeEntity("globalEntity", pos))
}

func propertyAssignmentMode(typ, assignment string, opcodes OpcodeTable) (int64, bool) {
	if assignment == "=" {
		return 0, true
	}
	op := binaryOpWithTable(opcodes, strings.TrimSuffix(assignment, "="))
	return op.Selector, strings.HasSuffix(assignment, "=") &&
		(op.Op == opcodes.Arithmetic && (typ == "int" || typ == "int64" || typ == "float" || typ == "Number" || typ == "BigFloat") || op.Op == opcodes.BitwiseCommon && typ == "int")
}
