package sema_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-call-candidates red tests. Semantics: V1 bind/binding_calls.go
// bindCall + acceptCallMode (unique-match-or-fail, trailing
// default fill, out-flag pairing), bind/source_types.go
// bindFunctionValue disambiguation. Default params are the
// OB56 delta inventoried here (GRAMMAR §6.3: = basicLit only).

func cp(t sema.TypeHandle) sema.CallParam { return sema.CallParam{Type: t} }
func cpDef(t sema.TypeHandle) sema.CallParam {
	return sema.CallParam{Type: t, HasDefault: true}
}
func cpOut(t sema.TypeHandle) sema.CallParam { return sema.CallParam{Type: t, Out: true} }

func mkCand(params []sema.CallParam, async bool, result sema.TypeHandle) sema.Candidate {
	return sema.Candidate{
		Params: params, Async: async,
		Result: result, HasResult: result.Valid(),
	}
}

func argOf(h sema.TypeHandle) sema.CallArg {
	return sema.CallArg{Value: sema.RuntimeValue(h)}
}
func outArg(name string) sema.CallArg { return sema.CallArg{OutName: name} }

func TestMatchCallUniqueness(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)
	fltH := sema.ScalarType(dialect.BuiltinFloat)
	bigH := sema.ScalarType(dialect.BuiltinBigFloat)
	ctx := sema.MatchContext{}

	// Exactly one exact candidate.
	res := reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(intH)}, false, intH)},
		[]sema.CallArg{argOf(intH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchFound || res.Index != 0 || res.FilledDefaults != 0 {
		t.Fatalf("exact match = %+v", res)
	}
	// Assignable (not just identical) argument conversions count.
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(fltH)}, false, fltH)},
		[]sema.CallArg{argOf(intH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchFound {
		t.Fatalf("int->float param = %+v, want Found", res)
	}
	// No candidate accepts the argument.
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(intH)}, false, intH)},
		[]sema.CallArg{argOf(strH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("string->int param = %+v, want None", res)
	}
	// Second candidate also matches: ambiguous, never first-wins.
	res = reg.MatchCall([]sema.Candidate{
		mkCand([]sema.CallParam{cp(intH)}, false, intH),
		mkCand([]sema.CallParam{cp(bigH)}, false, bigH),
	}, []sema.CallArg{argOf(intH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchAmbiguous {
		t.Fatalf("two matches = %+v, want Ambiguous", res)
	}
	// First rejects, second accepts: second wins. (A string
	// param would also accept the int argument under V1's
	// string rule and make this ambiguous — by design there.)
	res = reg.MatchCall([]sema.Candidate{
		mkCand([]sema.CallParam{cp(sema.ScalarType(dialect.BuiltinBool))}, false, intH),
		mkCand([]sema.CallParam{cp(intH)}, false, intH),
	}, []sema.CallArg{argOf(intH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchFound || res.Index != 1 {
		t.Fatalf("second-wins = %+v, want Found/1", res)
	}
	// A candidate with an unresolved param type never matches.
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(sema.TypeHandle{})}, false, intH)},
		[]sema.CallArg{argOf(intH)}, sema.CallPlain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("invalid param type = %+v, want None", res)
	}
}

func TestMatchCallDefaultsAndOut(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)
	ctx := sema.MatchContext{}
	plain := sema.CallPlain

	// Trailing defaults fill missing arguments.
	res := reg.MatchCall([]sema.Candidate{{
		Params: []sema.CallParam{cp(intH), cpDef(intH), cpDef(strH)}, HasResult: true, Result: intH,
	}}, []sema.CallArg{argOf(intH)}, plain, ctx)
	if res.Status != sema.MatchFound || res.FilledDefaults != 2 {
		t.Fatalf("defaults fill = %+v, want Found/2", res)
	}
	// A required param after a defaulted one cannot be skipped.
	res = reg.MatchCall([]sema.Candidate{{
		Params: []sema.CallParam{cpDef(intH), cp(intH)}, HasResult: true, Result: intH,
	}}, nil, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("non-trailing default = %+v, want None", res)
	}
	// Out params never fill from defaults.
	res = reg.MatchCall([]sema.Candidate{{
		Params:    []sema.CallParam{cp(intH), {Type: intH, Out: true, HasDefault: true}},
		HasResult: true, Result: intH,
	}}, []sema.CallArg{argOf(intH)}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("out default fill = %+v, want None", res)
	}
	// Out pairing is by flag: out arg <-> out param only.
	res = reg.MatchCall([]sema.Candidate{{Params: []sema.CallParam{cpOut(intH)}}},
		[]sema.CallArg{outArg("x")}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Fatalf("out/out = %+v, want Found", res)
	}
	res = reg.MatchCall([]sema.Candidate{{Params: []sema.CallParam{cp(intH)}}},
		[]sema.CallArg{outArg("x")}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("out arg to value param = %+v, want None", res)
	}
	res = reg.MatchCall([]sema.Candidate{{Params: []sema.CallParam{cpOut(intH)}}},
		[]sema.CallArg{argOf(intH)}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("value arg to out param = %+v, want None", res)
	}
	// Duplicate out-var names never match (V1 validCallOutputs).
	res = reg.MatchCall([]sema.Candidate{{Params: []sema.CallParam{cpOut(intH), cpOut(intH)}}},
		[]sema.CallArg{outArg("x"), outArg("x")}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Fatalf("duplicate out names = %+v, want None", res)
	}
}

func TestMatchCallModes(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := sema.ScalarType(dialect.BuiltinInt)
	syncRes := mkCand(nil, false, intH)
	syncVoid := mkCand(nil, false, sema.TypeHandle{})
	asyncRes := mkCand(nil, true, intH)
	args := []sema.CallArg{}
	cases := []struct {
		desc string
		cand sema.Candidate
		mode sema.CallMode
		ctx  sema.MatchContext
		ok   bool
	}{
		{"start needs async", syncRes, sema.CallStart, sema.MatchContext{}, false},
		{"start async", asyncRes, sema.CallStart, sema.MatchContext{}, true},
		{"wait needs async ctx", asyncRes, sema.CallWait, sema.MatchContext{}, false},
		{"wait async+ctx", asyncRes, sema.CallWait, sema.MatchContext{AsyncContext: true}, true},
		{"expr needs result", syncVoid, sema.CallExpression, sema.MatchContext{}, false},
		{"expr sync result", syncRes, sema.CallExpression, sema.MatchContext{}, true},
		{"expr rejects async", asyncRes, sema.CallExpression, sema.MatchContext{AsyncContext: true}, false},
		{"plain sync", syncVoid, sema.CallPlain, sema.MatchContext{}, true},
		{"plain async no ctx", asyncRes, sema.CallPlain, sema.MatchContext{}, false},
		{"plain async in ctx", asyncRes, sema.CallPlain, sema.MatchContext{AsyncContext: true}, true},
	}
	for _, tc := range cases {
		res := reg.MatchCall([]sema.Candidate{tc.cand}, args, tc.mode, tc.ctx)
		want := sema.MatchNone
		if tc.ok {
			want = sema.MatchFound
		}
		if res.Status != want {
			t.Errorf("%s: status=%v, want %v", tc.desc, res.Status, want)
		}
	}
}

func TestMatchCallArgSpecialCases(t *testing.T) {
	reg, from := derivedFixture(t)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)
	objH := sema.ScalarType(dialect.BuiltinObject)
	ctx := sema.MatchContext{}
	plain := sema.CallPlain

	// Nil to nullable param types only.
	pairCand := []sema.Candidate{mkCand([]sema.CallParam{cp(byName("Pair"))}, false, intH)}
	res := reg.MatchCall(pairCand, []sema.CallArg{{Value: sema.NilCastValue()}}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("nil->tuple param = %+v, want Found", res)
	}
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(byName("Mood"))}, false, intH)},
		[]sema.CallArg{{Value: sema.NilCastValue()}}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Errorf("nil->enum param = %+v, want None", res)
	}
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(intH)}, false, intH)},
		[]sema.CallArg{{Value: sema.NilCastValue()}}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Errorf("nil->int param = %+v, want None", res)
	}

	// Function-typed params: signature equivalence or nil.
	scoreFunc := byName("ScoreFunc")
	inline := funcHandle(t, reg, from, false,
		[]ast.ParamWithOut{{Name: "v", Type: namedType("int")}}, "int")
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(scoreFunc)}, false, intH)},
		[]sema.CallArg{argOf(inline)}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("inline sig -> funcpoint param = %+v, want Found", res)
	}
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(scoreFunc)}, false, intH)},
		[]sema.CallArg{{Value: sema.NilCastValue()}}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("nil -> funcpoint param = %+v, want Found", res)
	}
	wrongSig := funcHandle(t, reg, from, false,
		[]ast.ParamWithOut{{Name: "v", Type: namedType("string")}}, "int")
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(scoreFunc)}, false, intH)},
		[]sema.CallArg{argOf(wrongSig)}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Errorf("wrong sig -> funcpoint param = %+v, want None", res)
	}

	// Builtin erased collections: List<object> param accepts any
	// list or a tuple value; non-builtin candidates do not.
	erased := sema.Candidate{Builtin: true, Params: []sema.CallParam{cp(listTypeOf(objH))}}
	res = reg.MatchCall([]sema.Candidate{erased},
		[]sema.CallArg{argOf(listTypeOf(intH))}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("builtin List<object> <- List<int> = %+v, want Found", res)
	}
	res = reg.MatchCall([]sema.Candidate{erased},
		[]sema.CallArg{argOf(byName("Pair"))}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("builtin List<object> <- tuple = %+v, want Found", res)
	}
	plainCand := mkCand([]sema.CallParam{cp(listTypeOf(objH))}, false, intH)
	// V1 canAssign object rule reaches container elements, so a
	// plain List<object> param also accepts List<int>; the
	// builtin-only distinction is the tuple case below.
	res = reg.MatchCall([]sema.Candidate{plainCand},
		[]sema.CallArg{argOf(listTypeOf(intH))}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("non-builtin List<object> <- List<int> = %+v, want Found (object rule)", res)
	}
	res = reg.MatchCall([]sema.Candidate{plainCand},
		[]sema.CallArg{argOf(byName("Pair"))}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Errorf("non-builtin List<object> <- tuple = %+v, want None (builtin-only rule)", res)
	}
	// Map<object,_> builtin param accepts any map.
	mapErased := sema.Candidate{Builtin: true, Params: []sema.CallParam{
		cp(sema.MapType(objH, intH))}}
	res = reg.MatchCall([]sema.Candidate{mapErased},
		[]sema.CallArg{argOf(sema.MapType(strH, intH))}, plain, ctx)
	if res.Status != sema.MatchFound {
		t.Errorf("builtin Map<object,int> <- Map<string,int> = %+v, want Found", res)
	}
	// Non-function argument to a function-typed param rejects.
	res = reg.MatchCall([]sema.Candidate{mkCand([]sema.CallParam{cp(scoreFunc)}, false, intH)},
		[]sema.CallArg{argOf(intH)}, plain, ctx)
	if res.Status != sema.MatchNone {
		t.Errorf("int -> funcpoint param = %+v, want None", res)
	}
	// Mode/status spellings are diagnostic surface.
	if sema.CallStart.String() != "start" || sema.CallWait.String() != "wait" ||
		sema.CallExpression.String() != "expression" || sema.CallPlain.String() != "plain" ||
		sema.CallMode(99).String() != "unknown" {
		t.Errorf("CallMode spellings drifted")
	}
	if sema.MatchFound.String() != "found" || sema.MatchAmbiguous.String() != "ambiguous" ||
		sema.MatchNone.String() != "none" || sema.MatchStatus(99).String() != "none" {
		t.Errorf("MatchStatus spellings drifted")
	}
}

func TestVisibleBuiltinCandidates(t *testing.T) {
	lib := func(path string) *ast.File { return &ast.File{Path: path} }
	project := &ast.File{Path: "project/Main.fcg", Imports: []*ast.ImportDecl{
		{Lib: true, Path: `"Lib.fcc"`, Alias: "Lib"},
		{Lib: true, Path: `"Lib2.fcc"`, Alias: "Lib2"},
	}}
	reg := sema.Build([]*ast.File{project},
		[]*ast.File{lib("Lib.fcc"), lib("Lib2.fcc")}, nil, nil)
	from := reg.SourceModule("project/Main.fcg")
	inLib := sema.Candidate{Module: "Lib.fcc"}
	inLib2 := sema.Candidate{Module: "Lib2.fcc"}
	inOther := sema.Candidate{Module: "Other.fcc"}

	// Single candidate passes through untouched (V1 quirk).
	vis, amb := reg.VisibleBuiltinCandidates(from, "Length", []sema.Candidate{inOther})
	if amb || len(vis) != 1 {
		t.Fatalf("single passthrough = %v/%v, want 1/false", vis, amb)
	}
	// Two candidates in one imported module stay.
	vis, amb = reg.VisibleBuiltinCandidates(from, "Length", []sema.Candidate{inLib, inLib})
	if amb || len(vis) != 2 {
		t.Fatalf("same-module pair = %d/%v, want 2/false", len(vis), amb)
	}
	// Two imported modules exporting the name: package-ambiguous
	// before arguments are even considered (V1 rule).
	vis, amb = reg.VisibleBuiltinCandidates(from, "Length", []sema.Candidate{inLib, inLib2})
	if !amb || len(vis) != 0 {
		t.Fatalf("two modules = %d/%v, want 0/true", len(vis), amb)
	}
	// None imported: no candidates (stock resolves bare names
	// only through an imported package).
	vis, amb = reg.VisibleBuiltinCandidates(from, "Length", []sema.Candidate{inOther, inOther})
	if amb || len(vis) != 0 {
		t.Fatalf("unimported pair = %d/%v, want 0/false", len(vis), amb)
	}
}

func TestDisambiguateFuncValue(t *testing.T) {
	intH := sema.ScalarType(dialect.BuiltinInt)
	strH := sema.ScalarType(dialect.BuiltinString)
	cands := []sema.FuncValueCandidate{
		{Slot: 0, Sig: sema.FuncTypePayload{Params: []sema.ParamType{{Type: intH}}, Result: intH, HasResult: true}},
		{Slot: 1, Sig: sema.FuncTypePayload{Params: []sema.ParamType{{Type: strH}}, Result: intH, HasResult: true}},
	}
	// Expected type pins the unique matching overload.
	idx, st := sema.DisambiguateFuncValue(cands, &cands[1].Sig)
	if st != sema.MatchFound || idx != 1 {
		t.Errorf("expected sig pin = %d/%v, want 1/Found", idx, st)
	}
	// No expected type with two same-name candidates: ambiguous.
	idx, st = sema.DisambiguateFuncValue(cands, nil)
	if st != sema.MatchAmbiguous {
		t.Errorf("no expected = %d/%v, want Ambiguous", idx, st)
	}
	// Expected type matching none.
	other := sema.FuncTypePayload{Params: []sema.ParamType{{Type: strH}}, Result: strH, HasResult: true}
	idx, st = sema.DisambiguateFuncValue(cands, &other)
	if st != sema.MatchNone {
		t.Errorf("unmatched expected = %d/%v, want None", idx, st)
	}
	// Single candidate without expected type selects it.
	idx, st = sema.DisambiguateFuncValue(cands[:1], nil)
	if st != sema.MatchFound || idx != 0 {
		t.Errorf("single = %d/%v, want 0/Found", idx, st)
	}
	// Two identical signatures remain ambiguous even with expected.
	dup := []sema.FuncValueCandidate{cands[0], {Slot: 5, Sig: cands[0].Sig}}
	idx, st = sema.DisambiguateFuncValue(dup, &cands[0].Sig)
	if st != sema.MatchAmbiguous {
		t.Errorf("duplicate sigs = %d/%v, want Ambiguous", idx, st)
	}
}

func TestCandidateFromDecl(t *testing.T) {
	reg, _ := derivedFixture(t)
	// ScoreFunc is a named funcpoint in the type fixture.
	ents := reg.Entries(sema.KindFuncPoint, "ScoreFunc")
	if len(ents) != 1 {
		t.Fatalf("ScoreFunc entries = %d", len(ents))
	}
	cand, ok := reg.CandidateFromDecl(ents[0].Symbol.ID)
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
	reg2 := sema.Build(files, nil, nil, nil)
	ents2 := reg2.Entries(sema.KindFunc, "Clamp")
	if len(ents2) != 1 {
		t.Fatalf("Clamp entries = %d", len(ents2))
	}
	cand2, ok := reg2.CandidateFromDecl(ents2[0].Symbol.ID)
	if !ok || len(cand2.Params) != 3 {
		t.Fatalf("header candidate = %+v/%v", cand2, ok)
	}
	if cand2.Params[0].HasDefault || !cand2.Params[1].HasDefault || cand2.Params[2].HasDefault {
		t.Errorf("defaults: got %v/%v/%v want false/true/false (basicLit only)",
			cand2.Params[0].HasDefault, cand2.Params[1].HasDefault, cand2.Params[2].HasDefault)
	}
	// Unknown targets fail closed.
	if _, ok := reg2.CandidateFromDecl(sema.SymbolID{
		Origin: sema.OriginProject, Module: "project/H.fcc", Kind: sema.KindFunc, Name: "Nope",
	}); ok {
		t.Errorf("unknown decl must not build a candidate")
	}
}

func TestRefCallPayload(t *testing.T) {
	intH := sema.ScalarType(dialect.BuiltinInt)
	target := sema.SymbolID{Origin: sema.OriginProject, Module: "project/Types.fcc", Kind: sema.KindFunc, Owner: "G", Name: "Run"}
	ref := sema.NewCallRef(target, true, sema.CallStart, intH, true)
	if ref.Kind != sema.RefCall || !ref.Validate() {
		t.Fatalf("call ref = %+v kind=%v", ref, ref.Kind)
	}
	p, ok := ref.Payload.(*sema.CallRefPayload)
	if !ok || p.Target != target || !p.HasTarget || p.Mode != sema.CallStart ||
		!p.HasResult || !sema.SameType(p.Result, intH) {
		t.Fatalf("call payload = %+v", ref.Payload)
	}
	if sema.RefCall.String() != "call" {
		t.Errorf("RefCall.String() = %q", sema.RefCall.String())
	}
}
