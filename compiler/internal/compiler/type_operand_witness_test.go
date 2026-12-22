package compiler

import (
	"bytes"
	"testing"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/loader"
)

func TestTypeOperandWitnessKeepsOrdinaryBoxedIntegers(t *testing.T) {
	const stockID = 100123
	const emitterID = 200123
	makeGraph := func(typeID, integer uint64) *wire.Msg {
		value := listVal([]*wire.Msg{wire.VarValueInt64(typeID), wire.VarValueInt64(integer)})
		return msg(map[int][]any{wire.GraphFieldVariables: sub(msg(map[int][]any{
			wire.VarDefFieldID: s1("Probe.fcg:2:2"), wire.VarDefFieldName: s1("Types"), wire.VarDefFieldValue: sub(value),
		}))})
	}
	stock, emitter := makeGraph(stockID, stockID), makeGraph(emitterID, stockID)
	template := makeGraph(emitterID, stockID)
	list := func(g *wire.Msg) *wire.Msg {
		return wire.MsgFirst(wire.MsgFirst(g, wire.GraphFieldVariables), wire.VarDefFieldValue)
	}
	mark := wire.MsgFirst(list(template), wire.VarValueFieldListValue)
	plan := typeOperandPlan{template, "Graph", map[*wire.Msg]uint64{mark: emitterID}}
	editor := &loader.EditorSnapshot{Profile: &generation.Context{Symbol: generation.SymbolIdentity{Seed: 100000}}}
	ref := bindings{typeSpace: {emitterID: "struct:List[\"int\"]"}}
	stockTypes, emitterTypes := newTypeOperandBindings(bindings{}), newTypeOperandBindings(bindings{})
	if err := stockTypes.bind(stock, plan, ref, editor, false); err != nil {
		t.Fatal(err)
	}
	if err := emitterTypes.bind(emitter, plan, ref, editor, true); err != nil {
		t.Fatal(err)
	}
	canonical := func(g *wire.Msg, b typeOperandBindings) []byte {
		t.Helper()
		k, err := (canonicalizer{ids: b.ids, typeOperands: b.marks}).key(g, "Graph", "")
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	if !bytes.Equal(canonical(stock, stockTypes), canonical(emitter, emitterTypes)) {
		t.Fatal("the same Type and integer compare differently")
	}
	list(emitter).V[wire.VarValueFieldListValue][1] = wire.VarValueInt64(emitterID)
	if bytes.Equal(canonical(stock, stockTypes), canonical(emitter, emitterTypes)) {
		t.Fatal("the canonical witness obscured a changed boxed integer")
	}
	if err := newTypeOperandBindings(bindings{}).bind(makeGraph(emitterID+1, stockID), plan, ref, editor, true); err == nil {
		t.Fatal("emitter accepted a different generated Type ID at the witnessed slot")
	}
}
