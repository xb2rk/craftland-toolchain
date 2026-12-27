package emit

import (
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/ir"
)

// binaryWire resolves the wire opcode name and selector for a binary value:
// the IR-resolved facts win when present in the descriptor; otherwise the
// legacy per-operator tables apply (manually built IR in tests). Indirect
// names (Connect, Math.fcc intrinsics) have no descriptor opcode and fall
// back to the legacy arithmetic/compare tables until their mirror IDs are
// wired through session in G6.4. A descriptor-style name (Op-prefixed)
// missing from the pinned descriptor is drift, not an intrinsic: it
// fails closed with a diagnostic instead of silently falling back.
func (e *emitter) binaryWire(bv *ir.BinaryValue) (dialect.OpcodeName, int64) {
	if bv == nil {
		return dialect.OpArithmetic, 1
	}
	if bv.Opcode != "" {
		name := dialect.OpcodeName(bv.Opcode)
		if _, ok := e.lookup.OpcodeByName(name); ok {
			return name, int64(bv.Selector)
		}
		if strings.HasPrefix(bv.Opcode, "Op") {
			_ = e.diags.Add(contract.Diagnostic{
				Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: "emit: IR opcode " + bv.Opcode + " not in pinned descriptor",
			})
		}
	}
	if isCompare(bv.Op) {
		return dialect.OpCompare, compareSelector(bv.Op)
	}
	return dialect.OpArithmetic, arithmeticSelector(bv.Op)
}

func arithmeticSelector(op ir.BinaryOp) int64 {
	switch op {
	case ir.BinAdd:
		return 1
	case ir.BinSub:
		return 2
	case ir.BinMul:
		return 3
	case ir.BinDiv:
		return 4
	case ir.BinMod:
		return 5
	}
	return 1
}

func compareSelector(op ir.BinaryOp) int64 {
	switch op {
	case ir.BinLt:
		return 1
	case ir.BinLe:
		return 2
	case ir.BinGe:
		return 3
	case ir.BinGt:
		return 4
	case ir.BinEq:
		return 5
	case ir.BinNeq:
		return 6
	case ir.BinLogAnd:
		return 7
	case ir.BinLogOr:
		return 8
	}
	return 5
}

func isCompare(op ir.BinaryOp) bool {
	return op >= ir.BinEq && op <= ir.BinLogOr
}

func (e *emitter) zeroVarValue(m *contract.WireMessage, typeName string) {
	// Carrier-specific zero via the pinned descriptor (V1 carrier.go):
	// boxed int64 zero is IsInt64 alone (f17 omitted at zero), vector
	// and BigFloat zeros are present-but-empty payload fields (all
	// zero components dropped), never a bare IntValue(0) and never an
	// entirely empty VarValue (which the codec would skip).
	switch typeName {
	case "bool":
		e.set(m, "VarValue", "BoolValue", contract.IntVal(0))
	case "string":
		e.set(m, "VarValue", "StringValue", contract.StrVal(""))
	case "float", "Number":
		e.set(m, "VarValue", "FloatValue", contract.FloatVal(0))
	case "int64":
		e.set(m, "VarValue", "IsInt64", contract.IntVal(1))
	case "Vector2", "Vector3", "Quaternion", "BigFloat":
		field := typeName + "Value"
		if no := e.no("VarValue", field); no != 0 {
			m.Fields = append(m.Fields, contract.Field{No: no, Value: contract.BytesVal(nil)})
		}
	default:
		e.set(m, "VarValue", "IntValue", contract.IntVal(0))
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
