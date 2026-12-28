package ir_test

import (
	"testing"

	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
)

func TestTypeRefFromInfoCopiesIdentity(t *testing.T) {
	sym := &sema.Symbol{ID: sema.SymbolID{Tier: sema.TierLib, Module: "Game.fcc", Kind: sema.KindTuple, Name: "Point"}}
	info := sema.TypeInfo{
		Class:   sema.ClassNamed,
		Name:    "Point",
		Builtin: dialect.BuiltinUnknown,
		Symbol:  sym,
	}
	got := ir.TypeRefFromInfo(info)
	if got.Class != sema.ClassNamed || !got.HasSymbol || got.SymbolID != sym.ID {
		t.Fatalf("named ref=%+v want symbol %v carried", got, sym.ID)
	}
	if got.Carrier != dialect.BuiltinUnknown {
		t.Fatalf("carrier=%v want unknown for user type", got.Carrier)
	}
}

func TestTypeRefFromInfoScalarAndGeneric(t *testing.T) {
	scalar := sema.TypeInfo{Class: sema.ClassScalar, Name: "int64", Scalar: dialect.ScalarInt, Builtin: dialect.BuiltinInt64}
	got := ir.TypeRefFromInfo(scalar)
	if got.Carrier != dialect.BuiltinInt64 || got.CarrierSpec().Pin != 108 {
		t.Fatalf("scalar ref=%+v want int64 carrier pin 108", got)
	}
	gen := sema.TypeInfo{
		Class:  sema.ClassGeneric,
		Name:   "List",
		Family: ast.FamilyList,
		Args:   []sema.TypeInfo{scalar},
	}
	got = ir.TypeRefFromInfo(gen)
	if got.Family != ast.FamilyList || len(got.Args) != 1 || got.Args[0].Carrier != dialect.BuiltinInt64 {
		t.Fatalf("generic ref=%+v", got)
	}
}

func TestTypeRefFromInfoAliasVerbatim(t *testing.T) {
	// Decision 2: aliases copy alternatives + op verbatim; lower must
	// not pick one alternative.
	origin := &sema.Symbol{ID: sema.SymbolID{Tier: sema.TierLib, Module: "Game.fcc", Kind: sema.KindAlias, Name: "NumberLike"}}
	info := sema.TypeInfo{
		Class:   sema.ClassAlias,
		Name:    "NumberLike",
		Symbol:  origin,
		AliasOp: ast.AliasOr,
		Alternatives: []sema.TypeInfo{
			{Class: sema.ClassScalar, Name: "int", Scalar: dialect.ScalarInt, Builtin: dialect.BuiltinInt},
			{Class: sema.ClassScalar, Name: "float", Scalar: dialect.ScalarFloat, Builtin: dialect.BuiltinFloat},
		},
	}
	got := ir.TypeRefFromInfo(info)
	if got.Class != sema.ClassAlias || got.AliasOp != ast.AliasOr || !got.HasSymbol || got.SymbolID != origin.ID {
		t.Fatalf("alias ref=%+v", got)
	}
	if len(got.Alternatives) != 2 || got.Alternatives[0].Carrier != dialect.BuiltinInt || got.Alternatives[1].Carrier != dialect.BuiltinFloat {
		t.Fatalf("alias alternatives=%+v want verbatim [int float]", got.Alternatives)
	}
}

func TestTypeRefFromInfoUnknownAndVoid(t *testing.T) {
	if got := ir.TypeRefFromInfo(sema.TypeInfo{Class: sema.ClassUnknown, Name: "Nope"}); got.Name != "Nope" || got.HasSymbol {
		t.Fatalf("unknown ref=%+v", got)
	}
	if got := ir.TypeRefFromInfo(sema.TypeInfo{Class: sema.ClassVoid}); got.Class != sema.ClassVoid {
		t.Fatalf("void ref=%+v", got)
	}
}
