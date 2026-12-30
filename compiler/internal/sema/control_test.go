package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// sema-control red tests. Semantics: V1 bind/control.go +
// body_ir.go commitOutputs/jump gating (audit 15.3). Conditions
// are permissive in V1's binder (no bool restriction — V3's
// checkCond restriction is a recorded divergence, like `!`).

func TestConditionOK(t *testing.T) {
	reg := typeFixtureRegistry(t)
	cases := []struct {
		desc string
		v    CastValue
		ok   bool
	}{
		{"bool condition", rv(sc(dialect.BuiltinBool)), true},
		{"int condition (V1 permissive)", rv(sc(dialect.BuiltinInt)), true},
		{"string condition (V1 permissive)", rv(sc(dialect.BuiltinString)), true},
		{"nil condition", NilCastValue(), true},
		{"invalid operand", rv(TypeHandle{}), false},
	}
	for _, tc := range cases {
		if got := reg.ConditionOK(tc.v); got != tc.ok {
			t.Errorf("%s: ConditionOK=%v want %v", tc.desc, got, tc.ok)
		}
	}
}

func litArg(b dialect.BuiltinType, text string) CastValue {
	neg := strings.HasPrefix(text, "-")
	s := strings.TrimPrefix(text, "-")
	kind := dialect.LitInt
	switch {
	case strings.HasPrefix(s, "\"") || strings.HasPrefix(s, "`"):
		kind = dialect.LitString
	case !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") && strings.ContainsAny(s, ".eE"):
		kind = dialect.LitFloat
	}
	return LiteralValue(ScalarType(b), ast.ParseLiteralValue(kind, s, neg))
}

func TestIndexPlanFor(t *testing.T) {
	reg := typeFixtureRegistry(t)
	i, f := dialect.BuiltinInt, dialect.BuiltinFloat

	plan, ok := reg.IndexPlanFor([]CastValue{litArg(i, "0"), litArg(i, "10")})
	if !ok || !plan.SynthesizedStep || plan.StepLiteral != 1 {
		t.Fatalf("ascending literals = %+v/%v, want step +1 synthesized", plan, ok)
	}
	if c, isSc := scalarCarrierOfT(plan.VarType); !isSc || c != dialect.BuiltinInt {
		t.Errorf("loop var type carrier = %v, want int always", c)
	}
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "10"), litArg(i, "0")})
	if !ok || plan.StepLiteral != -1 {
		t.Errorf("descending literals step = %+v/%v, want -1", plan, ok)
	}
	// Equal bounds synthesize +1 (V1: a > b is false).
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "5"), litArg(i, "5")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("equal bounds step = %+v/%v, want +1", plan, ok)
	}
	// Negative literal bounds parse (base-10, sign included).
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "-3"), litArg(i, "3")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("negative bounds = %+v/%v, want step +1", plan, ok)
	}
	// Stock probes I4P4/I4P5 (Phase 8R Inc4): hex and
	// underscore bounds are accepted, with the same typed
	// values the frontend parses for expression literals.
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "0x0"), litArg(i, "0x10")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("hex bounds = %+v/%v, want step +1 (probe I4P4)", plan, ok)
	}
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "1_0"), litArg(i, "2_0")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("underscore bounds = %+v/%v, want step +1 (probe I4P5)", plan, ok)
	}
	// Legacy leading-zero octal (probe I4P15): "0x10" (16) down
	// to "0" synthesizes -1; "0123" is 83, so 83 -> 300 is +1
	// while the decimal reading 123 -> 100 would be -1.
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "0x10"), litArg(i, "0")})
	if !ok || plan.StepLiteral != -1 {
		t.Errorf("descending hex bounds = %+v/%v, want step -1", plan, ok)
	}
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(i, "0123"), litArg(i, "100")})
	if !ok || plan.StepLiteral != 1 {
		t.Errorf("octal bound 0123 = %+v/%v, want step +1 (83 < 100, probe I4P15)", plan, ok)
	}
	// Float literal bounds accept in stock and synthesize
	// direction numerically; the loop variable stays int
	// (probes 2026-12-30).
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(f, "1.5"), litArg(f, "2.5")})
	if !ok || !plan.SynthesizedStep || plan.StepLiteral != 1 {
		t.Errorf("float literal bounds = %+v/%v, want synthesized +1", plan, ok)
	}
	plan, ok = reg.IndexPlanFor([]CastValue{litArg(f, "2.5"), litArg(i, "0")})
	if !ok || plan.StepLiteral != -1 {
		t.Errorf("descending float bounds = %+v/%v, want step -1", plan, ok)
	}

	falseCases := []struct {
		desc string
		args []CastValue
	}{
		{"one arg", []CastValue{litArg(i, "0")}},
		{"four args", []CastValue{litArg(i, "0"), litArg(i, "1"), litArg(i, "1"), litArg(i, "1")}},
		{"non-literal bounds no step", []CastValue{rv(sc(i)), rv(sc(i))}},
		{"int64 bound", []CastValue{litArg(dialect.BuiltinInt64, "0"), litArg(i, "3")}},
		{"string bound", []CastValue{litArg(dialect.BuiltinString, `"a"`), litArg(i, "3")}},
		{"int64 step", []CastValue{rv(sc(i)), rv(sc(i)), rv(sc(dialect.BuiltinInt64))}},
	}
	for _, tc := range falseCases {
		if plan, ok := reg.IndexPlanFor(tc.args); ok {
			t.Errorf("%s: plan=%+v, want rejection", tc.desc, plan)
		}
	}

	// Three operands: step comes from the third argument, and
	// the loop variable is still always int even for float bounds.
	plan, ok = reg.IndexPlanFor([]CastValue{rv(sc(f)), rv(sc(f)), rv(sc(f))})
	if !ok || plan.SynthesizedStep {
		t.Fatalf("float bounds with step = %+v/%v, want ok/not synthesized", plan, ok)
	}
	if c, _ := scalarCarrierOfT(plan.VarType); c != dialect.BuiltinInt {
		t.Errorf("float-bound loop var carrier = %v, want int", c)
	}
}

func TestRangeTypes(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }

	key, elem, ok := reg.RangeTypes(listTypeOf(byName("Mood")))
	if !ok || !SameType(key, sc(dialect.BuiltinInt)) {
		t.Fatalf("list range key = %+v/%v, want int", key, ok)
	}
	if !SameType(elem, byName("Mood")) {
		t.Errorf("list range elem = %+v, want Mood", elem)
	}
	key, elem, ok = reg.RangeTypes(MapType(sc(dialect.BuiltinString), sc(dialect.BuiltinInt)))
	if !ok || !SameType(key, sc(dialect.BuiltinString)) || !SameType(elem, sc(dialect.BuiltinInt)) {
		t.Errorf("map range = %+v/%+v/%v, want string/int", key, elem, ok)
	}
	if _, _, ok := reg.RangeTypes(sc(dialect.BuiltinString)); ok {
		t.Errorf("string is not a range collection")
	}
	if _, _, ok := reg.RangeTypes(TypeHandle{}); ok {
		t.Errorf("invalid handle is not rangeable")
	}
	if _, _, ok := reg.RangeTypes(byName("Pair")); ok {
		t.Errorf("tuple is not a range collection")
	}
}

func TestLoopStateJumps(t *testing.T) {
	ls := &LoopState{}
	if ls.JumpOK(JumpBreak) || ls.JumpOK(JumpContinue) {
		t.Fatal("jumps outside loop must reject")
	}
	ls.Enter()
	if !ls.JumpOK(JumpBreak) || !ls.JumpOK(JumpContinue) {
		t.Fatal("jumps inside loop must accept")
	}
	ls.Enter()
	ls.Exit()
	if !ls.JumpOK(JumpBreak) {
		t.Fatal("inner exit must keep outer loop depth")
	}
	ls.Exit()
	if ls.JumpOK(JumpBreak) || ls.Depth != 0 {
		t.Fatalf("after exits depth=%d jump=%v", ls.Depth, ls.JumpOK(JumpBreak))
	}
	ls.Exit() // unbalanced exit is clamped, stays 0
	if ls.Depth != 0 {
		t.Fatalf("clamped exit depth = %d", ls.Depth)
	}
	if JumpBreak.String() != "break" || JumpContinue.String() != "continue" ||
		JumpKind(99).String() != "unknown" {
		t.Errorf("jump kind spellings drifted")
	}
}

func TestOutputBufferCommitTiming(t *testing.T) {
	buf := NewOutputBuffer()
	intH := sc(dialect.BuiltinInt)
	if !buf.Queue("x", intH, contract.Span{}) || !buf.Queue("y", intH, contract.Span{}) {
		t.Fatal("queue x/y must succeed")
	}
	if buf.Queue("x", intH, contract.Span{}) {
		t.Errorf("duplicate pending queue must reject")
	}
	// Pending outputs are not visible until committed (V1
	// commitOutputs runs after header operands bind).
	if buf.isDeclared("x") || !buf.isPending("x") {
		t.Errorf("x must be pending-not-declared before commit")
	}
	committed := buf.Commit()
	if len(committed) != 2 || committed[0].Name != "x" || committed[1].Name != "y" {
		t.Errorf("commit order = %v, want [x y]", committed)
	}
	if !committed[0].Type.Valid() {
		t.Errorf("committed decl must carry its type: %+v", committed[0])
	}
	if !buf.isDeclared("x") || buf.isPending("x") {
		t.Errorf("x must be declared-not-pending after commit")
	}
	if buf.Queue("x", intH, contract.Span{}) {
		t.Errorf("queue of declared name must reject")
	}
	if got := buf.Commit(); len(got) != 0 {
		t.Errorf("second commit = %v, want empty", got)
	}
}

func TestSwitchOperandsOK(t *testing.T) {
	i, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinString)
	if !SwitchOperandsOK(rv(i), []CastValue{rv(i), rv(s)}) {
		t.Errorf("valid subject+cases must accept (semantics unpinned beyond operand validity)")
	}
	if SwitchOperandsOK(rv(TypeHandle{}), []CastValue{rv(i)}) {
		t.Errorf("invalid subject must reject")
	}
	if SwitchOperandsOK(rv(i), []CastValue{rv(TypeHandle{})}) {
		t.Errorf("invalid case must reject")
	}
	if !SwitchOperandsOK(rv(i), nil) {
		t.Errorf("zero clauses is parser-valid shape")
	}
}

// TestCheckerSwitchSemantics pins stock switch acceptance
// (probe 2026-12-30): basic/call-subject/duplicate-case/
// string/empty/default-only switches and break-in-loop
// compile clean; default not in last position (or repeated)
// rejects.
func TestCheckerSwitchSemantics(t *testing.T) {
	parse := func(id int, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: "Assets/Main.fcg", Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse: %v", bag.Items())
		}
		return f
	}
	wrap := func(body string) string {
		return `
[platform_server]
graph Main {
  Out int = 0
  func Next() int { return 1 }
` + body + `
}
`
	}
	cases := []struct {
		name       string
		body       string
		wantReject bool
	}{
		{"basic", `
  func F(x int) {
    switch x {
    case 1:
      Out = 10
    default:
      Out = 30
    }
  }
`, false},
		{"call-subject", `
  func F() {
    switch Next() {
    case 1:
      Out = 10
    }
  }
`, false},
		{"duplicate-case", `
  func F(x int) {
    switch x {
    case 1:
      Out = 10
    case 1:
      Out = 11
    }
  }
`, false},
		{"empty", `
  func F(x int) {
    switch x {
    }
  }
`, false},
		{"default-only", `
  func F(x int) {
    switch x {
    default:
      Out = 30
    }
  }
`, false},
		{"break-in-loop", `
  func F() {
    for i = 0, 10, 1 {
      switch i {
      case 3:
        break
      default:
        Out += 1
      }
    }
  }
`, false},
		{"default-middle", `
  func F(x int) {
    switch x {
    case 1:
      Out = 10
    default:
      Out = 30
    case 2:
      Out = 20
    }
  }
`, true},
		{"default-twice", `
  func F(x int) {
    switch x {
    default:
      Out = 30
    default:
      Out = 31
    }
  }
`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := parse(1, wrap(tc.body))
			reg := Build([]*ast.File{f}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}

// TestCheckerForHeaderOutVarScope pins stock for-header
// output scoping (probe 2026-12-30): an `out var` produced by
// a for-header operand commits into the ENCLOSING scope —
// visible in the body and after the loop — while the loop
// variable itself stays loop-scoped.
func TestCheckerForHeaderOutVarScope(t *testing.T) {
	parse := func(id int, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: "Assets/Main.fcg", Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse: %v", bag.Items())
		}
		return f
	}
	cases := []struct {
		name       string
		body       string
		wantReject bool
	}{
		{"out-after-loop", `
  func F() {
    for i = Next(out var x), 3, 1 {
      Out = i
    }
    Out = x
  }
`, false},
		{"out-in-body", `
  func F() {
    for i = Next(out var x), 3, 1 {
      Out = x
    }
  }
`, false},
		{"iter-after-loop-rejected", `
  func F() {
    for i = Next(out var x), 3, 1 {
      Out = i
    }
    Out = i
  }
`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := parse(1, `
[platform_server]
graph Main {
  Out int = 0
  func Next(out var v int) int { v = 7; return 0 }
`+tc.body+`
}
`)
			reg := Build([]*ast.File{f}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}

// TestCheckerAnonFuncScope pins stock anon-func scoping
// (probe 2026-12-30): loop depth is inherited from the
// definition site (break inside an anon func defined in a
// loop is legal), enclosing locals/params are NOT visible
// (capture rejects as undefined), and graph fields remain
// reachable.
func TestCheckerAnonFuncScope(t *testing.T) {
	parse := func(id int, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: "Assets/Main.fcg", Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse: %v", bag.Items())
		}
		return f
	}
	cases := []struct {
		name       string
		body       string
		wantReject bool
	}{
		{"break-in-loop", `
  func F() {
    for i = 0, 3, 1 {
      var f func() int = func() int {
        break
        return 1
      }
      Out = f()
    }
  }
`, false},
		{"break-outside-loop", `
  func F() {
    var f func() int = func() int {
      break
      return 1
    }
    Out = f()
  }
`, true},
		{"capture-local", `
  func F() {
    var y int = 5
    var f func() int = func() int { return y }
    Out = f()
  }
`, true},
		{"capture-param", `
  func F(a int) int {
    var f func() int = func() int { return a }
    return f()
  }
`, true},
		{"graph-field-ok", `
  func F() int {
    var f func() int = func() int { return GF }
    return f()
  }
`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := parse(1, `
[platform_server]
static graph Main {
  Out int = 0
  GF int = 3
`+tc.body+`
}
`)
			reg := Build([]*ast.File{f}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{f}, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}
