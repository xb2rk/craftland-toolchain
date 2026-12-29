package sema_test

import (
	"path/filepath"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// sema-cast red tests. Semantics: V1 bind/binding_types.go
// bindCast (drift audit 15.14), GRAMMAR §8.6 syntax. Corpus
// anchors: corpus/nilcast (nil casts), fixtures/carrier-
// identity/reject/CastWidth (enum item as int64 rejected by V1
// sema — the type-level cast here must also reject when the
// enum storage carrier is string, see false positives).

func castFixtureRegistry(t *testing.T) *sema.Registry {
	t.Helper()
	root := filepath.Join("..", "..", "testdata", "corpus_v1", "sema-cast")
	project := parseFixtureAt(t, root, "project/Types.fcc")
	builtin := parseFixtureAt(t, root, "builtin/Lib.fcc")
	for _, f := range builtin {
		f.Path = filepath.Base(f.Path)
	}
	return sema.Build(project, builtin, nil, nil)
}

func TestCastMatrix(t *testing.T) {
	reg := castFixtureRegistry(t)
	from := reg.SourceModule("project/Types.fcc")
	byName := func(n string) sema.TypeHandle {
		return resolveOK(t, reg, from, namedType(n))
	}
	scalar := func(b dialect.BuiltinType) sema.TypeHandle { return sema.ScalarType(b) }
	entityOf := func(h sema.TypeHandle) sema.TypeHandle {
		return sema.GenericType(dialect.FamilyEntity, []sema.TypeHandle{h})
	}
	listOf := func(h sema.TypeHandle) sema.TypeHandle { return sema.ListType(h) }

	obj := scalar(dialect.BuiltinObject)
	mood := byName("Mood")
	rank := byName("PlainRank")
	pair := byName("Pair")
	view := byName("View")

	cases := []struct {
		desc        string
		target, val sema.TypeHandle
		form        sema.ValueForm
		ok          bool
		rule        sema.CastRuleID
		zero        dialect.BuiltinType // valid only when hasZero
		hasZero     bool
	}{
		{"declared nominal child->parent", byName("Animal"), byName("Dog"), runtimeForm(), true, sema.RuleCastDeclared, 0, false},
		{"declared same scalar", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinInt), runtimeForm(), true, sema.RuleCastDeclared, 0, false},
		{"declared enum var->its element", scalar(dialect.BuiltinString), mood, runtimeForm(), true, sema.RuleCastDeclared, 0, false},
		{"declared carrier->enum", mood, scalar(dialect.BuiltinString), runtimeForm(), true, sema.RuleCastDeclared, 0, false},
		{"declared int->rank enum", rank, scalar(dialect.BuiltinInt), runtimeForm(), true, sema.RuleCastDeclared, 0, false},

		{"enum item form int->int", scalar(dialect.BuiltinInt), mood,
			sema.ValueForm{Kind: sema.FormEnumValue, EnumIsString: false}, true, sema.RuleCastEnumValue, 0, false},
		{"enum item color-base->string", scalar(dialect.BuiltinString), rank,
			sema.ValueForm{Kind: sema.FormEnumValue, EnumBase: dialect.BuiltinColor, HasEnumBase: true}, true, sema.RuleCastEnumScalar, 0, false},

		{"entity object->entity<View>", entityOf(view), obj, runtimeForm(), true, sema.RuleCastEntity, 0, false},
		{"entity runtime int->entity<View>", entityOf(view), scalar(dialect.BuiltinInt), runtimeForm(), true, sema.RuleCastEntity, 0, false},
		{"entity enum item->entity<View>", entityOf(view), mood,
			sema.ValueForm{Kind: sema.FormEnumValue, EnumIsString: true}, true, sema.RuleCastEntity, 0, false},
		{"entity runtime object->bare entity", sema.GenericType(dialect.FamilyEntity, nil), obj, runtimeForm(), true, sema.RuleCastEntity, 0, false},

		{"enum accepts nominal", byName("Wide"), byName("LibChild"), runtimeForm(), true, sema.RuleCastEnumAccepts, 0, false},
		{"enum accepts via value element", byName("Wide"), byName("BaseEnum"), runtimeForm(), true, sema.RuleCastEnumAccepts, 0, false},

		{"runtime string var->int", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinString), runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},
		{"runtime var->BigFloat scalar", scalar(dialect.BuiltinBigFloat), scalar(dialect.BuiltinString), runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},
		{"runtime var->alias", byName("ScoreText"), scalar(dialect.BuiltinInt), runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},
		{"runtime var->List", listOf(scalar(dialect.BuiltinInt)), scalar(dialect.BuiltinString), runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},
		// Builtin define targets are runtime-cast targets in V1
		// (sameBuiltinType(t,t) via mirror pin): object/string
		// runtime values cast to e.g. UUID (define : object).
		{"runtime object->builtin define", byName("LibBase"), obj, runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},
		{"runtime string->builtin define", byName("LibBase"), scalar(dialect.BuiltinString), runtimeForm(), true, sema.RuleCastRuntimeTarget, 0, false},

		{"tuple from object", pair, obj, runtimeForm(), true, sema.RuleCastTuple, 0, false},
		{"tuple from List<object>", pair, listOf(obj), runtimeForm(), true, sema.RuleCastTuple, 0, false},

		{"nil->enum", mood, sema.TypeHandle{}, nilForm(), true, sema.RuleCastNil, 0, false},
		{"nil->int", scalar(dialect.BuiltinInt), sema.TypeHandle{}, nilForm(), true, sema.RuleCastNil, 0, false},

		{"literal int->int64 keeps text", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastLiteral, 0, false},
		{"literal int->float zero slot", scalar(dialect.BuiltinFloat), scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastLiteral, dialect.BuiltinFloat, true},
		{"literal float->int zero slot", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, sema.RuleCastLiteral, dialect.BuiltinInt, true},
		{"literal int->string zero slot", scalar(dialect.BuiltinString), scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastLiteral, dialect.BuiltinString, true},
		{"literal int->string enum zero slot", mood, scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastLiteral, dialect.BuiltinString, true},
		{"literal overflow->int64 zero slot", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("9999999999999999999999"), true, sema.RuleCastLiteral, dialect.BuiltinInt64, true},
		{"literal hex int->int64 keeps", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinInt),
			litForm("0x1F"), true, sema.RuleCastLiteral, 0, false},
		// Phase 8R Inc5 probe-pinned cells (I5P1-I5P15, S009_cast):
		// same-carrier literal casts are accepted by cast-declared
		// above cast-literal and keep their value.
		{"literal int->int keeps", scalar(dialect.BuiltinInt), scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastDeclared, 0, false},
		{"literal float->float keeps", scalar(dialect.BuiltinFloat), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, sema.RuleCastDeclared, 0, false},
		{"literal float->int64 zero slot", scalar(dialect.BuiltinInt64), scalar(dialect.BuiltinFloat),
			litForm("1.5"), true, sema.RuleCastLiteral, dialect.BuiltinInt64, true},
		{"literal int->bool zero slot", scalar(dialect.BuiltinBool), scalar(dialect.BuiltinInt),
			litForm("5"), true, sema.RuleCastLiteral, dialect.BuiltinBool, true},

		// False positives: stock rejects each of these casts.
		{"parent->child rejected", byName("Dog"), byName("Animal"), runtimeForm(), false, "", 0, false},
		{"int->component rejected", view, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"int->tuple rejected", pair, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"List<int>->tuple rejected", pair, listOf(scalar(dialect.BuiltinInt)), runtimeForm(), false, "", 0, false},
		{"object->entity<non-component> rejected", entityOf(byName("Animal")), obj, runtimeForm(), false, "", 0, false},
		{"literal int->tuple rejected", pair, scalar(dialect.BuiltinInt), litForm("5"), false, "", 0, false},
		{"literal int->component rejected", view, scalar(dialect.BuiltinInt), litForm("5"), false, "", 0, false},
		{"invalid target rejected", sema.TypeHandle{}, scalar(dialect.BuiltinInt), runtimeForm(), false, "", 0, false},
		{"invalid value (runtime) rejected", scalar(dialect.BuiltinInt), sema.TypeHandle{}, runtimeForm(), false, "", 0, false},
	}
	for _, tc := range cases {
		got := reg.Cast(tc.target, sema.CastValue{Type: tc.val, Form: tc.form})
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

func runtimeForm() sema.ValueForm { return sema.ValueForm{Kind: sema.FormRuntime} }
func nilForm() sema.ValueForm     { return sema.ValueForm{Kind: sema.FormNil} }
func litForm(text string) sema.ValueForm {
	return sema.ValueForm{Kind: sema.FormLiteral, Literal: ast.ParseLiteralValue(dialect.LitInt, text, false)}
}

func TestCastValueConstructors(t *testing.T) {
	h := sema.ScalarType(dialect.BuiltinInt)
	if cv := sema.RuntimeValue(h); cv.Type != h || cv.Form.Kind != sema.FormRuntime {
		t.Errorf("RuntimeValue = %+v", cv)
	}
	if cv := sema.LiteralValue(h, ast.ParseLiteralValue(dialect.LitInt, "42", false)); cv.Form.Kind != sema.FormLiteral || func() bool { n, ok := cv.Form.Literal.Int64(); return !ok || n != 42 }() {
		t.Errorf("LiteralValue = %+v", cv.Form)
	}
	if cv := sema.NilCastValue(); cv.Form.Kind != sema.FormNil || cv.Type.Valid() {
		t.Errorf("NilCastValue = %+v", cv)
	}
	ev := sema.EnumItemValue(h, dialect.BuiltinString, true, false)
	if ev.Form.Kind != sema.FormEnumValue || !ev.Form.HasEnumBase ||
		ev.Form.EnumBase != dialect.BuiltinString || ev.Form.EnumIsString {
		t.Errorf("EnumItemValue = %+v", ev.Form)
	}
	reg := castFixtureRegistry(t)
	from := reg.SourceModule("project/Types.fcc")
	intH := resolveOK(t, reg, from, namedType("int"))
	if !reg.Castable(intH, sema.RuntimeValue(intH)) {
		t.Errorf("Castable(int,int) must be true")
	}
	if reg.Castable(resolveOK(t, reg, from, namedType("Pair")), sema.RuntimeValue(intH)) {
		t.Errorf("Castable(Pair,int) must be false")
	}
	forms := map[sema.ValueFormKind]string{
		sema.FormRuntime:       "runtime",
		sema.FormLiteral:       "literal",
		sema.FormNil:           "nil",
		sema.FormEnumValue:     "enum_value",
		sema.ValueFormKind(99): "unknown",
	}
	for k, want := range forms {
		if k.String() != want {
			t.Errorf("ValueFormKind(%d).String() = %q, want %q", k, k.String(), want)
		}
	}
	// Zero ValueForm is FormRuntime (iota 0) by design: a checked
	// operand a caller forgot to classify defaults to runtime.
	if (sema.ValueForm{}).Kind != sema.FormRuntime {
		t.Errorf("zero ValueForm must default to runtime")
	}
	_ = ast.TypeNamed // keep ast import pinned to fixture helpers
}
