package emit

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
)

// TestOperatorTablesPin pins the Inc6/Inc9 wire-matrix data:
// assign-base mapping (dialect.AssignOp.Binary since Inc9),
// assign tokens, vector tokens, unary shapes, and the
// setter-mode decision per target carrier. Behavioural
// end-to-end coverage lives in the emit suites and the
// 6-project census; this test pins the table values
// themselves so a row edit cannot drift silently.
func TestOperatorTablesPin(t *testing.T) {
	baseCases := []struct {
		assign ir.AssignOp
		base   ir.BinaryOp
		ok     bool
	}{
		{ir.AssignOpAdd, ir.OpAdd, true},
		{ir.AssignOpSub, ir.OpSub, true},
		{ir.AssignOpMul, ir.OpMul, true},
		{ir.AssignOpDiv, ir.OpDiv, true},
		{ir.AssignOpMod, ir.OpMod, true},
		{ir.AssignOpBitAnd, ir.OpBitAnd, true},
		{ir.AssignOpBitOr, ir.OpBitOr, true},
		{ir.AssignOpBitXor, ir.OpBitXor, true},
		{ir.AssignOpShl, ir.OpShl, true},
		{ir.AssignOpShr, ir.OpShr, true},
		{ir.AssignOpEq, 0, false},
	}
	for _, tc := range baseCases {
		got, ok := tc.assign.Binary()
		if ok != tc.ok || (ok && got != tc.base) {
			t.Errorf("AssignOp(%d).Binary() = %d/%v, want %d/%v", tc.assign, got, ok, tc.base, tc.ok)
		}
	}

	tokenCases := []struct {
		op   ir.AssignOp
		want string
	}{
		{ir.AssignOpEq, "="}, {ir.AssignOpAdd, "+="}, {ir.AssignOpSub, "-="},
		{ir.AssignOpMul, "*="}, {ir.AssignOpDiv, "/="}, {ir.AssignOpMod, "%="},
		{ir.AssignOpBitAnd, "&="}, {ir.AssignOpBitOr, "|="}, {ir.AssignOpBitXor, "^="},
		{ir.AssignOpShl, "<<="}, {ir.AssignOpShr, ">>="},
	}
	for _, tc := range tokenCases {
		if got := assignOpToken(tc.op); got != tc.want {
			t.Errorf("assignOpToken(%d) = %q, want %q", tc.op, got, tc.want)
		}
	}
	if got := assignOpToken(ir.AssignOp(99)); got != "=" {
		t.Errorf("assignOpToken(unknown) = %q, want \"=\"", got)
	}

	vecCases := []struct {
		op   ir.BinaryOp
		want string
		ok   bool
	}{
		{ir.OpAdd, "+", true}, {ir.OpSub, "-", true}, {ir.OpMul, "*", true},
		{ir.OpDiv, "", false}, {ir.OpEq, "", false},
	}
	for _, tc := range vecCases {
		got, ok := vectorToken(tc.op)
		if ok != tc.ok || got != tc.want {
			t.Errorf("vectorToken(%d) = %q/%v, want %q/%v", tc.op, got, ok, tc.want, tc.ok)
		}
	}

	unCases := []struct {
		op    ir.UnaryOp
		shape unaryShape
		ok    bool
	}{
		{ir.OpNot, unaryNot, true},
		{ir.OpNeg, unaryNegMul, true},
		{ir.OpPos, unaryPassthrough, true},
		{ir.OpBitNot, unaryBitNot, true},
		{ir.UnaryOp(99), 0, false},
	}
	for _, tc := range unCases {
		got, ok := unaryShapeOf(tc.op)
		if ok != tc.ok || (ok && got != tc.shape) {
			t.Errorf("unaryShapeOf(%d) = %d/%v, want %d/%v", tc.op, got, ok, tc.shape, tc.ok)
		}
	}

	if isCompoundAssignOp(ir.AssignOpEq) {
		t.Errorf("plain = must not be compound")
	}
	if !isCompoundAssignOp(ir.AssignOpAdd) {
		t.Errorf("+= must be compound")
	}
	strT := scalarType(dialect.BuiltinString)
	intT := scalarType(dialect.BuiltinInt)
	if !compoundIsStringAdd(strT, ir.AssignOpAdd) {
		t.Errorf("string += must be the concat case")
	}
	if compoundIsStringAdd(strT, ir.AssignOpSub) || compoundIsStringAdd(intT, ir.AssignOpAdd) {
		t.Errorf("only string += is the concat case")
	}
}

func TestAssignmentModeTable(t *testing.T) {
	cases := []struct {
		desc string
		typ  ir.TypeRef
		op   ir.AssignOp
		mode int64
		ok   bool
	}{
		{"plain eq any carrier", scalarType(dialect.BuiltinBool), ir.AssignOpEq, 0, true},
		{"int +=", scalarType(dialect.BuiltinInt), ir.AssignOpAdd, 1, true},
		{"int64 +=", scalarType(dialect.BuiltinInt64), ir.AssignOpAdd, 1, true},
		{"float *=", scalarType(dialect.BuiltinFloat), ir.AssignOpMul, 3, true},
		{"Number +=", scalarType(dialect.BuiltinNumber), ir.AssignOpAdd, 1, true},
		{"BigFloat -=", scalarType(dialect.BuiltinBigFloat), ir.AssignOpSub, 2, true},
		{"string +=", scalarType(dialect.BuiltinString), ir.AssignOpAdd, 0, true},
		{"string -=", scalarType(dialect.BuiltinString), ir.AssignOpSub, 0, false},
		{"bool +=", scalarType(dialect.BuiltinBool), ir.AssignOpAdd, 0, false},
		{"int &=", scalarType(dialect.BuiltinInt), ir.AssignOpBitAnd, 6, true},
		{"int64 &=", scalarType(dialect.BuiltinInt64), ir.AssignOpBitAnd, 0, false},
		{"float &=", scalarType(dialect.BuiltinFloat), ir.AssignOpBitAnd, 0, false},
		{"int <<=", scalarType(dialect.BuiltinInt), ir.AssignOpShl, 9, true},
		{"vector +=", scalarType(dialect.BuiltinVector3), ir.AssignOpAdd, 0, false},
	}
	for _, tc := range cases {
		mode, ok := assignmentMode(tc.typ, tc.op)
		if ok != tc.ok || (ok && mode != tc.mode) {
			t.Errorf("%s: assignmentMode = %d/%v, want %d/%v", tc.desc, mode, ok, tc.mode, tc.ok)
		}
	}
}
