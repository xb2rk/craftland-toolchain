package ir

import (
	"strings"

	"craftland/compiler/internal/alloc"
)

// InputReceiver returns the explicit receiver operand of a call, when
// the call is indirect or method-shaped.
func (ir CallIR) InputReceiver() *TypedOperand {
	if ir.Indirect != nil {
		return ir.Indirect
	}
	return ir.Receiver
}

// InputPrefix returns the operands evaluated before args (the receiver
// operand when present), matching bind order.
func (ir CallIR) InputPrefix(args []TypedOperand) []TypedOperand {
	if receiver := ir.InputReceiver(); receiver != nil {
		return append([]TypedOperand{*receiver}, args...)
	}
	return args
}

// OutputDeclarations yields the out-parameter operands spelled inside
// op, in evaluation order. Outputs become visible after evaluating
// the call's input operands.
func (op TypedOperand) OutputDeclarations() func(func(TypedOperand) bool) {
	return func(yield func(TypedOperand) bool) { op.walkOutputDeclarations(yield) }
}

func (op TypedOperand) walkOutputDeclarations(yield func(TypedOperand) bool) bool {
	visit := func(children ...TypedOperand) bool {
		for _, child := range children {
			if !child.walkOutputDeclarations(yield) {
				return false
			}
		}
		return true
	}
	switch {
	case op.Call != nil:
		ir := op.Call
		receiver := ir.InputReceiver()
		if receiver != nil && !visit(*receiver) || !visit(ir.Operands...) {
			return false
		}
		for _, arg := range ir.Operands {
			if arg.OutName != "" && !yield(arg) {
				return false
			}
		}
	case op.Operator != nil:
		return visit(op.Operator.Left, op.Operator.Right)
	case op.Property != nil:
		return visit(op.Property.Receiver)
	case op.GraphField != nil && op.GraphField.Receiver != nil:
		return visit(*op.GraphField.Receiver)
	case op.CollectionRead != nil:
		return visit(op.CollectionRead.Base, op.CollectionRead.Key)
	case op.FunctionValue != nil && op.FunctionValue.Receiver != nil:
		return visit(*op.FunctionValue.Receiver)
	case op.LocString != nil:
		return visit(op.LocString.Text, op.LocString.Arguments)
	case op.List != nil:
		return visit(op.List...)
	case op.Entries != nil:
		for _, entry := range op.Entries {
			if !visit(entry.Key, entry.Value) {
				return false
			}
		}
	}
	return true
}

// HasRuntimeValue reports whether the operand carries a runtime value
// (symbol, call, property, graph field, collection read, operator or
// entity reference) as opposed to a pure literal.
func (v TypedOperand) HasRuntimeValue() bool {
	return v.Symbol.Kind != 0 || v.Call != nil || v.Property != nil || v.GraphField != nil ||
		v.CollectionRead != nil || v.Operator != nil || v.Entity != ""
}

// IsEntity reports whether the operand's type (or its enum base) is an
// entity type. The string check mirrors the compiler-side isEntity
// helper exactly.
func (v TypedOperand) IsEntity() bool {
	return isEntityType(v.Typ) || v.Enum != nil && isEntityType(v.EnumBase)
}

func isEntityType(typ string) bool {
	return typ == "entity" || (strings.HasPrefix(typ, "entity<") && strings.HasSuffix(typ, ">"))
}

// RecordComponents folds every component type ID named by this literal
// (and its parts) into the facts table.
func (value TypeLiteral) RecordComponents(facts *alloc.Facts) {
	if value.Component != 0 {
		facts.Components[value.Component] = true
	}
	for _, part := range value.Parts {
		part.RecordComponents(facts)
	}
}
