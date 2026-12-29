package dialect

import "fmt"

// Opcode is the typed handle for one pinned FuncCaller opcode in
// the OB56 wire ABI. Numeric codes live only in opcodeTable below;
// emit resolves handles through Code and never writes the numbers
// itself (the values were scattered literals in V1's bind files
// before opcodes.go collected them).
//
// Declaration order is load-bearing in the same way as
// BuiltinType: the table must carry exactly one row per handle in
// this order, and init panics on any drift. Grouping follows the
// call families emit builds: locals, bitwise, control flow, block,
// invocation, comparison/arithmetic, graph properties, entities.
type Opcode uint16

const (
	OpcodeNone Opcode = iota
	OpSetLocalVarByIndex
	OpGetLocalVarByIndex
	OpBitwiseCommon
	OpBitwiseNot
	OpProcessCtlIf
	OpProcessCtlForIndex
	OpProcessCtlBreak
	OpProcessCtlContinue
	OpProcessCtlReturn
	OpProcessCtlWhile
	OpCodeBlock
	OpInvokeGraphFunc
	OpStartGraphFunc
	OpInvokeLocalFunc
	OpInvokeLocalFuncAsync
	OpInvokeFunctionValue
	OpStartFunctionValue
	OpProcessCtlForRange
	OpCompare
	OpArithmetic
	OpNot
	OpSetGraphField
	OpGetGraphField
	OpDefLocalVar
	OpSetSelfGraphProperty
	OpGetSelfGraphProperty
	OpThisEntity
	OpGlobalEntity
)

// Return-type sentinels in the FuncCaller return-type field:
// -1 (void) and the -2 sub-result marker, pinned as uint64 in V1
// bind/opcodes.go. They are domain sentinels, not IDs (see
// ID.IsReturnSentinel); emit converts via ID.Uint64 at the wire
// boundary. They sit beside the opcode table because emit
// writes them into the same caller messages.
const (
	RetVoid ID = -1
	RetSub  ID = -2
)

// opcodeRow is the single fact row for one opcode: its pinned
// wire code, stock name, optional irregular caller spelling, and
// whether emit depends on it (the required set is derived from
// this flag, never listed twice).
type opcodeRow struct {
	Op       Opcode
	Name     string
	Code     uint64
	Required bool
	// Caller is the FuncCaller name when it is not the computed
	// default "Invoke "+Name. Empty means default.
	Caller string
}

// opcodeTable is the OB56 opcode registry in Opcode declaration
// order. Codes are transcribed from V1 bind/opcodes.go; the one
// V3-only row (BitwiseNot) is flagged at its row. Names are the
// stock classification spellings — note Set/GetGraphProperty and
// ProcessCtlForLoopRange, where stock names differ from the
// handle names both archives used.
var opcodeTable = []opcodeRow{
	{Op: OpSetLocalVarByIndex, Name: "SetLocalVarByIndex", Code: 94, Required: true},
	{Op: OpGetLocalVarByIndex, Name: "GetLocalVarByIndex", Code: 95, Required: true},
	{Op: OpBitwiseCommon, Name: "BitwiseCommon", Code: 117, Required: true},
	// BitwiseNot: stock-confirmed Phase 6 (lab S005 output
	// carries type=118 "Invoke BitwiseNot"; fresh stock probes
	// reject ~ on int64/float). V1's binder wrongly rejected ~.
	{Op: OpBitwiseNot, Name: "BitwiseNot", Code: 118, Required: true},
	{Op: OpProcessCtlIf, Name: "ProcessCtlIf", Code: 1001, Required: true},
	{Op: OpProcessCtlForIndex, Name: "ProcessCtlForIndex", Code: 1002, Required: true},
	{Op: OpProcessCtlBreak, Name: "ProcessCtlBreak", Code: 1004, Required: true},
	{Op: OpProcessCtlContinue, Name: "ProcessCtlContinue", Code: 1005, Required: true},
	{Op: OpProcessCtlReturn, Name: "ProcessCtlReturn", Code: 1006, Required: true},
	{Op: OpProcessCtlWhile, Name: "ProcessCtlWhile", Code: 1007, Required: true},
	{Op: OpCodeBlock, Name: "CodeBlock", Code: 1011, Required: true, Caller: "CodeBlock"},
	{Op: OpInvokeGraphFunc, Name: "InvokeGraphFunc", Code: 1012, Required: true},
	{Op: OpStartGraphFunc, Name: "StartGraphFunc", Code: 1013},
	{Op: OpInvokeLocalFunc, Name: "InvokeLocalFunc", Code: 1014, Required: true},
	{Op: OpInvokeLocalFuncAsync, Name: "InvokeLocalFuncAsync", Code: 1015},
	{Op: OpInvokeFunctionValue, Name: "InvokeFunctionValue", Code: 55},
	{Op: OpStartFunctionValue, Name: "StartFunctionValue", Code: 56},
	{Op: OpProcessCtlForRange, Name: "ProcessCtlForLoopRange", Code: 1020, Required: true},
	{Op: OpCompare, Name: "Compare", Code: 1060, Required: true},
	{Op: OpArithmetic, Name: "Arithmetic", Code: 1061, Required: true},
	{Op: OpNot, Name: "Not", Code: 1065},
	{Op: OpSetGraphField, Name: "SetGraphProperty", Code: 2002},
	{Op: OpGetGraphField, Name: "GetGraphProperty", Code: 2003},
	{Op: OpDefLocalVar, Name: "DefLocalVar", Code: 2004, Required: true},
	{Op: OpSetSelfGraphProperty, Name: "SetSelfGraphProperty", Code: 2013, Required: true},
	{Op: OpGetSelfGraphProperty, Name: "GetSelfGraphProperty", Code: 2014, Required: true},
	{Op: OpThisEntity, Name: "ThisEntity", Code: 10000},
	{Op: OpGlobalEntity, Name: "GlobalEntity", Code: 10002, Required: true, Caller: "Invoke GetGlobalEntity"},
}

var opcodeByHandle = map[Opcode]opcodeRow{}

// init indexes the table and fails fast on programmer error,
// mirroring the carrier table: a missing, duplicate, or
// out-of-order row must surface at load, not as a lookup miss in
// a project compile.
func init() {
	seenName := map[string]bool{}
	seenCode := map[uint64]bool{}
	for i, row := range opcodeTable {
		want := Opcode(i + 1) // OpcodeNone occupies 0.
		if row.Op != want {
			panic(fmt.Sprintf("dialect: opcodeTable[%d] Op = %d, want %d (table order must match Opcode declaration order)", i, row.Op, want))
		}
		if row.Name == "" {
			panic(fmt.Sprintf("dialect: opcodeTable[%d] has empty Name", i))
		}
		if seenName[row.Name] {
			panic(fmt.Sprintf("dialect: duplicate opcode name %q", row.Name))
		}
		if seenCode[row.Code] {
			panic(fmt.Sprintf("dialect: duplicate opcode code %d", row.Code))
		}
		seenName[row.Name] = true
		seenCode[row.Code] = true
		opcodeByHandle[row.Op] = row
	}
}

// AllOpcodes returns every opcode handle in declaration order.
func AllOpcodes() []Opcode {
	out := make([]Opcode, 0, len(opcodeTable))
	for _, row := range opcodeTable {
		out = append(out, row.Op)
	}
	return out
}

// RequiredOpcodes returns the opcodes emit depends on, derived
// from the table's Required flags in declaration order. A
// required opcode missing from the table is impossible by
// construction; renumbering one fails the pin test, not a
// downstream compile.
func RequiredOpcodes() []Opcode {
	out := make([]Opcode, 0, len(opcodeTable))
	for _, row := range opcodeTable {
		if row.Required {
			out = append(out, row.Op)
		}
	}
	return out
}

// Code returns the pinned wire code for o. The boolean is false
// for OpcodeNone and out-of-range handles — emit must treat that
// as an internal error, never substitute a number.
func (o Opcode) Code() (uint64, bool) {
	row, ok := opcodeByHandle[o]
	return row.Code, ok
}

// Name returns the stock classification spelling of o, or "" for
// OpcodeNone/out-of-range handles.
func (o Opcode) Name() string {
	row, ok := opcodeByHandle[o]
	if !ok {
		return ""
	}
	return row.Name
}

// CallerName returns the FuncCaller display name stock writes
// for o: "Invoke "+Name unless the row pins an irregular
// spelling (CodeBlock, GetGlobalEntity). Empty for
// OpcodeNone/out-of-range handles.
func (o Opcode) CallerName() string {
	row, ok := opcodeByHandle[o]
	if !ok {
		return ""
	}
	if row.Caller != "" {
		return row.Caller
	}
	return "Invoke " + row.Name
}
