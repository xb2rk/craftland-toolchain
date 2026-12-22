package compiler

import "craftland/compiler/internal/bind"

// Opcode aliases: the pinned values live in internal/bind (V2-3e-3b);
// these keep the established names in emit/parity code.
const (
	opSetLocalVarByIndex   = bind.OpSetLocalVarByIndex
	opGetLocalVarByIndex   = bind.OpGetLocalVarByIndex
	opBitwiseCommon        = bind.OpBitwiseCommon
	opProcessCtlIf         = bind.OpProcessCtlIf
	opProcessCtlReturn     = bind.OpProcessCtlReturn
	opCodeBlock            = bind.OpCodeBlock
	opInvokeLocalFunc      = bind.OpInvokeLocalFunc
	opCompare              = bind.OpCompare
	opArithmetic           = bind.OpArithmetic
	opNot                  = bind.OpNot
	opDefLocalVar          = bind.OpDefLocalVar
	opSetSelfGraphProperty = bind.OpSetSelfGraphProperty
	opGetSelfGraphProperty = bind.OpGetSelfGraphProperty
	opInvokeFunctionValue  = bind.OpInvokeFunctionValue
	opStartFunctionValue   = bind.OpStartFunctionValue
	opProcessCtlForIndex   = bind.OpProcessCtlForIndex
	opProcessCtlBreak      = bind.OpProcessCtlBreak
	opProcessCtlContinue   = bind.OpProcessCtlContinue
	opProcessCtlWhile      = bind.OpProcessCtlWhile
	opInvokeGraphFunc      = bind.OpInvokeGraphFunc
	opStartGraphFunc       = bind.OpStartGraphFunc
	opInvokeLocalFuncAsync = bind.OpInvokeLocalFuncAsync
	opProcessCtlForRange   = bind.OpProcessCtlForRange
	opSetGraphField        = bind.OpSetGraphField
	opGetGraphField        = bind.OpGetGraphField
	opThisEntity           = bind.OpThisEntity
	opGlobalEntity         = bind.OpGlobalEntity
	retVoid                = bind.RetVoid
	retSub                 = bind.RetSub
)
