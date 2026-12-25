package ob56

import (
	"testing"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/ir"
)

func TestEmitRealGraphBlob(t *testing.T) {
	e := NewEmitter(compwire.StockOB56Schema())
	prog := &ir.Program{Graphs: []ir.Graph{{
		Name: "Lib",
		Fields: []ir.Field{{Name: "Count", Slot: 1}},
		Funcs:  []ir.Func{{Name: "GetCount", Slot: 2}, {Name: "SetCount", Slot: 3, Params: []ir.ParamSlot{{Name: "v", Slot: 4}}}},
	}}}

	b1, diags := e.Emit(prog)
	if len(diags) != 0 {
		t.Fatalf("diags: %v", diags)
	}
	b2, diags := e.Emit(prog)
	if len(diags) != 0 || string(b1) != string(b2) {
		t.Fatalf("not deterministic")
	}

	inner := compwire.UnwrapBlob(b1)
	msg, err := compwire.Decode(inner, "Graph", compwire.StockOB56Schema())
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if msg.GetStr(5) != "Lib" {
		t.Fatalf("name=%q", msg.GetStr(5))
	}
	if got, _ := msg.GetVar(6); got != 21 {
		t.Fatalf("declare=%d", got)
	}
	if len(msg.GetMsgs(3)) != 1 {
		t.Fatalf("vars=%d", len(msg.GetMsgs(3)))
	}
	if len(msg.GetMsgs(4)) != 2 {
		t.Fatalf("funcs=%d", len(msg.GetMsgs(4)))
	}
}
