package compiler

import (
	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Deterministic symbol phase for graph files.
//
// Binding runs first for every .fcg file and produces boundGraph values.
// resolveBoundGraphTypes then replays the type-resolution order that the
// lowering pass would use, so every derived/runtime type ID is allocated
// exactly once, in canonical file order, before any worker lowers a graph.
// After freezeTypes, lowering only reads the immutable table; a missing
// request is a compiler bug reported as a fail-closed diagnostic instead of
// an order-dependent allocation.

type boundGraphField struct {
	name, typ, pos string
	typSource      syntax.SourceType
	hasInit        bool
	bound          bool
	compatible     bool
	value          typedOperand
	storageID      uint64
}

func (f *boundGraphField) initialOperand() *typedOperand {
	if f.hasInit && f.bound && f.compatible && !f.value.isNil {
		return &f.value
	}
	return nil
}

type boundGraph struct {
	file         string
	decl         *syntax.Decl
	gid          string
	platform     string
	invalid      bool
	fields       []boundGraphField
	functions    []*functionIR
	listeners    []*functionIR
	facts        *alloc.Facts
	unresolved   map[string]bool
	derived      map[string]alloc.DerivedType
	typeOperands map[*wire.Msg]uint64
}

// resolveBoundGraphTypes allocates all type IDs a later lowerGraphFile call
// can request. The traversal mirrors the lowering order in emit_lower.go,
// emitgraph.go, body_ir.go and control.go; keeping it adjacent to those
// files makes drift visible in review. Missing entries are caught by the
// frozen internType fail-closed path.
func resolveBoundGraphTypes(bg *boundGraph, al *alloc.Allocator, editor *editorSnapshot, bs *loader.BuiltinSymbol, idx *ProjectIndex) {
	if bg == nil || bg.invalid {
		return
	}
	c := &graphCtx{alloc: al, editor: editor, bs: bs, idx: idx, unresolved: bg.unresolved,
		usedDerived: bg.derived,
		file:        bg.file, display: displayPath(bg.file), owner: bg.decl.Name, platform: bg.platform}
	for i := range bg.fields {
		f := &bg.fields[i]
		if operand := f.initialOperand(); operand != nil {
			c.resolveOperand(*operand)
		}
		effective := f.typSource
		if effective.Text == "" {
			effective.Text = f.typ
		}
		f.storageID = c.storageTypeIDFor(c.file, effective)
	}
	for _, f := range bg.functions {
		c.resolveFunctionTypes(f)
	}
	for _, f := range bg.listeners {
		c.resolveFunctionTypes(f)
	}
}

// preInternAssemblyFieldTypes interns derived func classes used by
// tuple/component field types before the type table is frozen, so
// assembly emission can reference the same derived IDs stock uses.
func preInternAssemblyFieldTypes(idx *ProjectIndex, al *alloc.Allocator, editor *editorSnapshot, bs *loader.BuiltinSymbol) {
	ctx := &graphCtx{alloc: al, editor: editor, bs: bs, idx: idx}
	for _, file := range idx.Order {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		ctx.file = file
		for i := range fi.Decls {
			d := &fi.Decls[i]
			if d.Kind != "tuple" && d.Kind != "component" {
				continue
			}
			for _, m := range d.Members {
				if (m.Kind != "tuple-field" && m.Kind != "field") || m.TypeNode == nil {
					continue
				}
				t := syntax.TypeAt(m.TypeNode, file)
				if _, isFunc := ctx.functionSignature(t); isFunc {
					if class := ctx.functionResultClass(t); class != "" {
						ctx.internType(class, "func", nil)
					}
				}
			}
		}
	}
}

func (c *graphCtx) resolveFunctionTypes(f *functionIR) {
	if f == nil {
		return
	}
	c.resolveBlock(f.body)
	f.paramIDs = make([]uint64, len(f.params))
	for i, p := range f.params {
		f.paramIDs[i] = c.storageTypeIDFor(c.file, syntax.SourceType{Text: p.Type, File: c.file, Node: p.TypeNode})
	}
	if f.eventID == nil {
		f.resultID = c.callableReturnID(f.result, retVoid)
	}
}

func (c *graphCtx) resolveBlock(block blockIR) {
	for _, stmt := range block {
		if stmt.assignment != nil {
			for i := range stmt.assignment.locals {
				c.resolveLocal(&stmt.assignment.locals[i])
			}
		}
		c.resolveStatement(stmt)
	}
}

func (c *graphCtx) resolveStatement(stmt statementIR) {
	switch {
	case stmt.local != nil:
		c.resolveLocal(stmt.local)
	case stmt.assignment != nil:
		c.resolveAssignment(*stmt.assignment)
	case stmt.call != nil:
		if !c.omitReleaseCall(stmt.call.target) {
			c.resolveCall(stmt.call)
		}
	case stmt.result != nil:
		c.resolveOperand(*stmt.result)
	case stmt.control != nil:
		c.resolveControl(*stmt.control)
	}
}

func (c *graphCtx) resolveLocal(ir *localIR) {
	c.resolveOperand(ir.value)
	file := ir.typ.File
	if file == "" {
		file = c.file
	}
	ir.storageID = c.storageTypeIDFor(file, ir.typ)
}

func (c *graphCtx) resolveAssignment(ir assignmentIR) {
	switch {
	case ir.call != nil:
		c.resolveCall(ir.call)
	case ir.index != nil:
		c.resolveOperand(ir.index.base)
		c.resolveOperand(ir.index.key)
		c.resolveOperand(ir.value)
	case ir.field != nil:
		c.resolveGraphFieldWrite(*ir.field, ir.value)
	case ir.property != nil:
		c.resolveOperand(ir.property.receiver)
		c.resolveOperand(ir.value)
	case ir.symbol != nil:
		c.resolveOperand(ir.value)
	}
}

func (c *graphCtx) resolveGraphFieldWrite(field graphFieldIR, value typedOperand) {
	c.resolveOperand(value)
	if field.self {
		return
	}
	c.resolveGraphFieldAddress(field)
}

func (c *graphCtx) resolveGraphFieldAddress(field graphFieldIR) {
	if field.receiver != nil {
		c.resolveOperand(*field.receiver)
		return
	}
	c.resolveRuntimeEntity("globalEntity")
}

func (c *graphCtx) resolveControl(ir controlIR) {
	if ir.kind == branchControl {
		for _, arm := range ir.arms {
			c.resolveBlock(arm.body)
			if !arm.valid {
				continue
			}
			c.resolveOperand(arm.condition)
		}
		return
	}
	c.resolveBlock(ir.body)
	for _, op := range ir.values {
		c.resolveOperand(op)
	}
}

func (c *graphCtx) resolveOperand(op typedOperand) {
	switch {
	case op.typeValue != nil:
		c.typeLiteralID(*op.typeValue)
	case op.property != nil:
		c.resolveOperand(op.property.receiver)
	case op.graphField != nil:
		c.resolveGraphFieldAddress(*op.graphField)
	case op.collectionRead != nil:
		c.resolveOperand(op.collectionRead.base)
		c.resolveOperand(op.collectionRead.key)
	case op.call != nil:
		c.resolveCall(op.call)
	case op.list != nil:
		for _, item := range op.list {
			c.resolveOperand(item)
		}
	case op.entries != nil:
		for _, pair := range op.entries {
			c.resolveOperand(pair.key)
			c.resolveOperand(pair.value)
		}
	case op.locString != nil:
		c.resolveOperand(op.locString.text)
		c.resolveOperand(op.locString.arguments)
	case op.functionValue != nil:
		if op.functionValue.receiver != nil {
			c.resolveOperand(*op.functionValue.receiver)
		}
	case op.entity != "":
		c.resolveRuntimeEntity(op.entity)
	case op.operator != nil:
		c.resolveOperator(*op.operator)
	}
}

func (c *graphCtx) resolveCall(ir *callIR) {
	if ir.indirect != nil {
		c.resolveOperand(*ir.indirect)
	} else if ir.target.GraphID != "" {
		if ir.receiver != nil {
			c.resolveOperand(*ir.receiver)
		} else {
			c.resolveRuntimeEntity("globalEntity")
		}
	}
	for _, op := range ir.operands {
		c.resolveOperand(op)
	}
	ir.resultID = c.callableReturnID(ir.result, retSub)
}

func (c *graphCtx) resolveOperator(op operatorIR) {
	c.resolveOperand(op.left)
	if op.not {
		return
	}
	c.resolveOperand(op.right)
	if op.concat {
		return
	}
	if op.binary.op == opArithmetic {
		// lowerBinary resolves the Number carrier after both operands.
		c.numberTypeID()
	}
}

func (c *graphCtx) resolveRuntimeEntity(name string) {
	if c.editor != nil {
		c.internType("runtime:"+name, "entity", nil)
	}
}
