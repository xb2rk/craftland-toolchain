package sema

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// sema-call-candidates tests. Semantics: bind/binding_calls.go
// bindCall + acceptCallMode (unique-match-or-fail, trailing
// default fill, out-flag pairing), bind/source_types.go
// bindFunctionValue disambiguation. Default params are the
// OB56 delta inventoried here (GRAMMAR §6.3: = basicLit only).

func cp(t TypeHandle) CallParam { return CallParam{Type: t} }
func cpDef(t TypeHandle) CallParam {
	return CallParam{Type: t, HasDefault: true}
}
func cpOut(t TypeHandle) CallParam { return CallParam{Type: t, Out: true} }

func mkCand(params []CallParam, async bool, result TypeHandle) Candidate {
	return Candidate{
		Params: params, Async: async,
		Result: result, HasResult: result.Valid(),
	}
}

func argOf(h TypeHandle) CallArg {
	return CallArg{Value: RuntimeValue(h)}
}
func outArg(name string) CallArg { return CallArg{OutName: name} }

func TestMatchCallUniqueness(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := ScalarType(dialect.BuiltinInt)
	strH := ScalarType(dialect.BuiltinString)
	fltH := ScalarType(dialect.BuiltinFloat)
	bigH := ScalarType(dialect.BuiltinBigFloat)
	ctx := MatchContext{}

	// Exactly one exact candidate.
	res := reg.matchCall([]Candidate{mkCand([]CallParam{cp(intH)}, false, intH)},
		[]CallArg{argOf(intH)}, CallPlain, ctx)
	if res.Status != MatchFound || res.Index != 0 || res.FilledDefaults != 0 {
		t.Fatalf("exact match = %+v", res)
	}
	// Assignable (not just identical) argument conversions count.
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(fltH)}, false, fltH)},
		[]CallArg{argOf(intH)}, CallPlain, ctx)
	if res.Status != MatchFound {
		t.Fatalf("int->float param = %+v, want Found", res)
	}
	// No candidate accepts the argument.
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(intH)}, false, intH)},
		[]CallArg{argOf(strH)}, CallPlain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("string->int param = %+v, want None", res)
	}
	// Second candidate also matches: ambiguous, never first-wins.
	res = reg.matchCall([]Candidate{
		mkCand([]CallParam{cp(intH)}, false, intH),
		mkCand([]CallParam{cp(bigH)}, false, bigH),
	}, []CallArg{argOf(intH)}, CallPlain, ctx)
	if res.Status != MatchAmbiguous {
		t.Fatalf("two matches = %+v, want Ambiguous", res)
	}
	// First rejects, second accepts: second wins. (A string
	// param would also accept the int argument under the
	// string rule and make this ambiguous — by design there.)
	res = reg.matchCall([]Candidate{
		mkCand([]CallParam{cp(ScalarType(dialect.BuiltinBool))}, false, intH),
		mkCand([]CallParam{cp(intH)}, false, intH),
	}, []CallArg{argOf(intH)}, CallPlain, ctx)
	if res.Status != MatchFound || res.Index != 1 {
		t.Fatalf("second-wins = %+v, want Found/1", res)
	}
	// A candidate with an unresolved param type never matches.
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(TypeHandle{})}, false, intH)},
		[]CallArg{argOf(intH)}, CallPlain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("invalid param type = %+v, want None", res)
	}
}

func TestMatchCallDefaultsAndOut(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := ScalarType(dialect.BuiltinInt)
	strH := ScalarType(dialect.BuiltinString)
	ctx := MatchContext{}
	plain := CallPlain

	// Trailing defaults fill missing arguments.
	res := reg.matchCall([]Candidate{{
		Params: []CallParam{cp(intH), cpDef(intH), cpDef(strH)}, HasResult: true, Result: intH,
	}}, []CallArg{argOf(intH)}, plain, ctx)
	if res.Status != MatchFound || res.FilledDefaults != 2 {
		t.Fatalf("defaults fill = %+v, want Found/2", res)
	}
	// A required param after a defaulted one cannot be skipped.
	res = reg.matchCall([]Candidate{{
		Params: []CallParam{cpDef(intH), cp(intH)}, HasResult: true, Result: intH,
	}}, nil, plain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("non-trailing default = %+v, want None", res)
	}
	// Out params never fill from defaults.
	res = reg.matchCall([]Candidate{{
		Params:    []CallParam{cp(intH), {Type: intH, Out: true, HasDefault: true}},
		HasResult: true, Result: intH,
	}}, []CallArg{argOf(intH)}, plain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("out default fill = %+v, want None", res)
	}
	// Out pairing is by flag: out arg <-> out param only.
	res = reg.matchCall([]Candidate{{Params: []CallParam{cpOut(intH)}}},
		[]CallArg{outArg("x")}, plain, ctx)
	if res.Status != MatchFound {
		t.Fatalf("out/out = %+v, want Found", res)
	}
	res = reg.matchCall([]Candidate{{Params: []CallParam{cp(intH)}}},
		[]CallArg{outArg("x")}, plain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("out arg to value param = %+v, want None", res)
	}
	res = reg.matchCall([]Candidate{{Params: []CallParam{cpOut(intH)}}},
		[]CallArg{argOf(intH)}, plain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("value arg to out param = %+v, want None", res)
	}
	// Duplicate out-var names never match.
	res = reg.matchCall([]Candidate{{Params: []CallParam{cpOut(intH), cpOut(intH)}}},
		[]CallArg{outArg("x"), outArg("x")}, plain, ctx)
	if res.Status != MatchNone {
		t.Fatalf("duplicate out names = %+v, want None", res)
	}
}

func TestMatchCallModes(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := ScalarType(dialect.BuiltinInt)
	syncRes := mkCand(nil, false, intH)
	syncVoid := mkCand(nil, false, TypeHandle{})
	asyncRes := mkCand(nil, true, intH)
	args := []CallArg{}
	cases := []struct {
		desc string
		cand Candidate
		mode CallMode
		ctx  MatchContext
		ok   bool
	}{
		{"start needs async", syncRes, CallStart, MatchContext{}, false},
		{"start async", asyncRes, CallStart, MatchContext{}, true},
		{"wait needs async ctx", asyncRes, CallWait, MatchContext{}, false},
		{"wait async+ctx", asyncRes, CallWait, MatchContext{AsyncContext: true}, true},
		{"expr needs result", syncVoid, CallExpression, MatchContext{}, false},
		{"expr sync result", syncRes, CallExpression, MatchContext{}, true},
		{"expr rejects async", asyncRes, CallExpression, MatchContext{AsyncContext: true}, false},
		{"plain sync", syncVoid, CallPlain, MatchContext{}, true},
		{"plain async no ctx", asyncRes, CallPlain, MatchContext{}, false},
		{"plain async in ctx", asyncRes, CallPlain, MatchContext{AsyncContext: true}, true},
	}
	for _, tc := range cases {
		res := reg.matchCall([]Candidate{tc.cand}, args, tc.mode, tc.ctx)
		want := MatchNone
		if tc.ok {
			want = MatchFound
		}
		if res.Status != want {
			t.Errorf("%s: status=%v, want %v", tc.desc, res.Status, want)
		}
	}
}

func TestMatchCallArgSpecialCases(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := ScalarType(dialect.BuiltinInt)
	strH := ScalarType(dialect.BuiltinString)
	objH := ScalarType(dialect.BuiltinObject)
	ctx := MatchContext{}
	plain := CallPlain

	// Nil to nullable param types only.
	pairCand := []Candidate{mkCand([]CallParam{cp(byName("Pair"))}, false, intH)}
	res := reg.matchCall(pairCand, []CallArg{{Value: NilCastValue()}}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("nil->tuple param = %+v, want Found", res)
	}
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(byName("Mood"))}, false, intH)},
		[]CallArg{{Value: NilCastValue()}}, plain, ctx)
	if res.Status != MatchNone {
		t.Errorf("nil->enum param = %+v, want None", res)
	}
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(intH)}, false, intH)},
		[]CallArg{{Value: NilCastValue()}}, plain, ctx)
	if res.Status != MatchNone {
		t.Errorf("nil->int param = %+v, want None", res)
	}

	// Function-typed params: signature equivalence or nil.
	scoreFunc := byName("ScoreFunc")
	inline := funcHandle(t, reg, from, false,
		[]ast.ParamWithOut{{Name: "v", Type: namedType("int")}}, "int")
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(scoreFunc)}, false, intH)},
		[]CallArg{argOf(inline)}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("inline sig -> funcpoint param = %+v, want Found", res)
	}
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(scoreFunc)}, false, intH)},
		[]CallArg{{Value: NilCastValue()}}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("nil -> funcpoint param = %+v, want Found", res)
	}
	wrongSig := funcHandle(t, reg, from, false,
		[]ast.ParamWithOut{{Name: "v", Type: namedType("string")}}, "int")
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(scoreFunc)}, false, intH)},
		[]CallArg{argOf(wrongSig)}, plain, ctx)
	if res.Status != MatchNone {
		t.Errorf("wrong sig -> funcpoint param = %+v, want None", res)
	}

	// Builtin erased collections: List<object> param accepts any
	// list or a tuple value; non-builtin candidates do not.
	erased := Candidate{Builtin: true, Params: []CallParam{cp(listTypeOf(objH))}}
	res = reg.matchCall([]Candidate{erased},
		[]CallArg{argOf(listTypeOf(intH))}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("builtin List<object> <- List<int> = %+v, want Found", res)
	}
	res = reg.matchCall([]Candidate{erased},
		[]CallArg{argOf(byName("Pair"))}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("builtin List<object> <- tuple = %+v, want Found", res)
	}
	plainCand := mkCand([]CallParam{cp(listTypeOf(objH))}, false, intH)
	// canAssign object rule reaches container elements, so a
	// plain List<object> param also accepts List<int>; the
	// builtin-only distinction is the tuple case below.
	res = reg.matchCall([]Candidate{plainCand},
		[]CallArg{argOf(listTypeOf(intH))}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("non-builtin List<object> <- List<int> = %+v, want Found (object rule)", res)
	}
	res = reg.matchCall([]Candidate{plainCand},
		[]CallArg{argOf(byName("Pair"))}, plain, ctx)
	if res.Status != MatchNone {
		t.Errorf("non-builtin List<object> <- tuple = %+v, want None (builtin-only rule)", res)
	}
	// Map<object,_> builtin param accepts any map.
	mapErased := Candidate{Builtin: true, Params: []CallParam{
		cp(MapType(objH, intH))}}
	res = reg.matchCall([]Candidate{mapErased},
		[]CallArg{argOf(MapType(strH, intH))}, plain, ctx)
	if res.Status != MatchFound {
		t.Errorf("builtin Map<object,int> <- Map<string,int> = %+v, want Found", res)
	}
	// Non-function argument to a function-typed param rejects.
	res = reg.matchCall([]Candidate{mkCand([]CallParam{cp(scoreFunc)}, false, intH)},
		[]CallArg{argOf(intH)}, plain, ctx)
	if res.Status != MatchNone {
		t.Errorf("int -> funcpoint param = %+v, want None", res)
	}
	// Mode/status spellings are diagnostic surface.
	if CallStart.String() != "start" || CallWait.String() != "wait" ||
		CallExpression.String() != "expression" || CallPlain.String() != "plain" ||
		CallMode(99).String() != "unknown" {
		t.Errorf("CallMode spellings drifted")
	}
	if MatchFound.String() != "found" || MatchAmbiguous.String() != "ambiguous" ||
		MatchNone.String() != "none" || MatchStatus(99).String() != "none" {
		t.Errorf("MatchStatus spellings drifted")
	}
}

func TestVisibleBuiltinCandidates(t *testing.T) {
	lib := func(path string) *ast.File { return &ast.File{Path: path} }
	project := &ast.File{Path: "project/Main.fcg", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
		{Lib: true, Path: `"Lib2.fcc"`, Alias: "Lib2"},
	}}
	reg := Build([]*ast.File{project},
		[]*ast.File{lib("Lib.fcc"), lib("Lib2.fcc")}, nil, nil)
	from := reg.SourceModule("project/Main.fcg")
	inLib := Candidate{Module: "Lib.fcc"}
	inLib2 := Candidate{Module: "Lib2.fcc"}
	inOther := Candidate{Module: "Other.fcc"}

	// Single candidate in an unimported module is filtered:
	// bare builtin names require importing their module.
	vis, amb := reg.visibleBuiltinCandidates(from, "Length", []Candidate{inOther})
	if amb || len(vis) != 0 {
		t.Fatalf("single unimported = %v/%v, want 0/false", vis, amb)
	}
	// Single candidate in an imported module passes through.
	vis, amb = reg.visibleBuiltinCandidates(from, "Length", []Candidate{inLib})
	if amb || len(vis) != 1 {
		t.Fatalf("single imported = %v/%v, want 1/false", vis, amb)
	}
	// Two candidates in one imported module stay.
	vis, amb = reg.visibleBuiltinCandidates(from, "Length", []Candidate{inLib, inLib})
	if amb || len(vis) != 2 {
		t.Fatalf("same-module pair = %d/%v, want 2/false", len(vis), amb)
	}
	// Two imported modules exporting the name: package-ambiguous
	// before arguments are even considered.
	vis, amb = reg.visibleBuiltinCandidates(from, "Length", []Candidate{inLib, inLib2})
	if !amb || len(vis) != 0 {
		t.Fatalf("two modules = %d/%v, want 0/true", len(vis), amb)
	}
	// None imported: no candidates (stock resolves bare names
	// only through an imported package).
	vis, amb = reg.visibleBuiltinCandidates(from, "Length", []Candidate{inOther, inOther})
	if amb || len(vis) != 0 {
		t.Fatalf("unimported pair = %d/%v, want 0/false", len(vis), amb)
	}
}

func TestDisambiguateFuncValue(t *testing.T) {
	intH := ScalarType(dialect.BuiltinInt)
	strH := ScalarType(dialect.BuiltinString)
	cands := []FuncValueCandidate{
		{Slot: 0, Sig: FuncTypePayload{Params: []ParamType{{Type: intH}}, Result: intH, HasResult: true}},
		{Slot: 1, Sig: FuncTypePayload{Params: []ParamType{{Type: strH}}, Result: intH, HasResult: true}},
	}
	// Expected type pins the unique matching overload.
	idx, st := DisambiguateFuncValue(cands, &cands[1].Sig)
	if st != MatchFound || idx != 1 {
		t.Errorf("expected sig pin = %d/%v, want 1/Found", idx, st)
	}
	// No expected type with two same-name candidates: ambiguous.
	idx, st = DisambiguateFuncValue(cands, nil)
	if st != MatchAmbiguous {
		t.Errorf("no expected = %d/%v, want Ambiguous", idx, st)
	}
	// Expected type matching none.
	other := FuncTypePayload{Params: []ParamType{{Type: strH}}, Result: strH, HasResult: true}
	idx, st = DisambiguateFuncValue(cands, &other)
	if st != MatchNone {
		t.Errorf("unmatched expected = %d/%v, want None", idx, st)
	}
	// Single candidate without expected type selects it.
	idx, st = DisambiguateFuncValue(cands[:1], nil)
	if st != MatchFound || idx != 0 {
		t.Errorf("single = %d/%v, want 0/Found", idx, st)
	}
	// Two identical signatures remain ambiguous even with expected.
	dup := []FuncValueCandidate{cands[0], {Slot: 5, Sig: cands[0].Sig}}
	idx, st = DisambiguateFuncValue(dup, &cands[0].Sig)
	if st != MatchAmbiguous {
		t.Errorf("duplicate sigs = %d/%v, want Ambiguous", idx, st)
	}
	// Single candidate with a mismatched expected type still
	// binds (stock probe 2026-12-30: unique func value binds
	// regardless of expected signature; strict positions
	// reject later at compatibility).
	idx, st = DisambiguateFuncValue(cands[:1], &other)
	if st != MatchFound || idx != 0 {
		t.Errorf("single+mismatch = %d/%v, want 0/Found (stock unique-bind)", idx, st)
	}
}

func TestCandidateFromDecl(t *testing.T) {
	reg, _ := derivedFixture(t)
	// ScoreFunc is a named funcpoint in the type fixture.
	ents := reg.Entries(KindFuncPoint, "ScoreFunc")
	if len(ents) != 1 {
		t.Fatalf("ScoreFunc entries = %d", len(ents))
	}
	cand, ok := reg.candidateFromDecl(ents[0].Symbol.ID)
	if !ok || !cand.HasTarget || cand.Target != ents[0].Symbol.ID {
		t.Fatalf("funcpoint candidate = %+v/%v", cand, ok)
	}
	if cand.Async || len(cand.Params) != 1 || cand.Params[0].Out || cand.Params[0].HasDefault ||
		!cand.HasResult {
		t.Fatalf("funcpoint candidate shape = %+v", cand)
	}

	// Inline registry: header func with a literal default and a
	// graph func with an out param.
	files := []*ast.File{
		{Path: "project/H.fcc", HeaderDecls: []ast.Decl{
			&ast.FuncHeaderDecl{Name: "Clamp", Sig: ast.Signature{
				Params: []ast.ParamWithOut{
					{Name: "v", Type: namedType("int")},
					{Name: "lo", Type: namedType("int"), Default: &ast.LiteralExpr{Kind: ast.LitInt, Text: "0", Value: ast.ParseLiteralValue(dialect.LitInt, "0", false)}},
					{Name: "hi", Type: namedType("int"), Default: &ast.IdentExpr{Name: "Max"}},
				},
				Result: ptr(namedType("int")),
			}},
		}},
	}
	reg2 := Build(files, nil, nil, nil)
	ents2 := reg2.Entries(KindFunc, "Clamp")
	if len(ents2) != 1 {
		t.Fatalf("Clamp entries = %d", len(ents2))
	}
	cand2, ok := reg2.candidateFromDecl(ents2[0].Symbol.ID)
	if !ok || len(cand2.Params) != 3 {
		t.Fatalf("header candidate = %+v/%v", cand2, ok)
	}
	if cand2.Params[0].HasDefault || !cand2.Params[1].HasDefault || cand2.Params[2].HasDefault {
		t.Errorf("defaults: got %v/%v/%v want false/true/false (basicLit only)",
			cand2.Params[0].HasDefault, cand2.Params[1].HasDefault, cand2.Params[2].HasDefault)
	}
	// Unknown targets fail closed.
	if _, ok := reg2.candidateFromDecl(SymbolID{
		Module: Module{Origin: OriginProject, Path: "project/H.fcc"}, Kind: KindFunc, Name: "Nope",
	}); ok {
		t.Errorf("unknown decl must not build a candidate")
	}
}

func TestRefCallPayload(t *testing.T) {
	intH := ScalarType(dialect.BuiltinInt)
	target := SymbolID{Module: Module{Origin: OriginProject, Path: "project/Types.fcc"}, Kind: KindFunc, Owner: "G", Name: "Run"}
	ref := NewCallRef(target, true, CallStart, intH, true)
	if ref.Kind != RefCall || !ref.Validate() {
		t.Fatalf("call ref = %+v kind=%v", ref, ref.Kind)
	}
	p, ok := ref.Payload.(*CallRefPayload)
	if !ok || p.Target != target || !p.HasTarget || p.Mode != CallStart ||
		!p.HasResult || !SameType(p.Result, intH) {
		t.Fatalf("call payload = %+v", ref.Payload)
	}
	if RefCall.String() != "call" {
		t.Errorf("RefCall.String() = %q", RefCall.String())
	}
}

// TestAgreedParamTypeViabilityFilter pins expected-type
// propagation for contextual literals at the mechanism
// level: candidates that cannot take the call (arity with
// unfillable trailing params, or call mode) do not vote on
// the agreed parameter type, so a bare-brace literal retypes
// against the sole remaining candidate. Same-name overloads
// are stock-rejected at declaration and same-module builtin
// duplicates do not exist in BuiltinSymbol, so this pins the
// bindAfterType filter over hand-built candidates.
func TestAgreedParamTypeViabilityFilter(t *testing.T) {
	c := &checker{}
	intH := sc(dialect.BuiltinInt)
	floatList := ListType(sc(dialect.BuiltinFloat))
	bigList := ListType(sc(dialect.BuiltinBigFloat))
	cands := []Candidate{
		{Params: []CallParam{{Type: floatList}, {Type: intH}}, HasResult: true, Result: intH},
		{Params: []CallParam{{Type: bigList}}, HasResult: true, Result: intH},
	}
	got, ok := c.agreedParamType(cands, 0, 1, CallExpression)
	if !ok || !SameType(got, bigList) {
		t.Errorf("agreed = %+v/%v, want List<BigFloat> (arity-unique candidate)", got, ok)
	}
	// Mode filter: an async candidate cannot take a plain
	// expression call, so it must not veto either.
	cands[0].Params = []CallParam{{Type: floatList}}
	cands[0].Async = true
	got, ok = c.agreedParamType(cands, 0, 1, CallExpression)
	if !ok || !SameType(got, bigList) {
		t.Errorf("mode-filtered agreed = %+v/%v, want List<BigFloat>", got, ok)
	}
	// Two viable disagreeing candidates still veto.
	cands[0].Async = false
	if _, ok := c.agreedParamType(cands, 0, 1, CallExpression); ok {
		t.Error("viable disagreement must not agree")
	}
}

// TestCheckerFuncValueReturnSignatureLax pins stock behavior
// (probe 2026-12-30): returning a func value whose signature
// differs from the declared result func type is ACCEPTED
// (params and result both unchecked, member and bare-ident
// forms alike, plain local reads too), while decl-init,
// assignment, and call-arg positions reject the mismatch.
func TestCheckerFuncValueReturnSignatureLax(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	lib := parse(1, "Assets/Lib.fcg", `
static graph G {
  func F(a int) int { return a }
}
`)
	cases := []struct {
		name       string
		body       string
		wantReject bool
	}{
		{"ret-member-param-mismatch", `
  func Pick() func(a float) int { return G.F }
`, false},
		{"ret-member-result-mismatch", `
  func Pick() func(a int) string { return G.F }
`, false},
		{"ret-bare-mismatch", `
  func F(a int) int { return a }
  func Pick() func(a float) int { return F }
`, false},
		{"ret-local-mismatch", `
  func Pick() func(a string) int {
    var f func(a int) int = G.F
    return f
  }
`, false},
		{"ret-exact", `
  func Pick() func(a int) int { return G.F }
`, false},
		{"decl-init-mismatch", `
  func Pick() int {
    var f func(a string) int = G.F
    return f("x")
  }
`, true},
		{"assign-stmt-mismatch", `
  func Pick() int {
    var f func(a string) int
    f = G.F
    return f("x")
  }
`, true},
		{"callarg-mismatch", `
  func Take(f func(a float) int) int { return f(1.5) }
  func Call() int { return Take(G.F) }
`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			main := parse(2, "Assets/Main.fcg", `
import "./Lib.fcg" as G

[platform_server]
graph Main {
`+tc.body+`
}
`)
			reg := Build([]*ast.File{main, lib}, nil, nil, nil)
			res := CheckProgram(reg, []*ast.File{main, lib}, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean (stock accepts)", res.Diags.Items())
			}
		})
	}
}
