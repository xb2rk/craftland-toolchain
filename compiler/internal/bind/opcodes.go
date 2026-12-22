package bind

// OB56 FuncCaller opcode constants and return-type sentinels. These
// values are part of the pinned wire ABI (guarded by the dialect
// profile schema digest); they were previously scattered across the
// emit/control/project-call files.

const (
	OpSetLocalVarByIndex   = 94
	OpGetLocalVarByIndex   = 95
	OpBitwiseCommon        = 117
	OpProcessCtlIf         = 1001
	OpProcessCtlReturn     = 1006
	OpCodeBlock            = 1011
	OpInvokeLocalFunc      = 1014
	OpCompare              = 1060
	OpArithmetic           = 1061
	OpNot                  = 1065
	OpDefLocalVar          = 2004
	OpSetSelfGraphProperty = 2013
	OpGetSelfGraphProperty = 2014
)

const (
	OpInvokeFunctionValue  uint64 = 55
	OpStartFunctionValue   uint64 = 56
	OpProcessCtlForIndex   uint64 = 1002
	OpProcessCtlBreak      uint64 = 1004
	OpProcessCtlContinue   uint64 = 1005
	OpProcessCtlWhile      uint64 = 1007
	OpInvokeGraphFunc      uint64 = 1012
	OpStartGraphFunc       uint64 = 1013
	OpInvokeLocalFuncAsync uint64 = 1015
	OpProcessCtlForRange   uint64 = 1020
	OpSetGraphField        uint64 = 2002
	OpGetGraphField        uint64 = 2003
	OpThisEntity           uint64 = 10000
	OpGlobalEntity         uint64 = 10002
)

const (
	RetVoid = uint64(18446744073709551615) // -1
	RetSub  = uint64(18446744073709551614) // -2 marker in dumps
)
