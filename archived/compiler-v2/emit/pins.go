package emit

import (
	"fmt"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
)

// Pinned scalar carrier IDs (V1 emit/validate.go pins, mirror BuiltinSymbol).
var pinnedCarriers = map[string]uint64{
	"bool": 2, "int": 3, "float": 4, "string": 5, "Vector3": 6, "Vector2": 159,
}

// requiredOpcodes are the wire opcodes emit depends on; absence is drift.
var requiredOpcodes = []dialect.OpcodeName{
	dialect.OpArithmetic, dialect.OpCompare, dialect.OpBitwiseCommon, dialect.OpCodeBlock,
	dialect.OpProcessCtlForIndex, dialect.OpProcessCtlForRange, dialect.OpProcessCtlIf,
	dialect.OpProcessCtlWhile, dialect.OpProcessCtlReturn, dialect.OpProcessCtlBreak,
	dialect.OpProcessCtlContinue, dialect.OpDefLocalVar,
	dialect.OpSetLocalVarByIndex, dialect.OpGetLocalVarByIndex,
	dialect.OpSetSelfGraphProperty, dialect.OpGetSelfGraphProperty,
	dialect.OpInvokeLocalFunc, dialect.OpInvokeGraphFunc, dialect.OpGlobalEntity,
}

// ValidatePins fails closed when the pinned descriptor drifts from the
// stock scalar/opcode pins emit was built against.
func ValidatePins(lookup *dialect.Lookup) []contract.Diagnostic {
	c := &diag.Collector{}
	if lookup == nil {
		_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseEmit, Message: "emit: nil dialect lookup"})
		return c.Sorted()
	}
	for name, want := range pinnedCarriers {
		cs, ok := lookup.CarrierByName(name)
		if !ok || uint64(cs.ID) != want {
			_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: fmt.Sprintf("emit: carrier pin drift for %s: got %v want %d", name, cs.ID, want)})
		}
	}
	for _, name := range requiredOpcodes {
		if _, ok := lookup.OpcodeByName(name); !ok {
			_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
				Phase: contract.PhaseEmit, Message: "emit: missing pinned opcode " + string(name)})
		}
	}
	return c.Sorted()
}
