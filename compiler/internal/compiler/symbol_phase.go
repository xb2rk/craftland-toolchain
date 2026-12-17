package compiler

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
	hasInit        bool
	bound          bool
	compatible     bool
	value          typedOperand
}

type boundGraph struct {
	file       string
	decl       *Decl
	gid        string
	platform   string
	invalid    bool
	fields     []boundGraphField
	functions  []*functionIR
	listeners  []*functionIR
	facts      *graphFacts
	unresolved map[string]bool
	derived    map[string]derivedType
}

// resolveBoundGraphTypes allocates all type IDs a later lowerGraphFile call
// can request. The traversal mirrors the lowering order in emit_lower.go,
// emitgraph.go, body_ir.go and control.go; keeping it adjacent to those
// files makes drift visible in review. Missing entries are caught by the
// frozen internType fail-closed path.
func resolveBoundGraphTypes(bg *boundGraph, alloc *allocResult, bs *builtinSymbol, idx *ProjectIndex) {
	if bg == nil || bg.invalid {
		return
	}
	c := &graphCtx{alloc: alloc, bs: bs, idx: idx, unresolved: map[string]bool{},
		usedDerived: bg.derived,
		file:        bg.file, display: displayPath(bg.file), owner: bg.decl.Name, platform: bg.platform}
	for _, f := range bg.fields {
		c.resolveGraphFieldDefault(f)
		c.storageTypeID(f.typ)
	}
	for _, f := range bg.functions {
		c.resolveFunctionTypes(f)
	}
	for _, f := range bg.listeners {
		c.resolveFunctionTypes(f)
	}
}

func (c *graphCtx) resolveGraphFieldDefault(f boundGraphField) {
	if !f.hasInit {
		return
	}
	if f.bound && !f.value.isNil && f.compatible {
		c.resolveOperand(f.value)
	}
}

func (c *graphCtx) resolveFunctionTypes(f *functionIR) {
	if f == nil {
		return
	}
	c.resolveBlock(f.body)
	for _, p := range f.params {
		c.storageTypeID(p.Type)
	}
	if f.eventID == nil && f.result.text != "" {
		c.resolveReturnType(f.result)
	}
}

func (c *graphCtx) resolveBlock(block blockIR) {
	for _, stmt := range block {
		if stmt.assignment != nil {
			for _, local := range stmt.assignment.locals {
				c.resolveLocal(local)
			}
		}
		c.resolveStatement(stmt)
	}
}

func (c *graphCtx) resolveStatement(stmt statementIR) {
	switch {
	case stmt.local != nil:
		c.resolveLocal(*stmt.local)
	case stmt.assignment != nil:
		c.resolveAssignment(*stmt.assignment)
	case stmt.call != nil:
		if !c.omitReleaseCall(stmt.call.target) {
			c.resolveCall(*stmt.call)
		}
	case stmt.result != nil:
		c.resolveOperand(*stmt.result)
	case stmt.control != nil:
		c.resolveControl(*stmt.control)
	}
}

func (c *graphCtx) resolveLocal(ir localIR) {
	c.resolveOperand(ir.value)
	file := ir.typ.file
	if file == "" {
		file = c.file
	}
	c.storageTypeIDAt(file, ir.typ.text)
}

func (c *graphCtx) resolveAssignment(ir assignmentIR) {
	switch {
	case ir.call != nil:
		c.resolveCall(*ir.call)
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
	case op.property != nil:
		c.resolveOperand(op.property.receiver)
	case op.graphField != nil:
		c.resolveGraphFieldAddress(*op.graphField)
	case op.collectionRead != nil:
		c.resolveOperand(op.collectionRead.base)
		c.resolveOperand(op.collectionRead.key)
	case op.call != nil:
		c.resolveCall(*op.call)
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

func (c *graphCtx) resolveCall(ir callIR) {
	if ir.indirect != nil {
		c.resolveOperand(*ir.indirect)
	} else if ir.target.graphID != "" {
		if ir.receiver != nil {
			c.resolveOperand(*ir.receiver)
		} else {
			c.resolveRuntimeEntity("globalEntity")
		}
	}
	for _, op := range ir.operands {
		c.resolveOperand(op)
	}
	if ir.target.result != "" && !(ir.target.builtin && ir.mode != callExpression) {
		c.resolveReturnType(sourceType{text: ir.target.result, file: ir.target.file, node: ir.target.resultType})
	}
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
		c.typeID("Number")
	}
}

func (c *graphCtx) resolveRuntimeEntity(name string) {
	if c.alloc.editor != nil {
		c.internType("runtime:"+name, "entity", nil)
	}
}

// resolveReturnType mirrors returnTypeID without building a message.
func (c *graphCtx) resolveReturnType(t sourceType) {
	file, typ := t.file, t.text
	if typ == "Property" {
		return
	}
	if _, id := c.projectEnumType(file, typ); id != 0 {
		return
	}
	if c.alloc.editor != nil {
		if id := c.alloc.editor.types[typ]; c.alloc.editor.enumTypes[id] == typ && id != 0 {
			return
		}
		if key := entityReturnClass(typ, c.bs, c.alloc.editor); key != "" {
			c.internType(key, "entity", nil)
			return
		}
		if key := c.functionResultClass(t); key != "" {
			c.internType(key, "func", nil)
			return
		}
	}
	if c.builtinEnumStorage(file, typ) != 0 {
		return
	}
	c.storageTypeIDAt(file, typ)
}
