package sema

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestFactsOf pins the single classification owner: exact
// scalar vs carrier chain vs named identity vs collection
// decomposition for representative handles.
func TestFactsOf(t *testing.T) {
	reg := typeFixtureRegistry(t)
	intH := sc(dialect.BuiltinInt)
	strH := sc(dialect.BuiltinString)
	vecH := sc(dialect.BuiltinVector3)

	f := reg.FactsOf(intH)
	if !f.Valid || !f.ExactOK || f.ExactCarrier != dialect.BuiltinInt ||
		!f.CarrierOK || f.Carrier != dialect.BuiltinInt || !f.ScalarOrEnum || !f.OrderOK {
		t.Errorf("int facts = %+v", f)
	}
	if f.IsEnum || f.IsVector || f.IsCollection {
		t.Errorf("int facts must not claim enum/vector/collection: %+v", f)
	}

	fv := reg.FactsOf(vecH)
	if !fv.IsVector || fv.OrderOK {
		t.Errorf("Vector3 facts = %+v, want vector and not orderable", fv)
	}

	// Enum-typed handles are named, not exact scalars; the
	// carrier chain reaches the enum base (int here).
	_, from := derivedFixture(t)
	mood := resolveOK(t, reg, from, namedType("PlainRank"))
	fe := reg.FactsOf(mood)
	if fe.ExactOK {
		t.Errorf("enum must not be an exact scalar: %+v", fe)
	}
	if !fe.IsEnum || !fe.ScalarOrEnum || !fe.OrderOK {
		t.Errorf("enum facts = %+v, want enum/scalar-or-enum/orderable", fe)
	}
	if !fe.CarrierOK || fe.Carrier != dialect.BuiltinInt {
		t.Errorf("enum carrier facts = %+v, want int carrier", fe)
	}

	fl := reg.FactsOf(listTypeOf(strH))
	if !fl.IsCollection || fl.Family != dialect.FamilyList || !SameType(fl.KeyType, intH) || !SameType(fl.ElemType, strH) {
		t.Errorf("List<string> facts = %+v", fl)
	}
	if fl.ExactOK || fl.ScalarOrEnum {
		t.Errorf("collection must not claim scalar facts: %+v", fl)
	}
	if len(fl.Children) != 1 || !SameType(fl.Children[0], strH) {
		t.Errorf("List<string> children = %+v, want [string]", fl.Children)
	}

	// Func and generic views expose signature/args/children
	// for derived identity and lower conversion.
	fnH := FuncType(false, []ParamType{{Type: intH}}, strH, true)
	ff := reg.FactsOf(fnH)
	if ff.Func == nil || !ff.Func.HasResult || len(ff.Children) != 2 ||
		!SameType(ff.Children[0], intH) || !SameType(ff.Children[1], strH) {
		t.Errorf("func facts = %+v", ff)
	}
	entH := GenericType(dialect.FamilyEntity, []TypeHandle{mood})
	fe2 := reg.FactsOf(entH)
	if fe2.Family != dialect.FamilyEntity || len(fe2.GenericArgs) != 1 ||
		len(fe2.Children) != 1 || !SameType(fe2.Children[0], mood) {
		t.Errorf("entity facts = %+v", fe2)
	}

	fu := reg.FactsOf(TypeHandle{})
	if fu.Valid || fu.ExactOK || fu.CarrierOK || fu.NamedOK || fu.IsCollection {
		t.Errorf("invalid handle facts must be zero: %+v", fu)
	}
}
