package bind

import (
	"fmt"

	"craftland/compiler/internal/dialect"
)

// OpcodeTable holds the FuncCaller opcode values for one compiler
// generation. Values are data from the dialect descriptor
// (Descriptor.Opcodes), never constants in this package: a new
// generation renumbers opcodes by descriptor alone. Field names
// mirror the descriptor keys exactly.
type OpcodeTable struct {
	SetLocalVarByIndex   uint64
	GetLocalVarByIndex   uint64
	BitwiseCommon        uint64
	ProcessCtlIf         uint64
	ProcessCtlReturn     uint64
	CodeBlock            uint64
	InvokeLocalFunc      uint64
	Compare              uint64
	Arithmetic           uint64
	Not                  uint64
	DefLocalVar          uint64
	SetSelfGraphProperty uint64
	GetSelfGraphProperty uint64

	InvokeFunctionValue  uint64
	StartFunctionValue   uint64
	ProcessCtlForIndex   uint64
	ProcessCtlBreak      uint64
	ProcessCtlContinue   uint64
	ProcessCtlWhile      uint64
	InvokeGraphFunc      uint64
	StartGraphFunc       uint64
	InvokeLocalFuncAsync uint64
	ProcessCtlForRange   uint64
	SetGraphField        uint64
	GetGraphField        uint64
	ThisEntity           uint64
	GlobalEntity         uint64
}

// OpcodesForDescriptor builds the table for one reviewed descriptor.
// A missing key is an error: silently emitting opcode 0 would corrupt
// output instead of failing closed at load time.
func OpcodesForDescriptor(d *dialect.Descriptor) (OpcodeTable, error) {
	if d == nil {
		return DefaultOpcodeTable(), nil
	}
	if d.Opcodes == nil {
		return OpcodeTable{}, fmt.Errorf("bind: descriptor %q has no opcode table", d.ID)
	}
	get := func(name string) (uint64, error) {
		v, ok := d.Opcodes[name]
		if !ok {
			return 0, fmt.Errorf("bind: descriptor %q missing opcode %q", d.ID, name)
		}
		return v, nil
	}
	var t OpcodeTable
	var err error
	assign := func(dst *uint64, name string) {
		if err != nil {
			return
		}
		*dst, err = get(name)
	}
	assign(&t.SetLocalVarByIndex, "SetLocalVarByIndex")
	assign(&t.GetLocalVarByIndex, "GetLocalVarByIndex")
	assign(&t.BitwiseCommon, "BitwiseCommon")
	assign(&t.ProcessCtlIf, "ProcessCtlIf")
	assign(&t.ProcessCtlReturn, "ProcessCtlReturn")
	assign(&t.CodeBlock, "CodeBlock")
	assign(&t.InvokeLocalFunc, "InvokeLocalFunc")
	assign(&t.Compare, "Compare")
	assign(&t.Arithmetic, "Arithmetic")
	assign(&t.Not, "Not")
	assign(&t.DefLocalVar, "DefLocalVar")
	assign(&t.SetSelfGraphProperty, "SetSelfGraphProperty")
	assign(&t.GetSelfGraphProperty, "GetSelfGraphProperty")
	assign(&t.InvokeFunctionValue, "InvokeFunctionValue")
	assign(&t.StartFunctionValue, "StartFunctionValue")
	assign(&t.ProcessCtlForIndex, "ProcessCtlForIndex")
	assign(&t.ProcessCtlBreak, "ProcessCtlBreak")
	assign(&t.ProcessCtlContinue, "ProcessCtlContinue")
	assign(&t.ProcessCtlWhile, "ProcessCtlWhile")
	assign(&t.InvokeGraphFunc, "InvokeGraphFunc")
	assign(&t.StartGraphFunc, "StartGraphFunc")
	assign(&t.InvokeLocalFuncAsync, "InvokeLocalFuncAsync")
	assign(&t.ProcessCtlForRange, "ProcessCtlForRange")
	assign(&t.SetGraphField, "SetGraphField")
	assign(&t.GetGraphField, "GetGraphField")
	assign(&t.ThisEntity, "ThisEntity")
	assign(&t.GlobalEntity, "GlobalEntity")
	if err != nil {
		return OpcodeTable{}, err
	}
	return t, nil
}

var defaultOpcodes OpcodeTable
var defaultOpcodesErr error

func init() {
	reg, err := dialect.DefaultRegistry()
	if err != nil {
		defaultOpcodesErr = err
		return
	}
	all := reg.All()
	if len(all) != 1 {
		defaultOpcodesErr = fmt.Errorf("bind: embedded registry has %d descriptors, want 1", len(all))
		return
	}
	defaultOpcodes, defaultOpcodesErr = OpcodesForDescriptor(&all[0])
}

// DefaultOpcodeTable returns the embedded OB56 table. It exists for
// descriptor-less probing/parity paths (stock comparison is always
// OB56) — production compiles use the Session's descriptor table.
func DefaultOpcodeTable() OpcodeTable {
	if defaultOpcodesErr != nil {
		panic(fmt.Sprintf("bind: embedded opcode table: %v", defaultOpcodesErr))
	}
	return defaultOpcodes
}

// ByName resolves one opcode by its descriptor key. Unknown names
// return 0; descriptor validation (dialect.RequiredOpcodeNames)
// guarantees production tables are complete.
func (t OpcodeTable) ByName(name string) uint64 {
	switch name {
	case "SetLocalVarByIndex":
		return t.SetLocalVarByIndex
	case "GetLocalVarByIndex":
		return t.GetLocalVarByIndex
	case "BitwiseCommon":
		return t.BitwiseCommon
	case "ProcessCtlIf":
		return t.ProcessCtlIf
	case "ProcessCtlReturn":
		return t.ProcessCtlReturn
	case "CodeBlock":
		return t.CodeBlock
	case "InvokeLocalFunc":
		return t.InvokeLocalFunc
	case "Compare":
		return t.Compare
	case "Arithmetic":
		return t.Arithmetic
	case "Not":
		return t.Not
	case "DefLocalVar":
		return t.DefLocalVar
	case "SetSelfGraphProperty":
		return t.SetSelfGraphProperty
	case "GetSelfGraphProperty":
		return t.GetSelfGraphProperty
	case "InvokeFunctionValue":
		return t.InvokeFunctionValue
	case "StartFunctionValue":
		return t.StartFunctionValue
	case "ProcessCtlForIndex":
		return t.ProcessCtlForIndex
	case "ProcessCtlBreak":
		return t.ProcessCtlBreak
	case "ProcessCtlContinue":
		return t.ProcessCtlContinue
	case "ProcessCtlWhile":
		return t.ProcessCtlWhile
	case "InvokeGraphFunc":
		return t.InvokeGraphFunc
	case "StartGraphFunc":
		return t.StartGraphFunc
	case "InvokeLocalFuncAsync":
		return t.InvokeLocalFuncAsync
	case "ProcessCtlForRange":
		return t.ProcessCtlForRange
	case "SetGraphField":
		return t.SetGraphField
	case "GetGraphField":
		return t.GetGraphField
	case "ThisEntity":
		return t.ThisEntity
	case "GlobalEntity":
		return t.GlobalEntity
	}
	return 0
}

// Return-type sentinels. These are not opcodes and do not vary per
// generation in any reviewed descriptor; they stay code constants.
const (
	RetVoid = uint64(18446744073709551615) // -1
	RetSub  = uint64(18446744073709551614) // -2 marker in dumps
)
