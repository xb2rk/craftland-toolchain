package sema_test

import (
	"strings"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-control red tests. Semantics: V1 bind/control.go +
// body_ir.go commitOutputs/jump gating (audit 15.3). Conditions
// are permissive in V1's binder (no bool restriction — V3's
// checkCond restriction is a recorded divergence, like `!`).

func TestConditionOK(t *testing.T) {
	reg := typeFixtureRegistry(t)
	cases := []struct {
		desc string
		v    sema.CastValue
		ok   bool
	}{
		{"bool condition", rv(sc(dialect.BuiltinBool)), true},
		{"int condition (V1 permissive)", rv(sc(dialect.BuiltinInt)), true},
		{"string condition (V1 permissive)", rv(sc(dialect.BuiltinString)), true},
		{"nil condition", sema.NilCastValue(), true},
		{"invalid operand", rv(sema.TypeHandle{}), false},
	}
	for _, tc := range cases {
		if got := reg.ConditionOK(tc.v); got != tc.ok {
			t.Errorf("%s: ConditionOK=%v want %v", tc.desc, got, tc.ok)
		}
	}
}

func litArg(b dialect.BuiltinType, text string) sema.CastValue {
	neg := strings.HasPrefix(text, "-")
	s := strings.TrimPrefix(text, "-")
	kind := dialect.LitInt
	switch {
	case strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "`"):
		kind = dialect.LitString
	case !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") && strings.ContainsAny(s, ".eE"):
		kind = dialect.LitFloat
	}
	return sema.LiteralValue(sema.ScalarType(b), ast.ParseLiteralValue(kind, s, neg))
}

func TestIndexPlanFor(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, f := dialect.BuiltinInt, dialect.BuiltinFloat

	plan, ok := reg.IndexPlanFor([]sema.CastValue{litArg(i, "0"), litArg(i, "10")})
	if !ok || !plan.SynthesizedStep || plan.StepLiteral != 1 {
		t.Fatalf("ascending literals = %+v/%v, want step +1 synthesized", plan, ok)
	}
	if c, isSc := scalarCarrierOfT(plan.VarType); !isSc || c != dialect.BuiltinInt {
		t.Errorf("loop var type carrier = %v, want int always", c)
	}
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "10"), litArg(i, "0")})
	if !ok || plan.StepLiteral != -1 {
		t.Errorf("descending literals step = %+v/%v, want -1", plan, ok)
	}
	// Equal bounds synthesize +1 (V1: a > b is false).
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "5"), litArg(i, "5")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("equal bounds step = %+v/%v, want +1", plan, ok)
	}
	// Negative literal bounds parse (base-10, sign included).
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "-3"), litArg(i, "3")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("negative bounds = %+v/%v, want step +1", plan, ok)
	}
	// Stock probes I4P4/I4P5 (Phase 8R Inc4): hex and
	// underscore bounds are accepted, with the same typed
	// values the frontend parses for expression literals.
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "0x0"), litArg(i, "0x10")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("hex bounds = %+v/%v, want step +1 (probe I4P4)", plan, ok)
	}
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "1_0"), litArg(i, "2_0")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("underscore bounds = %+v/%v, want step +1 (probe I4P5)", plan, ok)
	}
	// Legacy leading-zero octal (probe I4P15): "0x10" (16) down
	// to "0" synthesizes -1; "0123" is 83, so 83 -> 300 is +1
	// while the decimal reading 123 -> 100 would be -1.
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "0x10"), litArg(i, "0")})
	if !ok || plan.StepLiteral != -1 {
		t.Errorf("descending hex bounds = %+v/%v, want step -1", plan, ok)
	}
	plan, ok = reg.IndexPlanFor([]sema.CastValue{litArg(i, "0123"), litArg(i, "100")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("octal bound 0123 = %+v/%v, want step +1 (83 < 100, probe I4P15)", plan, ok)
	}

	falseCases := []struct {
		desc string
		args []sema.CastValue
	}{
		{"one arg", []sema.CastValue{litArg(i, "0")}},
		{"four args", []sema.CastValue{litArg(i, "0"), litArg(i, "1"), litArg(i, "1"), litArg(i, "1")}},
		{"non-literal bounds no step", []sema.CastValue{rv(sc(i)), rv(sc(i))}},
		{"float literal bounds", []sema.CastValue{litArg(f, "1.5"), litArg(f, "2.5")}},
		{"int64 bound", []sema.CastValue{litArg(dialect.BuiltinInt64, "0"), litArg(i, "3")}},
		{"string bound", []sema.CastValue{litArg(dialect.BuiltinString, `"a"`), litArg(i, "3")}},
		{"int64 step", []sema.CastValue{rv(sc(i)), rv(sc(i)), rv(sc(dialect.BuiltinInt64))}},
	}
	for _, tc := range falseCases {
		if plan, ok := reg.IndexPlanFor(tc.args); ok {
			t.Errorf("%s: plan=%+v, want rejection", tc.desc, plan)
		}
	}

	// Three operands: step comes from the third argument, and
	// the loop variable is still always int even for float bounds.
	plan, ok = reg.IndexPlanFor([]sema.CastValue{rv(sc(f)), rv(sc(f)), rv(sc(f))})
	if !ok || plan.SynthesizedStep {
		t.Fatalf("float bounds with step = %+v/%v, want ok/not synthesized", plan, ok)
	}
	if c, _ := scalarCarrierOfT(plan.VarType); c != dialect.BuiltinInt {
		t.Errorf("float-bound loop var carrier = %v, want int", c)
	}
}

func TestRangeTypes(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }

	key, elem, ok := reg.RangeTypes(listTypeOf(byName("Mood")))
	if !ok || !sema.SameType(key, sc(dialect.BuiltinInt)) {
		t.Fatalf("list range key = %+v/%v, want int", key, ok)
	}
	if !sema.SameType(elem, byName("Mood")) {
		t.Errorf("list range elem = %+v, want Mood", elem)
	}
	key, elem, ok = reg.RangeTypes(sema.MapType(sc(dialect.BuiltinString), sc(dialect.BuiltinInt)))
	if !ok || !sema.SameType(key, sc(dialect.BuiltinString)) || !sema.SameType(elem, sc(dialect.BuiltinInt)) {
		t.Errorf("map range = %+v/%+v/%v, want string/int", key, elem, ok)
	}
	if _, _, ok := reg.RangeTypes(sc(dialect.BuiltinString)); ok {
		t.Errorf("string is not a range collection")
	}
	if _, _, ok := reg.RangeTypes(sema.TypeHandle{}); ok {
		t.Errorf("invalid handle is not rangeable")
	}
	if _, _, ok := reg.RangeTypes(byName("Pair")); ok {
		t.Errorf("tuple is not a range collection")
	}
}

func TestLoopStateJumps(t *testing.T) {
	ls := &sema.LoopState{}
	if ls.JumpOK(sema.JumpBreak) || ls.JumpOK(sema.JumpContinue) {
		t.Fatal("jumps outside loop must reject")
	}
	ls.Enter()
	if !ls.JumpOK(sema.JumpBreak) || !ls.JumpOK(sema.JumpContinue) {
		t.Fatal("jumps inside loop must accept")
	}
	ls.Enter()
	ls.Exit()
	if !ls.JumpOK(sema.JumpBreak) {
		t.Fatal("inner exit must keep outer loop depth")
	}
	ls.Exit()
	if ls.JumpOK(sema.JumpBreak) || ls.Depth != 0 {
		t.Fatalf("after exits depth=%d jump=%v", ls.Depth, ls.JumpOK(sema.JumpBreak))
	}
	ls.Exit() // unbalanced exit is clamped, stays 0
	if ls.Depth != 0 {
		t.Fatalf("clamped exit depth = %d", ls.Depth)
	}
	if sema.JumpBreak.String() != "break" || sema.JumpContinue.String() != "continue" ||
		sema.JumpKind(99).String() != "unknown" {
		t.Errorf("jump kind spellings drifted")
	}
}

func TestOutputBufferCommitTiming(t *testing.T) {
	buf := sema.NewOutputBuffer()
	intH := sc(dialect.BuiltinInt)
	if !buf.Queue("x", intH) || !buf.Queue("y", intH) {
		t.Fatal("queue x/y must succeed")
	}
	if buf.Queue("x", intH) {
		t.Errorf("duplicate pending queue must reject")
	}
	// Pending outputs are not visible until committed (V1
	// commitOutputs runs after header operands bind).
	if buf.IsDeclared("x") || !buf.IsPending("x") {
		t.Errorf("x must be pending-not-declared before commit")
	}
	committed := buf.Commit()
	if len(committed) != 2 || committed[0].Name != "x" || committed[1].Name != "y" {
		t.Errorf("commit order = %v, want [x y]", committed)
	}
	if !committed[0].Type.Valid() {
		t.Errorf("committed decl must carry its type: %+v", committed[0])
	}
	if !buf.IsDeclared("x") || buf.IsPending("x") {
		t.Errorf("x must be declared-not-pending after commit")
	}
	if buf.Queue("x", intH) {
		t.Errorf("queue of declared name must reject")
	}
	if got := buf.Commit(); len(got) != 0 {
		t.Errorf("second commit = %v, want empty", got)
	}
}

func TestSwitchOperandsOK(t *testing.T) {
	i, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinString)
	if !sema.SwitchOperandsOK(rv(i), []sema.CastValue{rv(i), rv(s)}) {
		t.Errorf("valid subject+cases must accept (semantics unpinned beyond operand validity)")
	}
	if sema.SwitchOperandsOK(rv(sema.TypeHandle{}), []sema.CastValue{rv(i)}) {
		t.Errorf("invalid subject must reject")
	}
	if sema.SwitchOperandsOK(rv(i), []sema.CastValue{rv(sema.TypeHandle{})}) {
		t.Errorf("invalid case must reject")
	}
	if !sema.SwitchOperandsOK(rv(i), nil) {
		t.Errorf("zero clauses is parser-valid shape")
	}
}
