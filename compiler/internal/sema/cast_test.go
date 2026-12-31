package sema

import (
	"path/filepath"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// sema-cast tests. Semantics: bind/binding_types.go
// bindCast, GRAMMAR §8.6 syntax. Corpus
// anchors: corpus/nilcast (nil casts), fixtures/carrier-
// identity/reject/CastWidth (enum item as int64 rejected by
// sema — the type-level cast here must also reject when the
// enum storage carrier is string, see false positives).

func castFixtureRegistry(t *testing.T) *Registry {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-cast")
	project := parseFixtureAt(t, root, "project/Types.fcc")
	builtin := parseFixtureAt(t, root, "builtin/Lib.fcc")
	for _, f := range builtin {
		f.Path = filepath.Base(f.Path)
	}
	return Build(project, builtin, nil, nil)
}

func TestCastMatrix(t *testing.T) {
	reg := castFixtureRegistry(t)
	from := reg.SourceModule("project/Types.fcc")
	byName := func(n string) TypeHandle {
		return resolveOK(t, reg, from, namedType(n))
	}
	scalar := func(b dialect.BuiltinType) TypeHandle { return ScalarType(b) }
	entityOf := func(h TypeHandle) TypeHandle {
		return GenericType(dialect.FamilyEntity, []TypeHandle{h})
	}
	listOf := func(h TypeHandle) TypeHandle { return ListType(h) }

	obj := scalar(dialect.BuiltinObject)
	mood := byName("Mood")
	rank := byName("PlainRank")
	pair := byName("Pair")
	view := byName("View")

	cases := []struct {
		desc        string
		target, val TypeHandle
		form        ValueForm
		ok          bool
		rule        CastRuleID
		zero        dialect.BuiltinType // valid only when hasZero
		hasZero     bool
	}{
		{"declared nominal child->parent", byName("Animal"), byName("Dog"), runtimeForm(), true, RuleCastDeclared, 0, false},
		{"declared same scalar", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinInt), runtimeForm(), true, RuleCastDeclared, 0, false},
		{"declared enum var->its element", scalar(dialect.BuiltinString), mood, runtimeForm(), true, RuleCastDeclared, 0, false},
		{"declared carrier->enum", mood, scalar(dialect.BuiltinString), runtimeForm(), true, RuleCastDeclared, 0, false},
		{"declared int->rank enum", rank, scalar(dialect.BuiltinInt), runtimeForm(), true, RuleCastDeclared, 0, false},

		{"enum item form int->int", scalar(dialect.BuiltinInt), mood,
			ValueForm{Kind: FormEnumValue, EnumIsString: false}, true, RuleCastEnumValue, 0, false},
		{"enum item color-base->string", scalar(dialect.BuiltinString), rank,
			ValueForm{Kind: FormEnumValue, EnumBase: dialect.BuiltinColor, HasEnumBase: true}, true, RuleCastEnumScalar, 0, false},

		{"entity object->entity<View>", entityOf(view), obj, runtimeForm(), true, RuleCastEntity, 0, false},
		{"entity runtime int->entity<View>", entityOf(view), scalar(dialect.BuiltinInt), runtimeForm(), true, RuleCastEntity, 0, false},
		// Stock rejects enum items cast to entity views.
		{"entity enum item->entity<View>", entityOf(view), mood,
			ValueForm{Kind: FormEnumValue, EnumIsString: true}, false, "", 0, false},
		{"entity runtime object->bare entity", GenericType(dialect.FamilyEntity, nil), obj, runtimeForm(), true, RuleCastEntity, 0, false},

		{"enum accepts nominal", byName("Wide"), byName("LibChild"), runtimeForm(), true, RuleCastEnumAccepts, 0, false},
		{"enum accepts via value element", byName("Wide"), byName("BaseEnum"), runtimeForm(), true, RuleCastEnumAccepts, 0, false},

		{"runtime string var->int", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinString), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		{"runtime var->BigFloat scalar", scalar(dialect.BuiltinBigFloat), scalar(dialect.BuiltinString), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		{"runtime var->alias", byName("ScoreText"), scalar(dialect.BuiltinInt), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		{"runtime var->List", listOf(scalar(dialect.BuiltinInt)), scalar(dialect.BuiltinString), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		// Builtin define targets are runtime-cast targets in
		// (sameBuiltinType(t,t) via mirror pin): object/string
		// runtime values cast to e.g. UUID (define: object).
		{"runtime object->builtin define", byName("LibBase"), obj, runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		{"runtime string->builtin define", byName("LibBase"), scalar(dialect.BuiltinString), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},

		{"tuple from object", pair, obj, runtimeForm(), true, RuleCastTuple, 0, false},
		{"tuple from List<object>", pair, listOf(obj), runtimeForm(), true, RuleCastTuple, 0, false},

		{"nil->enum", mood, TypeHandle{}, nilForm(), true, RuleCastNil, 0, false},
		{"nil->int", scalar(dialect.BuiltinInt), TypeHandle{}, nilForm(), true, RuleCastNil, 0, false},

		{"literal int->int64 keeps text", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastLiteral, 0, false},
		{"literal int->float zero slot", scalar(dialect.BuiltinFloat), scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastLiteral, dialect.BuiltinFloat, true},
		{"literal float->int zero slot", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, RuleCastLiteral, dialect.BuiltinInt, true},
		{"literal int->string zero slot", scalar(dialect.BuiltinString), scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastLiteral, dialect.BuiltinString, true},
		{"literal int->string enum zero slot", mood, scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastLiteral, dialect.BuiltinString, true},
		{"literal overflow->int64 zero slot", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("9999999999999999999999"), true, RuleCastLiteral, dialect.BuiltinInt64, true},
		{"literal hex int->int64 keeps", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("0x1F"), true, RuleCastLiteral, 0, false},
		// probe-pinned cells (I5P1-I5P15, S009_cast):
		// same-carrier literal casts are accepted by cast-declared
		// above cast-literal and keep their value.
		{"literal int->int keeps", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastDeclared, 0, false},
		{"literal float->float keeps", scalar(dialect.BuiltinFloat), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, RuleCastDeclared, 0, false},
		{"literal float->int64 zero slot", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, RuleCastLiteral, dialect.BuiltinInt64, true},
		{"literal int->bool zero slot", scalar(dialect.BuiltinBool), scalar(dialect.BuiltinInt),
			litForm("5"), true, RuleCastLiteral, dialect.BuiltinBool, true},

		// False positives: stock rejects each of these casts.
		// Builtin-tier defines are runtime-cast targets
		// (mirror pin), so parent->child accepts here; the
		// fixture defines live at builtin tier because
		// plain project defines never register in stock.
		{"parent->child builtin runtime target", byName("Dog"), byName("Animal"), runtimeForm(), true, RuleCastRuntimeTarget, 0, false},
		{"int->component rejected", view, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"int->tuple rejected", pair, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"List<int>->tuple rejected", pair, listOf(scalar(dialect.BuiltinInt)), runtimeForm(), false, "", 0, false},
		{"object->entity<non-component> rejected", entityOf(byName("Animal")), obj, runtimeForm(), false, "", 0, false},
		{"literal int->tuple rejected", pair, scalar(dialect.BuiltinInt), litForm("5"), false, "", 0, false},
		{"literal int->component rejected", view, scalar(dialect.BuiltinInt), litForm("5"), false, "", 0, false},
		{"invalid target rejected", TypeHandle{}, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"invalid value (runtime) rejected", scalar(dialect.BuiltinInt), TypeHandle{}, runtimeForm(), false, "", 0, false},
	}
	for _, tc := range cases {
		got := reg.cast(tc.target, CastValue{Type: tc.val, Form: tc.form})
		if got.OK != tc.ok {
			t.Errorf("%s: OK=%v rule=%v, want OK=%v", tc.desc, got.OK, got.Rule, tc.ok)
			continue
		}
		if !tc.ok {
			continue
		}
		if got.Rule != tc.rule {
			t.Errorf("%s: rule=%q, want %q", tc.desc, got.Rule, tc.rule)
		}
		if got.HasLiteralZero != tc.hasZero || (tc.hasZero && got.LiteralZero != tc.zero) {
			t.Errorf("%s: zero=%v/%v, want %v/%v", tc.desc, got.LiteralZero, got.HasLiteralZero, tc.zero, tc.hasZero)
		}
	}
}

func runtimeForm() ValueForm { return ValueForm{Kind: FormRuntime} }
func nilForm() ValueForm     { return ValueForm{Kind: FormNil} }
func litForm(text string) ValueForm {
	return ValueForm{Kind: FormLiteral, Literal: ast.ParseLiteralValue(dialect.LitInt, text, false)}
}

func TestCastValueConstructors(t *testing.T) {
	h := ScalarType(dialect.BuiltinInt)
	if cv := RuntimeValue(h); cv.Type != h || cv.Form.Kind != FormRuntime {
		t.Errorf("RuntimeValue = %+v", cv)
	}
	if cv := LiteralValue(h, ast.ParseLiteralValue(dialect.LitInt, "42", false)); cv.Form.Kind != FormLiteral || func() bool { n, ok := cv.Form.Literal.Int64(); return !ok || n != 42 }() {
		t.Errorf("LiteralValue = %+v", cv.Form)
	}
	if cv := NilCastValue(); cv.Form.Kind != FormNil || cv.Type.Valid() {
		t.Errorf("NilCastValue = %+v", cv)
	}
	ev := EnumItemValue(h, dialect.BuiltinString, true, false, false)
	if ev.Form.Kind != FormEnumValue || !ev.Form.HasEnumBase ||
		ev.Form.EnumBase != dialect.BuiltinString || ev.Form.EnumIsString {
		t.Errorf("EnumItemValue = %+v", ev.Form)
	}
	reg := castFixtureRegistry(t)
	from := reg.SourceModule("project/Types.fcc")
	intH := resolveOK(t, reg, from, namedType("int"))
	if !reg.cast(intH, RuntimeValue(intH)).OK {
		t.Errorf("cast int->int must accept")
	}
	if reg.cast(resolveOK(t, reg, from, namedType("Pair")), RuntimeValue(intH)).OK {
		t.Errorf("cast int->Pair must reject")
	}
	forms := map[ValueFormKind]string{
		FormRuntime:       "runtime",
		FormLiteral:       "literal",
		FormNil:           "nil",
		FormEnumValue:     "enum_value",
		ValueFormKind(99): "unknown",
	}
	for k, want := range forms {
		if k.String() != want {
			t.Errorf("ValueFormKind(%d).String() = %q, want %q", k, k.String(), want)
		}
	}
	// Zero ValueForm is FormRuntime (iota 0) by design: a checked
	// operand a caller forgot to classify defaults to runtime.
	if (ValueForm{}).Kind != FormRuntime {
		t.Errorf("zero ValueForm must default to runtime")
	}
	_ = ast.TypeNamed // keep ast import pinned to fixture helpers
}

// TestEnumAcceptsCastSemantics pins stock [accept] semantics
// (probe 2026-12-30): a builtin enum (or define) carrying
// [accept T] accepts a T value through the cast arm, while
// plain assignment and call args reject the same value.
// (Valued returns are not fit-checked by the checker at
// all, so there is no return-compat matrix to pin here.)
// The erased-Map builtin cell mirrors: element must be
// object (key-object alone is not enough).
func TestEnumAcceptsCastSemantics(t *testing.T) {
	reg := castFixtureRegistry(t)
	from := reg.SourceModule("project/Types.fcc")
	byName := func(n string) TypeHandle { return resolveOK(t, reg, from, namedType(n)) }

	// Fixture Lib.fcc declares the accepts shapes: Wide is
	// [accept LibBase], DirectedPoint is [accept Vector3].
	libBase := byName("LibBase")
	wide := byName("Wide")
	if !reg.cast(wide, rv(libBase)).OK {
		t.Errorf("cast LibBase -> [accept LibBase] Wide must accept (stock)")
	}
	if reg.compatibleValue(wide, rv(libBase), AssignCompat(false)) {
		t.Errorf("assign LibBase -> Wide must reject (stock)")
	}
	if reg.compatibleValue(wide, rv(libBase), CallCompat(false)) {
		t.Errorf("call-arg LibBase -> Wide must reject (stock)")
	}
	vec3 := sc(dialect.BuiltinVector3)
	directed := byName("DirectedPoint")
	if !reg.cast(directed, rv(vec3)).OK {
		t.Errorf("cast Vector3 -> [accept Vector3] define must accept (stock)")
	}
	if reg.compatibleValue(directed, rv(vec3), AssignCompat(false)) {
		t.Errorf("assign Vector3 -> define must reject (stock)")
	}

	// Erased-map builtin cell: want element must be object.
	obj := sc(dialect.BuiltinObject)
	i, s := sc(dialect.BuiltinInt), sc(dialect.BuiltinString)
	erased := MapType(obj, obj)
	if !reg.compatibleValue(erased, rv(MapType(s, i)), CallCompat(true)) {
		t.Errorf("builtin Map<object,object> <- Map<string,int> must accept (erased)")
	}
	if reg.compatibleValue(MapType(obj, i), rv(MapType(s, sc(dialect.BuiltinFloat))), CallCompat(true)) {
		t.Errorf("builtin Map<object,int> <- Map<string,float> must reject (element rule)")
	}
}
