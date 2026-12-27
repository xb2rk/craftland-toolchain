package dialect

// OpcodeName is the typed name of a pinned wire opcode. The numeric
// codes stay in the descriptor (data per compiler generation); the
// constants below give every literal call site compile-time spelling
// safety without hardcoding numbers in Go (R5.5, cf. V1 bind/opcodes.go
// numeric constants). Intrinsic names without a descriptor code
// (Connect, Math.fcc API names) also use this type: they are values,
// not constants, and OpcodeByName reports them as unpinned by design.
type OpcodeName string

func (n OpcodeName) String() string { return string(n) }

// Pinned descriptor opcodes. TestOpcodeConstantsMatchDescriptor locks
// this set against profiles.json: adding a descriptor opcode without
// a constant (or vice versa) fails the build.
const (
	OpSetLocalVarByIndex   OpcodeName = "OpSetLocalVarByIndex"
	OpGetLocalVarByIndex   OpcodeName = "OpGetLocalVarByIndex"
	OpBitwiseCommon        OpcodeName = "OpBitwiseCommon"
	OpBitwiseNot           OpcodeName = "OpBitwiseNot"
	OpProcessCtlIf         OpcodeName = "OpProcessCtlIf"
	OpProcessCtlForIndex   OpcodeName = "OpProcessCtlForIndex"
	OpProcessCtlBreak      OpcodeName = "OpProcessCtlBreak"
	OpProcessCtlContinue   OpcodeName = "OpProcessCtlContinue"
	OpProcessCtlReturn     OpcodeName = "OpProcessCtlReturn"
	OpProcessCtlWhile      OpcodeName = "OpProcessCtlWhile"
	OpCodeBlock            OpcodeName = "OpCodeBlock"
	OpInvokeGraphFunc      OpcodeName = "OpInvokeGraphFunc"
	OpStartGraphFunc       OpcodeName = "OpStartGraphFunc"
	OpInvokeLocalFunc      OpcodeName = "OpInvokeLocalFunc"
	OpInvokeLocalFuncAsync OpcodeName = "OpInvokeLocalFuncAsync"
	OpProcessCtlForRange   OpcodeName = "OpProcessCtlForRange"
	OpCompare              OpcodeName = "OpCompare"
	OpArithmetic           OpcodeName = "OpArithmetic"
	OpNot                  OpcodeName = "OpNot"
	OpSetGraphField        OpcodeName = "OpSetGraphField"
	OpGetGraphField        OpcodeName = "OpGetGraphField"
	OpDefLocalVar          OpcodeName = "OpDefLocalVar"
	OpSetSelfGraphProperty OpcodeName = "OpSetSelfGraphProperty"
	OpGetSelfGraphProperty OpcodeName = "OpGetSelfGraphProperty"
	OpThisEntity           OpcodeName = "OpThisEntity"
	OpGlobalEntity         OpcodeName = "OpGlobalEntity"
	InvokeFunctionValue    OpcodeName = "InvokeFunctionValue"
	StartFunctionValue     OpcodeName = "StartFunctionValue"
	ScalarInt              OpcodeName = "ScalarInt"
)

// IntrinsicConnect is the string-concatenation intrinsic name (V1
// bind/operators.go Connect). It has no descriptor opcode code and is
// emitted as an indirect invoke instead.
const IntrinsicConnect OpcodeName = "Connect"

// AllOpcodeNames returns every pinned descriptor opcode constant.
func AllOpcodeNames() []OpcodeName {
	return []OpcodeName{
		OpSetLocalVarByIndex, OpGetLocalVarByIndex, OpBitwiseCommon, OpBitwiseNot,
		OpProcessCtlIf, OpProcessCtlForIndex, OpProcessCtlBreak,
		OpProcessCtlContinue, OpProcessCtlReturn, OpProcessCtlWhile,
		OpCodeBlock, OpInvokeGraphFunc, OpStartGraphFunc,
		OpInvokeLocalFunc, OpInvokeLocalFuncAsync, OpProcessCtlForRange,
		OpCompare, OpArithmetic, OpNot, OpSetGraphField, OpGetGraphField,
		OpDefLocalVar, OpSetSelfGraphProperty, OpGetSelfGraphProperty,
		OpThisEntity, OpGlobalEntity,
		InvokeFunctionValue, StartFunctionValue, ScalarInt,
	}
}
