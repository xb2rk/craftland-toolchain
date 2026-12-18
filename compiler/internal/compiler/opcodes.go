package compiler

// OB56 FuncCaller opcode constants and return-type sentinels. These
// values are part of the pinned wire ABI (guarded by the dialect
// profile schema digest); they were previously scattered across the
// emit/control/project-call files.

const (
	opSetLocalVarByIndex   = 94
	opGetLocalVarByIndex   = 95
	opBitwiseCommon        = 117
	opProcessCtlIf         = 1001
	opProcessCtlReturn     = 1006
	opCodeBlock            = 1011
	opInvokeLocalFunc      = 1014
	opCompare              = 1060
	opArithmetic           = 1061
	opNot                  = 1065
	opDefLocalVar          = 2004
	opSetSelfGraphProperty = 2013
	opGetSelfGraphProperty = 2014
)

const (
	opInvokeFunctionValue  uint64 = 55
	opStartFunctionValue   uint64 = 56
	opProcessCtlForIndex   uint64 = 1002
	opProcessCtlBreak      uint64 = 1004
	opProcessCtlContinue   uint64 = 1005
	opProcessCtlWhile      uint64 = 1007
	opInvokeGraphFunc      uint64 = 1012
	opStartGraphFunc       uint64 = 1013
	opInvokeLocalFuncAsync uint64 = 1015
	opProcessCtlForRange   uint64 = 1020
	opSetGraphField        uint64 = 2002
	opGetGraphField        uint64 = 2003
	opThisEntity           uint64 = 10000
	opGlobalEntity         uint64 = 10002
)

const (
	retVoid = uint64(18446744073709551615) // -1
	retSub  = uint64(18446744073709551614) // -2 marker in dumps
)
