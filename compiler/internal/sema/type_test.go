package sema_test

import (
	"path/filepath"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
)

// sema-type-assign red tests. Semantics: V1 bind/type_model.go +
// bind/source_types.go (drift audit 15.12, 15.22), translated
// from string types to typed handles. V1's own
// compiler/type_model_test.go cases (enum carrier inference by
// member literal kind; LoopIndexType accept/reject sets) are
// translated in TestScalarCarrierEnumInference and
// TestLoopIndexType.

func typeFixtureRegistry(t *testing.T) *sema.Registry {
	t.Helper()
	// package dir: internal/sema -> compiler root is ../..
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-type-assign")
	project := parseFixtureAt(t, root, "project/Types.fcc")
	builtin := parseFixtureAt(t, root, "builtin/Lib.fcc")
	for _, f := range builtin {
		f.Path = filepath.Base(f.Path)
	}
	return sema.Build(project, builtin, nil, nil)
}

func namedType(name string) ast.DomainType {
	return ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: name}}
}

func typeModule(t *testing.T, reg *sema.Registry) sema.Module {
	t.Helper()
	return reg.SourceModule("project/Types.fcc")
}

func resolveOK(t *testing.T, reg *sema.Registry, from sema.Module, dt ast.DomainType) sema.TypeHandle {
	t.Helper()
	h, ok := reg.ResolveType(from, dt)
	if !ok || !h.Valid() {
		t.Fatalf("ResolveType(%+v) = %+v/%v, want valid handle", dt.Type, h, ok)
	}
	return h
}

func TestResolveTypeHandles(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)

	// Scalar carrier spellings resolve through the dialect table.
	h := resolveOK(t, reg, from, namedType("int"))
	if p, ok := h.Payload.(*sema.ScalarTypePayload); !ok || p.Carrier != dialect.BuiltinInt {
		t.Fatalf("int handle = %+v", h.Payload)
	}
	// Named project enum.
	h = resolveOK(t, reg, from, namedType("Mood"))
	if p, ok := h.Payload.(*sema.NamedTypePayload); !ok || p.Target.Kind != sema.KindEnum || p.Target.Name != "Mood" {
		t.Fatalf("Mood handle = %+v", h.Payload)
	}
	// Builtin enum resolves through the prelude fallback.
	h = resolveOK(t, reg, from, namedType("BuiltinEnum"))
	if p, ok := h.Payload.(*sema.NamedTypePayload); !ok || p.Target.Origin != sema.OriginBuiltin {
		t.Fatalf("BuiltinEnum handle = %+v", h.Payload)
	}
	// Unknown names are invalid handles, never guesses.
	if h, ok := reg.ResolveType(from, namedType("NoSuchType")); ok || h.Valid() {
		t.Fatalf("unknown type = %+v/%v, want invalid", h, ok)
	}
	// Collections and inline function types are structural.
	listDT := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List",
		Family: ast.FamilyList, Args: []ast.DomainType{namedType("int")}}}
	h = resolveOK(t, reg, from, listDT)
	if _, ok := h.Payload.(*sema.ListTypePayload); !ok {
		t.Fatalf("List<int> handle = %+v", h.Payload)
	}
	funcDT := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeFunc, Func: &ast.FuncTypeRef{
		Sig: ast.Signature{
			Params: []ast.ParamWithOut{{Name: "v", Type: namedType("int")}},
			Result: ptr(namedType("int")),
		},
	}}}
	h = resolveOK(t, reg, from, funcDT)
	if _, ok := h.Payload.(*sema.FuncTypePayload); !ok {
		t.Fatalf("inline func handle = %+v", h.Payload)
	}
}

func ptr[T any](v T) *T { return &v }

func TestSameType(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	intH := resolveOK(t, reg, from, namedType("int"))
	intH2 := resolveOK(t, reg, from, namedType("int"))
	if !sema.SameType(intH, intH2) {
		t.Errorf("int must equal int")
	}
	mood := resolveOK(t, reg, from, namedType("Mood"))
	plain := resolveOK(t, reg, from, namedType("PlainRank"))
	if sema.SameType(mood, plain) {
		t.Errorf("distinct enums must not be same type")
	}
	if sema.SameType(sema.TypeHandle{}, intH) || sema.SameType(intH, sema.TypeHandle{}) {
		t.Errorf("invalid handle is same as nothing")
	}
}

// Translated from V1 TestEnumCarrierInference: member literal
// kinds infer the enum base (int / string / Color) when no
// [element] decorator declares it.
func TestScalarCarrierEnumInference(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	cases := []struct {
		name string
		want dialect.BuiltinType
	}{
		{"Mood", dialect.BuiltinString},   // [element string]
		{"PlainRank", dialect.BuiltinInt}, // int members, no decorator
		{"Shade", dialect.BuiltinColor},   // color members
		{"BuiltinEnum", dialect.BuiltinInt},
	}
	for _, tc := range cases {
		h := resolveOK(t, reg, from, namedType(tc.name))
		got, ok := reg.ScalarCarrier(h)
		if !ok || got != tc.want {
			t.Errorf("%s ScalarCarrier = %v/%v, want %v", tc.name, got, ok, tc.want)
		}
	}
	// Nominal chain: Dog -> Animal -> object.
	dog := resolveOK(t, reg, from, namedType("Dog"))
	if got, ok := reg.ScalarCarrier(dog); !ok || got != dialect.BuiltinObject {
		t.Errorf("Dog ScalarCarrier = %v/%v, want object", got, ok)
	}
	// Reference-like types have no scalar carrier.
	view := resolveOK(t, reg, from, namedType("View"))
	if _, ok := reg.ScalarCarrier(view); ok {
		t.Errorf("component must have no scalar carrier")
	}
	listDT := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List",
		Family: ast.FamilyList, Args: []ast.DomainType{namedType("int")}}}
	if _, ok := reg.ScalarCarrier(resolveOK(t, reg, from, listDT)); ok {
		t.Errorf("List<int> must have no scalar carrier")
	}
}

func TestNilCastDefault(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	// (nil as Mood) defaults to the string zero of its carrier chain.
	mood := resolveOK(t, reg, from, namedType("Mood"))
	if got, ok := reg.NilCastDefault(mood); !ok || got != dialect.BuiltinString {
		t.Errorf("NilCastDefault(Mood) = %v/%v, want string", got, ok)
	}
	view := resolveOK(t, reg, from, namedType("View"))
	if _, ok := reg.NilCastDefault(view); ok {
		t.Errorf("NilCastDefault(View) must be absent (nil)")
	}
}

// Translated from V1 TestLoopIndexTypes.
func TestLoopIndexType(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	for _, name := range []string{"int", "float", "Number"} {
		h := resolveOK(t, reg, from, namedType(name))
		if !sema.LoopIndexType(h) {
			t.Errorf("LoopIndexType(%s) = false, want true", name)
		}
	}
	for _, name := range []string{"string", "int64", "BigFloat", "bool"} {
		h := resolveOK(t, reg, from, namedType(name))
		if sema.LoopIndexType(h) {
			t.Errorf("LoopIndexType(%s) = true, want false", name)
		}
	}
}

func TestAssignableMatrix(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	byName := func(n string) sema.TypeHandle { return resolveOK(t, reg, from, namedType(n)) }
	listOf := func(n string) sema.TypeHandle {
		return resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{
			Kind: ast.TypeGeneric, Name: "List", Family: ast.FamilyList,
			Args: []ast.DomainType{namedType(n)},
		}})
	}
	cases := []struct {
		desc         string
		want, actual sema.TypeHandle
		inContainer  bool
		ok           bool
	}{
		{"int<-int", byName("int"), byName("int"), false, true},
		{"BigFloat<-int", byName("BigFloat"), byName("int"), false, true},
		{"BigFloat<-int64", byName("BigFloat"), byName("int64"), false, true},
		{"BigFloat<-float", byName("BigFloat"), byName("float"), false, true},
		{"BigFloat<-int in container blocked", byName("BigFloat"), byName("int"), true, false},
		{"BigFloat<-Number", byName("BigFloat"), byName("Number"), false, true},
		{"BigFloat<-Number in container blocked", byName("BigFloat"), byName("Number"), true, false},
		{"Number<-BigFloat", byName("Number"), byName("BigFloat"), false, true},
		{"Number<-int64", byName("Number"), byName("int64"), false, true},
		{"int<-Number rejected", byName("int"), byName("Number"), false, false},
		{"float<-Number rejected", byName("float"), byName("Number"), false, false},
		{"float<-BigFloat rejected", byName("float"), byName("BigFloat"), false, false},
		{"float<-int", byName("float"), byName("int"), false, true},
		{"int64<-int", byName("int64"), byName("int"), false, true},
		{"int<-float rejected", byName("int"), byName("float"), false, false},
		{"int<-Type", byName("int"), byName("Type"), false, true},
		{"ScriptID<-StaticScriptID", byName("ScriptID"), byName("StaticScriptID"), false, true},
		{"string accepts any valid", byName("string"), byName("int"), false, true},
		{"string<-enum", byName("string"), byName("Mood"), false, true},
		{"enum->carrier", byName("string"), byName("Mood"), false, true},
		{"PlainRank->int carrier", byName("int"), byName("PlainRank"), false, true},
		{"Mood->int wrong carrier", byName("int"), byName("Mood"), false, false},
		{"nominal child->parent", byName("Animal"), byName("Dog"), false, true},
		{"nominal parent<-child reversed", byName("Dog"), byName("Animal"), false, false},
		{"nominal to object root", byName("object"), byName("Dog"), false, true},
		{"alias single accepts target", byName("ScoreText"), byName("string"), false, true},
		{"alias single rejects other", byName("ScoreText"), byName("int"), false, false},
		{"alias union accepts int", byName("NumberLike"), byName("int"), false, true},
		{"alias union accepts float", byName("NumberLike"), byName("float"), false, true},
		{"alias union rejects string", byName("NumberLike"), byName("string"), false, false},
		{"actual alias expands", byName("int"), byName("ScoreText"), false, false},
		{"list same elem", listOf("int"), listOf("int"), false, true},
		{"list elem strict pair blocked in container", listOf("BigFloat"), listOf("int"), false, false},
		{"list elem mismatch", listOf("int"), listOf("string"), false, false},
		{"unknown want", sema.TypeHandle{}, byName("int"), false, false},
	}
	for _, tc := range cases {
		if got := fitsType(reg, tc.want, tc.actual, tc.inContainer); got != tc.ok {
			t.Errorf("%s: Assignable = %v, want %v", tc.desc, got, tc.ok)
		}
	}
}

// TestAssignableSameMirrorBuiltin pins the stock rule that
// builtin named types sharing one mirror ID are the same type
// (deprecated alias names in stock libraries: CustomHudWidgetID/
// CustomUIWidgetID = 325, PlayerUISwitchType/DefaultUIType =
// 247, CommonUISwitchValue/ThreeStatusSwitch = 268 in
// BuiltinSymbol.json; fresh stock probes P2/P4 of Increment 0
// accept both directions). V1 sameBuiltinType (bind/
// source_types.go). Without a mirror join the names stay
// distinct, and type/enum ID spaces never cross.
func TestAssignableSameMirrorBuiltin(t *testing.T) {
	byName := func(reg *sema.Registry, n string) sema.TypeHandle {
		return resolveOK(t, reg, typeModule(t, reg), namedType(n))
	}
	reg := typeFixtureRegistry(t)
	if fitsType(reg, byName(reg, "NewWidgetID"), byName(reg, "LegacyWidgetID"), false) {
		t.Errorf("same-name pair must stay distinct before mirror join")
	}
	reg.AttachMirror(&toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"LegacyWidgetID": 325, "NewWidgetID": 325},
		EnumsByName: map[string]dialect.ID{"LegacySwitchType": 247, "NewSwitchType": 247},
	})
	if !fitsType(reg, byName(reg, "NewWidgetID"), byName(reg, "LegacyWidgetID"), false) {
		t.Errorf("define pair sharing mirror ID 325 must assign")
	}
	if !fitsType(reg, byName(reg, "LegacyWidgetID"), byName(reg, "NewWidgetID"), false) {
		t.Errorf("define pair sharing mirror ID 325 must assign both ways")
	}
	if !fitsType(reg, byName(reg, "NewSwitchType"), byName(reg, "LegacySwitchType"), false) {
		t.Errorf("enum pair sharing mirror ID 247 must assign")
	}
	res := reg.Cast(byName(reg, "NewSwitchType"), sema.RuntimeValue(byName(reg, "LegacySwitchType")))
	if !res.OK {
		t.Errorf("cast across same-mirror enum pair must accept, got %+v", res)
	}
	// Cross-space guard: a type and an enum never unify even at
	// the same numeric ID (separate mirror spaces, V1
	// sameBuiltinType separated the TypesByName/EnumsByName arms).
	reg2 := typeFixtureRegistry(t)
	reg2.AttachMirror(&toolchain.Mirror{
		TypesByName: map[string]dialect.ID{"LegacyWidgetID": 247},
		EnumsByName: map[string]dialect.ID{"NewSwitchType": 247},
	})
	if fitsType(reg2, byName(reg2, "NewSwitchType"), byName(reg2, "LegacyWidgetID"), false) {
		t.Errorf("type/enum mirror ID collision must not assign across spaces")
	}
}

func TestIsKnownTypeAndFuncEquivalence(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	if !sema.IsKnownType(resolveOK(t, reg, from, namedType("int"))) {
		t.Errorf("int handle must be known")
	}
	if sema.IsKnownType(sema.TypeHandle{}) {
		t.Errorf("invalid handle must not be known")
	}

	// Named funcpoint vs inline signature: equivalent iff
	// async, per-param (type,out), and result all match.
	scoreFunc := resolveOK(t, reg, from, namedType("ScoreFunc"))
	inline := func(async bool, out bool, result string) sema.TypeHandle {
		return resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeFunc,
			Func: &ast.FuncTypeRef{Async: async, Sig: ast.Signature{
				Params: []ast.ParamWithOut{{Name: "v", Out: out, Type: namedType("int")}},
				Result: ptr(namedType(result)),
			}}}})
	}
	if !fitsType(reg, scoreFunc, inline(false, false, "int"), false) {
		t.Errorf("named funcpoint must accept equal inline signature")
	}
	if !fitsType(reg, inline(false, false, "int"), scoreFunc, false) {
		t.Errorf("inline signature must accept named funcpoint")
	}
	if fitsType(reg, scoreFunc, inline(true, false, "int"), false) {
		t.Errorf("async mismatch must reject")
	}
	if fitsType(reg, scoreFunc, inline(false, true, "int"), false) {
		t.Errorf("out-flag mismatch must reject")
	}
	if fitsType(reg, scoreFunc, inline(false, false, "string"), false) {
		t.Errorf("result mismatch must reject")
	}
	if fitsType(reg, scoreFunc, resolveOK(t, reg, from, namedType("int")), false) {
		t.Errorf("funcpoint must not accept non-function type")
	}
}

func TestMapEntityAndAliasIntersection(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	mapOf := func(k, v string) sema.TypeHandle {
		return resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
			Name: "Map", Family: ast.FamilyMap,
			Args: []ast.DomainType{namedType(k), namedType(v)}}})
	}
	if !fitsType(reg, mapOf("int", "string"), mapOf("int", "string"), false) {
		t.Errorf("identical maps must assign")
	}
	// V1 quirk (preserved): the string rule recurses into
	// container elements, so int elements fit a string element
	// type; the reverse direction is rejected.
	if !fitsType(reg, mapOf("int", "string"), mapOf("int", "int"), false) {
		t.Errorf("V1 string-element rule must accept int elements")
	}
	if fitsType(reg, mapOf("int", "int"), mapOf("int", "string"), false) {
		t.Errorf("map element mismatch must reject")
	}

	entityDT := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "entity",
		Family: ast.FamilyEntity, Args: []ast.DomainType{namedType("View")}}}
	ent := resolveOK(t, reg, from, entityDT)
	if _, ok := ent.Payload.(*sema.GenericTypePayload); !ok {
		t.Fatalf("entity<View> payload = %T", ent.Payload)
	}
	if !sema.SameType(ent, resolveOK(t, reg, from, entityDT)) {
		t.Errorf("entity<View> must be same as itself")
	}
	if _, ok := reg.ScalarCarrier(ent); ok {
		t.Errorf("entity generic has no scalar carrier")
	}
	// Malformed generic arity does not resolve.
	bad := ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric, Name: "List", Family: ast.FamilyList}}
	if h, ok := reg.ResolveType(from, bad); ok || h.Valid() {
		t.Errorf("List<> without args must not resolve, got %+v", h)
	}

	// Alias intersection ("&") requires every leaf; editor
	// enums resolve through the prelude attempts.
	alias := func(name string, op ast.AliasOp, l, r string) ast.Decl {
		return &ast.AliasDecl{Name: name, Type: &ast.AliasBinaryExpr{Op: op,
			Left:  &ast.AliasTypeExpr{Type: namedType(l)},
			Right: &ast.AliasTypeExpr{Type: namedType(r)}}}
	}
	editor := &ast.File{Path: "Ed.fcc", HeaderDecls: []ast.Decl{
		&ast.EnumDecl{Name: ast.DomainType{Type: ast.TypeRef{Name: "EdEnum"}}},
	}}
	reg2 := sema.Build([]*ast.File{
		{Path: "project/Main.fcc", HeaderDecls: []ast.Decl{
			alias("BothInt", ast.AliasAnd, "int", "int"),
			alias("Mixed", ast.AliasAnd, "int", "string"),
			alias("StrOrInt", ast.AliasOr, "string", "int"),
		}},
	}, nil, []*ast.File{editor}, nil)
	from2 := reg2.SourceModule("project/Main.fcc")
	intH := resolveOK(t, reg2, from2, namedType("int"))
	if !fitsType(reg2, resolveOK(t, reg2, from2, namedType("BothInt")), intH, false) {
		t.Errorf("int & int alias must accept int")
	}
	if fitsType(reg2, resolveOK(t, reg2, from2, namedType("Mixed")), intH, false) {
		t.Errorf("int & string alias must reject int")
	}
	// V1 assignmentCompatibleAtMode checks typ=="string" before
	// alias-on-actual expansion: a binary-alias actual flows to
	// string (stock shapes: StringOrLocString -> Content string).
	strH := resolveOK(t, reg2, from2, namedType("string"))
	aliasH := resolveOK(t, reg2, from2, namedType("StrOrInt"))
	if !fitsType(reg2, strH, aliasH, false) {
		t.Errorf("string must accept string|int alias actual (V1 string rule before alias expansion)")
	}
	ed := resolveOK(t, reg2, from2, namedType("EdEnum"))
	if p := ed.Payload.(*sema.NamedTypePayload); p.Target.Origin != sema.OriginEditor {
		t.Errorf("EdEnum origin = %v, want editor prelude", p.Target.Origin)
	}
}

// TestBareEntityResolution pins the Phase 7 stock probe
// (fresh fccompile.exe OB56 runs, 2026-12-29): bare `entity`
// resolves in every type position (param/return/var/tuple
// field/collection element), carries dialect pin 240, accepts
// entity<Comp> actuals (V1 canAssign rootEntityType rule) but
// not the reverse, and nil assigns to bare entity, entity<Comp>
// and collections (V1 operandAssignable entity/collection nil
// rule, stock probe var-nils accepted).
func TestBareEntityResolution(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	bare := resolveOK(t, reg, from, namedType("entity"))
	if !sema.SameType(bare, sema.GenericType(dialect.FamilyEntity, nil)) {
		t.Fatalf("bare entity handle = %+v, want Generic(entity,nil)", bare)
	}
	reserved := resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeReserved, Name: "entity"}})
	if !sema.SameType(reserved, bare) {
		t.Fatalf("reserved bare entity = %+v, want %+v", reserved, bare)
	}
	listEnt := resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
		Name: "List", Family: ast.FamilyList, Args: []ast.DomainType{namedType("entity")}}})
	if !listEnt.Valid() {
		t.Fatalf("List<entity> must resolve")
	}
	mapEnt := resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
		Name: "Map", Family: ast.FamilyMap, Args: []ast.DomainType{namedType("string"), namedType("entity")}}})
	if !mapEnt.Valid() {
		t.Fatalf("Map<string,entity> must resolve")
	}
	entView := resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
		Name: "entity", Family: ast.FamilyEntity, Args: []ast.DomainType{namedType("View")}}})
	if !fitsType(reg, bare, entView, false) {
		t.Errorf("entity<View> must assign to bare entity (stock probe accepted, V1 canAssign)")
	}
	if fitsType(reg, entView, bare, false) {
		t.Errorf("bare entity must NOT assign to entity<View> (stock probe rejected)")
	}
	if !fitsType(reg, bare, bare, false) {
		t.Errorf("bare entity must assign to itself")
	}
	for name, h := range map[string]sema.TypeHandle{
		"bare entity": bare, "entity<View>": entView,
		"List<int>": resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
			Name: "List", Family: ast.FamilyList, Args: []ast.DomainType{namedType("int")}}}),
		"Map<string,int>": resolveOK(t, reg, from, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeGeneric,
			Name: "Map", Family: ast.FamilyMap, Args: []ast.DomainType{namedType("string"), namedType("int")}}}),
	} {
		if !reg.NilAssignable(h) {
			t.Errorf("nil must assign to %s (stock probe)", name)
		}
	}
}

// TestAliasChainAndCycle pins alias expansion depth: a
// two-hop chain assigns both directions, and a cyclic alias
// pair fails closed instead of recursing forever (the
// want-side seen guard existed; the actual-side expansion
// must carry the same guard).
func TestAliasChainAndCycle(t *testing.T) {
	aliasTo := func(name, target string) ast.Decl {
		return &ast.AliasDecl{Name: name, Type: &ast.AliasTypeExpr{Type: namedType(target)}}
	}
	f := &ast.File{Path: "project/Alias.fcc", HeaderDecls: []ast.Decl{
		aliasTo("Alpha", "Beta"), aliasTo("Beta", "int"),
		aliasTo("CycA", "CycB"), aliasTo("CycB", "CycA"),
	}}
	reg := sema.Build([]*ast.File{f}, nil, nil, nil)
	from := reg.SourceModule("project/Alias.fcc")
	intH := resolveOK(t, reg, from, namedType("int"))
	alpha := resolveOK(t, reg, from, namedType("Alpha"))
	if !fitsType(reg, intH, alpha, false) {
		t.Errorf("int must accept Alpha (chain Alpha->Beta->int)")
	}
	if !fitsType(reg, alpha, intH, false) {
		t.Errorf("Alpha must accept int (want-side chain)")
	}
	cyc := resolveOK(t, reg, from, namedType("CycA"))
	if fitsType(reg, intH, cyc, false) {
		t.Errorf("cyclic alias must not assign to int")
	}
	if fitsType(reg, cyc, intH, false) {
		t.Errorf("int must not assign to cyclic alias")
	}
	if _, ok := reg.ScalarCarrier(cyc); ok {
		t.Errorf("cyclic alias must have no scalar carrier")
	}
}

func TestNilAssignable(t *testing.T) {
	reg := typeFixtureRegistry(t)
	from := typeModule(t, reg)
	cases := []struct {
		name string
		ok   bool
	}{
		{"Type", true},
		{"Color", true},
		{"object", true}, // V1 canAssign object rule fires for nil operands
		{"string", true}, // stock probe: string accepts nil (var/assign/return)
		{"int", false},
		{"StrictScore", false}, // [notnull]
		{"Animal", true},       // plain define
		{"ScoreText", true},    // alias
		{"Mood", false},        // enum decls are not nullable declarations
		{"Pair", true},         // tuple
		{"View", true},         // component
		{"ScoreFunc", true},    // funcpoint
	}
	for _, tc := range cases {
		h := resolveOK(t, reg, from, namedType(tc.name))
		if got := reg.NilAssignable(h); got != tc.ok {
			t.Errorf("NilAssignable(%s) = %v, want %v", tc.name, got, tc.ok)
		}
	}
}
