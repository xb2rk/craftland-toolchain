package ir_test

import (
	"encoding/json"
	"testing"

	"craftland/compiler-v2/ir"
)

func TestProgramTypedPayloadsJSONStable(t *testing.T) {
	prog := ir.Program{Graphs: []ir.Graph{{
		ID:   1,
		Name: "G",
		Funcs: []ir.Func{{
			Name:       "Run",
			ReturnType: 3,
			Scopes: []ir.Scope{
				{Locals: []ir.ScopeLocal{{Name: "x", Slot: 0}}},
				{Locals: []ir.ScopeLocal{{Name: "x", Slot: 1}, {Name: "y", Slot: 2}}},
			},
			Body: []ir.Instr{&ir.ExprInstr{
				InstrBase: ir.NewInstr(ir.InstrExpr),
				Value: ir.Value{
					Kind: ir.ValueCall,
					Call: &ir.CallValue{
						Target: ir.CallTarget{Kind: ir.CallLocal, Name: "Take"},
						Mode:   ir.CallWait,
						Outs:   []ir.OutArg{{Name: "r", Slot: 2, Type: 3}},
						Args:   []ir.Value{{Kind: ir.ValueCollectionRead, CollectionRead: &ir.CollectionReadValue{IsMap: true}}},
					},
				},
			}},
		}},
	}}}
	data, err := json.Marshal(prog)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"\"Outs\"", "\"CollectionRead\"", "\"scopes\""} {
		found := false
		for i := 0; i+len(want) <= len(data); i++ {
			if string(data[i:i+len(want)]) == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("JSON missing %s: %s", want, data)
		}
	}
	fn := prog.Graphs[0].Funcs[0]
	if slot, ok := fn.VisibleSlot("x"); !ok || slot != 1 {
		t.Fatalf("VisibleSlot(x) = %d,%v want inner 1", slot, ok)
	}
	if slot, ok := fn.VisibleSlot("y"); !ok || slot != 2 {
		t.Fatalf("VisibleSlot(y) = %d,%v", slot, ok)
	}
	outs := fn.Body[0].(*ir.ExprInstr).Value.Call.OutDeclarations()
	if len(outs) != 1 || outs[0].Name != "r" {
		t.Fatalf("OutDeclarations = %+v", outs)
	}
}
