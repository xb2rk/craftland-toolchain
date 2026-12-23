package bind

import (
	"craftland/compiler/internal/alloc"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Deterministic symbol phase for graph files.
//
// Binding runs first for every .fcg file and produces BoundGraph values.
// resolveBoundGraphTypes then replays the type-resolution order that the
// lowering pass would use, so every derived/runtime type ID is allocated
// exactly once, in canonical file order, before any worker lowers a graph.
// After freezeTypes, lowering only reads the immutable table; a missing
// request is a compiler bug reported as a fail-closed diagnostic instead of
// an order-dependent allocation.

// resolveBoundGraphTypes allocates all type IDs a later lowerGraphFile call
// can request. The traversal mirrors the lowering order in emit_lower.go,
// emitgraph.go, body_ir.go and control.go; keeping it adjacent to those
// files makes drift visible in review. Missing entries are caught by the
// frozen internType fail-closed path.
func ResolveBoundGraphTypes(bg *BoundGraph, al *alloc.Allocator, editor *loader.EditorSnapshot, bs *loader.BuiltinSymbol, idx *Index) {
	if bg == nil || bg.Invalid {
		return
	}
	c := &GraphCtx{Alloc: al, Editor: editor, BS: bs, Idx: idx, Opcodes: idx.opcodes(), Carriers: idx.Carriers, Unresolved: bg.Unresolved,
		UsedDerived: bg.Derived,
		File:        bg.File, Display: displayPath(bg.File), Owner: bg.Decl.Name, Platform: bg.Platform}
	for i := range bg.Fields {
		f := &bg.Fields[i]
		if operand := f.initialOperand(); operand != nil {
			c.resolveOperand(*operand)
		}
		effective := f.TypSource
		if effective.Text == "" {
			effective.Text = f.Typ
		}
		f.StorageID = c.storageTypeIDFor(c.File, effective)
	}
	for _, f := range bg.Functions {
		c.resolveFunctionTypes(f)
	}
	for _, f := range bg.Listeners {
		c.resolveFunctionTypes(f)
	}
}

// preInternAssemblyFieldTypes interns derived func classes used by
// tuple/component field types before the type table is frozen, so
// assembly emission can reference the same derived IDs stock uses.
func PreInternAssemblyFieldTypes(idx *Index, al *alloc.Allocator, editor *loader.EditorSnapshot, bs *loader.BuiltinSymbol) {
	ctx := &GraphCtx{Alloc: al, Editor: editor, BS: bs, Idx: idx, Opcodes: idx.opcodes(), Carriers: idx.Carriers}
	for _, file := range idx.Order {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		ctx.File = file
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
					if class := ctx.FunctionResultClass(t); class != "" {
						ctx.internType(class, "func", nil)
					}
				}
			}
		}
	}
}

func (c *GraphCtx) resolveFunctionTypes(f *irpkg.FunctionIR) {
	if f == nil {
		return
	}
	c.resolveBlock(f.Body)
	f.ParamIDs = make([]uint64, len(f.Params))
	for i, p := range f.Params {
		f.ParamIDs[i] = c.storageTypeIDFor(c.File, syntax.SourceType{Text: p.Type, File: c.File, Node: p.TypeNode})
	}
	if f.EventID == nil {
		f.ResultID = c.callableReturnID(f.Result, RetVoid)
	}
}

func (c *GraphCtx) resolveBlock(block irpkg.Block) {
	for _, stmt := range block {
		if stmt.Assignment != nil {
			for i := range stmt.Assignment.Locals {
				c.resolveLocal(&stmt.Assignment.Locals[i])
			}
		}
		c.resolveStatement(stmt)
	}
}

func (c *GraphCtx) resolveStatement(stmt irpkg.StatementIR) {
	switch {
	case stmt.Local != nil:
		c.resolveLocal(stmt.Local)
	case stmt.Assignment != nil:
		c.resolveAssignment(*stmt.Assignment)
	case stmt.Call != nil:
		if !c.omitReleaseCall(stmt.Call.Target) {
			c.resolveCall(stmt.Call)
		}
	case stmt.Result != nil:
		c.resolveOperand(*stmt.Result)
	case stmt.Control != nil:
		c.resolveControl(*stmt.Control)
	}
}

func (c *GraphCtx) resolveLocal(ir *irpkg.LocalIR) {
	c.resolveOperand(ir.Value)
	file := ir.Type.File
	if file == "" {
		file = c.File
	}
	ir.StorageID = c.storageTypeIDFor(file, ir.Type)
}

func (c *GraphCtx) resolveAssignment(ir irpkg.AssignmentIR) {
	switch {
	case ir.Call != nil:
		c.resolveCall(ir.Call)
	case ir.Index != nil:
		c.resolveOperand(ir.Index.Base)
		c.resolveOperand(ir.Index.Key)
		c.resolveOperand(ir.Value)
	case ir.Field != nil:
		c.resolveGraphFieldWrite(*ir.Field, ir.Value)
	case ir.Property != nil:
		c.resolveOperand(ir.Property.Receiver)
		c.resolveOperand(ir.Value)
	case ir.Symbol != nil:
		c.resolveOperand(ir.Value)
	}
}

func (c *GraphCtx) resolveGraphFieldWrite(field irpkg.GraphFieldIR, value irpkg.TypedOperand) {
	c.resolveOperand(value)
	if field.Self {
		return
	}
	c.resolveGraphFieldAddress(field)
}

func (c *GraphCtx) resolveGraphFieldAddress(field irpkg.GraphFieldIR) {
	if field.Receiver != nil {
		c.resolveOperand(*field.Receiver)
		return
	}
	c.resolveRuntimeEntity("globalEntity")
}

func (c *GraphCtx) resolveControl(ir irpkg.ControlIR) {
	if ir.Kind == irpkg.BranchControl {
		for _, arm := range ir.Arms {
			c.resolveBlock(arm.Body)
			if !arm.Valid {
				continue
			}
			c.resolveOperand(arm.Condition)
		}
		return
	}
	c.resolveBlock(ir.Body)
	for _, op := range ir.Values {
		c.resolveOperand(op)
	}
}

func (c *GraphCtx) resolveOperand(op irpkg.TypedOperand) {
	switch {
	case op.TypeValue != nil:
		c.typeLiteralID(*op.TypeValue)
	case op.Property != nil:
		c.resolveOperand(op.Property.Receiver)
	case op.GraphField != nil:
		c.resolveGraphFieldAddress(*op.GraphField)
	case op.CollectionRead != nil:
		c.resolveOperand(op.CollectionRead.Base)
		c.resolveOperand(op.CollectionRead.Key)
	case op.Call != nil:
		c.resolveCall(op.Call)
	case op.List != nil:
		for _, item := range op.List {
			c.resolveOperand(item)
		}
	case op.Entries != nil:
		for _, pair := range op.Entries {
			c.resolveOperand(pair.Key)
			c.resolveOperand(pair.Value)
		}
	case op.LocString != nil:
		c.resolveOperand(op.LocString.Text)
		c.resolveOperand(op.LocString.Arguments)
	case op.FunctionValue != nil:
		if op.FunctionValue.Receiver != nil {
			c.resolveOperand(*op.FunctionValue.Receiver)
		}
	case op.Entity != "":
		c.resolveRuntimeEntity(op.Entity)
	case op.Operator != nil:
		c.resolveOperator(*op.Operator)
	}
}

func (c *GraphCtx) resolveCall(ir *irpkg.CallIR) {
	if ir.Indirect != nil {
		c.resolveOperand(*ir.Indirect)
	} else if ir.Target.GraphID != "" {
		if ir.Receiver != nil {
			c.resolveOperand(*ir.Receiver)
		} else {
			c.resolveRuntimeEntity("globalEntity")
		}
	}
	for _, op := range ir.Operands {
		c.resolveOperand(op)
	}
	ir.ResultID = c.callableReturnID(ir.Result, RetSub)
}

func (c *GraphCtx) resolveOperator(op irpkg.OperatorIR) {
	c.resolveOperand(op.Left)
	if op.Not {
		return
	}
	c.resolveOperand(op.Right)
	if op.Concat {
		return
	}
	if op.Binary.Op == c.Opcodes.Arithmetic {
		// lowerBinary resolves the Number carrier after both operands.
		c.numberTypeID()
	}
}

func (c *GraphCtx) resolveRuntimeEntity(name string) {
	if c.Editor != nil {
		c.internType("runtime:"+name, "entity", nil)
	}
}
