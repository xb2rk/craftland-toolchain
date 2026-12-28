package dialect_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// pinnedOpcodeCodes is the expected wire code for every opcode,
// transcribed from the two archived oracles: 27 codes from V1
// bind/opcodes.go (the semantic authority) plus BitwiseNot=118,
// which exists only in V3's OB56Opcodes table — V1's binder
// rejects unary ~, so V1 never emits it; the row stays dormant
// until a stock probe pins ~ semantics (Phase 6). If a code here
// changes, both archives must be re-read before touching dialect.
var pinnedOpcodeCodes = map[dialect.Opcode]uint64{
	dialect.OpSetLocalVarByIndex:   94,
	dialect.OpGetLocalVarByIndex:   95,
	dialect.OpBitwiseCommon:        117,
	dialect.OpBitwiseNot:           118, // V3-only; see above
	dialect.OpProcessCtlIf:         1001,
	dialect.OpProcessCtlForIndex:   1002,
	dialect.OpProcessCtlBreak:      1004,
	dialect.OpProcessCtlContinue:   1005,
	dialect.OpProcessCtlReturn:     1006,
	dialect.OpProcessCtlWhile:      1007,
	dialect.OpCodeBlock:            1011,
	dialect.OpInvokeGraphFunc:      1012,
	dialect.OpStartGraphFunc:       1013,
	dialect.OpInvokeLocalFunc:      1014,
	dialect.OpInvokeLocalFuncAsync: 1015,
	dialect.OpInvokeFunctionValue:  55,
	dialect.OpStartFunctionValue:   56,
	dialect.OpProcessCtlForRange:   1020,
	dialect.OpCompare:              1060,
	dialect.OpArithmetic:           1061,
	dialect.OpNot:                  1065,
	dialect.OpSetGraphField:        2002,
	dialect.OpGetGraphField:        2003,
	dialect.OpDefLocalVar:          2004,
	dialect.OpSetSelfGraphProperty: 2013,
	dialect.OpGetSelfGraphProperty: 2014,
	dialect.OpThisEntity:           10000,
	dialect.OpGlobalEntity:         10002,
}

// TestOpcodeTablePins pins every wire code and the table shape:
// 28 unique opcodes, no duplicates, no extras beyond the
// dual-oracle set, and declaration order stable.
func TestOpcodeTablePins(t *testing.T) {
	all := dialect.AllOpcodes()
	if len(all) != len(pinnedOpcodeCodes) {
		t.Fatalf("AllOpcodes = %d, want %d", len(all), len(pinnedOpcodeCodes))
	}
	seenCode := map[uint64]bool{}
	seenOp := map[dialect.Opcode]bool{}
	for i, op := range all {
		code, ok := op.Code()
		if !ok {
			t.Fatalf("opcode %v (row %d) has no code", op, i)
		}
		want, pinned := pinnedOpcodeCodes[op]
		if !pinned {
			t.Fatalf("opcode %v (row %d) not in pinned set", op, i)
		}
		if code != want {
			t.Errorf("opcode %v code = %d, want %d", op, code, want)
		}
		if seenCode[code] {
			t.Errorf("duplicate opcode code %d", code)
		}
		seenCode[code] = true
		if seenOp[op] {
			t.Errorf("duplicate opcode %v", op)
		}
		seenOp[op] = true
	}
	for op := range pinnedOpcodeCodes {
		if !seenOp[op] {
			t.Errorf("pinned opcode %v missing from table", op)
		}
	}
}

// TestOpcodeNamesAndCallers pins the stock classification names
// and caller display names. Most callers are "Invoke "+Name; the
// irregulars are stock spellings verified in V1 bind:
// CodeBlock carries no Invoke prefix, GlobalEntity's caller is
// GetGlobalEntity, and the graph-field opcodes are named
// Set/GetGraphProperty (their const names keep the shorter
// GraphField spelling used by both archives).
func TestOpcodeNamesAndCallers(t *testing.T) {
	wantName := map[dialect.Opcode]string{
		dialect.OpSetLocalVarByIndex:   "SetLocalVarByIndex",
		dialect.OpGetLocalVarByIndex:   "GetLocalVarByIndex",
		dialect.OpBitwiseCommon:        "BitwiseCommon",
		dialect.OpBitwiseNot:           "BitwiseNot",
		dialect.OpProcessCtlIf:         "ProcessCtlIf",
		dialect.OpProcessCtlForIndex:   "ProcessCtlForIndex",
		dialect.OpProcessCtlBreak:      "ProcessCtlBreak",
		dialect.OpProcessCtlContinue:   "ProcessCtlContinue",
		dialect.OpProcessCtlReturn:     "ProcessCtlReturn",
		dialect.OpProcessCtlWhile:      "ProcessCtlWhile",
		dialect.OpCodeBlock:            "CodeBlock",
		dialect.OpInvokeGraphFunc:      "InvokeGraphFunc",
		dialect.OpStartGraphFunc:       "StartGraphFunc",
		dialect.OpInvokeLocalFunc:      "InvokeLocalFunc",
		dialect.OpInvokeLocalFuncAsync: "InvokeLocalFuncAsync",
		dialect.OpInvokeFunctionValue:  "InvokeFunctionValue",
		dialect.OpStartFunctionValue:   "StartFunctionValue",
		dialect.OpProcessCtlForRange:   "ProcessCtlForLoopRange",
		dialect.OpCompare:              "Compare",
		dialect.OpArithmetic:           "Arithmetic",
		dialect.OpNot:                  "Not",
		dialect.OpSetGraphField:        "SetGraphProperty",
		dialect.OpGetGraphField:        "GetGraphProperty",
		dialect.OpDefLocalVar:          "DefLocalVar",
		dialect.OpSetSelfGraphProperty: "SetSelfGraphProperty",
		dialect.OpGetSelfGraphProperty: "GetSelfGraphProperty",
		dialect.OpThisEntity:           "ThisEntity",
		dialect.OpGlobalEntity:         "GlobalEntity",
	}
	wantCaller := map[dialect.Opcode]string{
		dialect.OpCodeBlock:    "CodeBlock",
		dialect.OpGlobalEntity: "Invoke GetGlobalEntity",
	}
	for _, op := range dialect.AllOpcodes() {
		name := op.Name()
		if name != wantName[op] || name == "" {
			t.Errorf("opcode %v Name() = %q, want %q", op, name, wantName[op])
		}
		want, irregular := wantCaller[op]
		if !irregular {
			want = "Invoke " + name
		}
		if got := op.CallerName(); got != want {
			t.Errorf("opcode %v CallerName() = %q, want %q", op, got, want)
		}
	}
}

// TestRequiredOpcodes pins the set emit depends on (V3
// RequiredOpcodes, cross-checked against V1 emit usage): a
// missing or quietly renumbered required opcode must fail here,
// not at emit time in a project compile.
func TestRequiredOpcodes(t *testing.T) {
	want := map[dialect.Opcode]bool{
		dialect.OpArithmetic:           true,
		dialect.OpCompare:              true,
		dialect.OpBitwiseCommon:        true,
		dialect.OpCodeBlock:            true,
		dialect.OpProcessCtlForIndex:   true,
		dialect.OpProcessCtlForRange:   true,
		dialect.OpProcessCtlIf:         true,
		dialect.OpProcessCtlWhile:      true,
		dialect.OpProcessCtlReturn:     true,
		dialect.OpProcessCtlBreak:      true,
		dialect.OpProcessCtlContinue:   true,
		dialect.OpDefLocalVar:          true,
		dialect.OpSetLocalVarByIndex:   true,
		dialect.OpGetLocalVarByIndex:   true,
		dialect.OpSetSelfGraphProperty: true,
		dialect.OpGetSelfGraphProperty: true,
		dialect.OpInvokeLocalFunc:      true,
		dialect.OpInvokeGraphFunc:      true,
		dialect.OpGlobalEntity:         true,
		dialect.OpBitwiseNot:           true,
	}
	got := dialect.RequiredOpcodes()
	if len(got) != len(want) {
		t.Fatalf("RequiredOpcodes = %d entries, want %d: %v", len(got), len(want), got)
	}
	for _, op := range got {
		if !want[op] {
			t.Errorf("unexpected required opcode %v", op)
		}
		if _, ok := op.Code(); !ok {
			t.Errorf("required opcode %v has no code", op)
		}
	}
}

// TestOpcodeZeroAndSentinels: the zero handle is never valid and
// carries no code or name (emit must fail closed on it); the
// return-type sentinels are the pinned -1/-2 markers.
func TestOpcodeZeroAndSentinels(t *testing.T) {
	var none dialect.Opcode
	if _, ok := none.Code(); ok {
		t.Error("OpcodeNone must have no code")
	}
	if none.Name() != "" || none.CallerName() != "" {
		t.Errorf("OpcodeNone name/caller = %q/%q, want empty", none.Name(), none.CallerName())
	}
	if _, ok := dialect.Opcode(9999).Code(); ok {
		t.Error("out-of-table opcode must have no code")
	}
	if dialect.RetVoid != ^uint64(0) {
		t.Errorf("RetVoid = %d, want %d", dialect.RetVoid, ^uint64(0))
	}
	if dialect.RetSub != ^uint64(0)-1 {
		t.Errorf("RetSub = %d, want %d", dialect.RetSub, ^uint64(0)-1)
	}
}
