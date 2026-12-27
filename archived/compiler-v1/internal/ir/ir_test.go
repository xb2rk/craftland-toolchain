package ir_test

import (
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/syntax"
)

func TestOperandRuntimeValueAndEntity(t *testing.T) {
	lit := ir.TypedOperand{Typ: "int", Literal: "3"}
	if lit.HasRuntimeValue() {
		t.Fatal("literal operand reports runtime value")
	}
	lit.Entity = "thisEntity"
	if !lit.HasRuntimeValue() {
		t.Fatal("entity operand reports no runtime value")
	}
	ent := ir.TypedOperand{Typ: "entity<Player>"}
	if !ent.IsEntity() {
		t.Fatal("entity<T> operand not recognized as entity")
	}
	enumEnt := ir.TypedOperand{Typ: "Mode", Enum: &alloc.EnumValue{Name: "On"}, EnumBase: "entity"}
	if !enumEnt.IsEntity() {
		t.Fatal("enum with entity base not recognized as entity")
	}
}

func TestCallPrefixAndOutputDeclarations(t *testing.T) {
	receiver := ir.TypedOperand{Typ: "Player", Entity: "thisEntity"}
	call := ir.CallIR{Receiver: &receiver, Operands: []ir.TypedOperand{{Typ: "int", Literal: "1"}}}
	prefix := call.InputPrefix(call.Operands)
	if len(prefix) != 2 || prefix[0].Typ != "Player" {
		t.Fatalf("InputPrefix = %+v, want receiver first", prefix)
	}
	outCall := ir.TypedOperand{Typ: "int", Call: &ir.CallIR{Operands: []ir.TypedOperand{
		{Typ: "int", OutName: "v"},
	}}}
	count := 0
	for out := range outCall.OutputDeclarations() {
		count++
		if out.OutName != "v" {
			t.Fatalf("output declaration OutName = %q, want v", out.OutName)
		}
	}
	if count != 1 {
		t.Fatalf("OutputDeclarations yielded %d, want 1", count)
	}
}

func TestRecordComponents(t *testing.T) {
	facts := alloc.NewFacts()
	lit := ir.TypeLiteral{Component: 42, Parts: []ir.TypeLiteral{{Component: 43}}}
	lit.RecordComponents(facts)
	if !facts.Components[42] || !facts.Components[43] {
		t.Fatalf("components = %v, want 42 and 43", facts.Components)
	}
}

func TestValueScopeChain(t *testing.T) {
	root := ir.NewScope(nil)
	root.Values["x"] = ir.ValueSymbol{Kind: ir.LocalSlot, Name: "x", Slot: 3}
	child := ir.NewScope(root)
	if v, ok := child.Find("x"); !ok || v.Slot != 3 {
		t.Fatalf("child Find(x) = %+v, %v", v, ok)
	}
	if _, ok := child.Find("missing"); ok {
		t.Fatal("Find(missing) ok, want false")
	}
	_ = syntax.KindSourceFile // syntax vocabulary is the leaf this package builds on
}
