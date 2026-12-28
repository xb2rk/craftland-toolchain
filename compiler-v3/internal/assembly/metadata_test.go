package assembly

import (
	"testing"

	"craftland/compiler-v3/internal/wire"
)

func TestMetadataGraph_DropsRulesVarsAndFunctionBodies(t *testing.T) {
	fn := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldID:            wire.S1("id"),
		wire.FuncCallerFieldName:          wire.S1("F"),
		wire.FuncCallerFieldType:          wire.V64(1011),
		wire.FuncCallerFieldParams:        wire.MsgsToAny([]*wire.Msg{wire.NewMsg(map[int][]any{1: wire.V64(1)})}),
		wire.FuncCallerFieldSubCallerData: wire.MsgsToAny([]*wire.Msg{wire.NewMsg(nil)}),
		wire.FuncCallerFieldUseUpvalue:    wire.V64(1),
		wire.FuncCallerFieldParamTypes:    []any{[]uint64{1, 2}},
		wire.FuncCallerFieldDefParamInfos: wire.MsgsToAny([]*wire.Msg{wire.NewMsg(nil)}),
		wire.FuncCallerFieldReturnType:    wire.V64(99),
	})
	g := wire.NewMsg(map[int][]any{
		wire.GraphFieldID:        wire.S1("gid"),
		wire.GraphFieldRules:     wire.MsgsToAny([]*wire.Msg{wire.NewMsg(nil)}),
		wire.GraphFieldVariables: wire.MsgsToAny([]*wire.Msg{wire.NewMsg(nil)}),
		wire.GraphFieldFunctions: wire.MsgsToAny([]*wire.Msg{fn}),
		wire.GraphFieldName:      wire.S1("G"),
		wire.GraphFieldDeclare:   wire.V64(21),
	})
	out := metadataGraph(g)
	if out == nil {
		t.Fatal("nil")
	}
	if _, ok := out.V[wire.GraphFieldRules]; ok {
		t.Fatal("rules should be dropped")
	}
	if _, ok := out.V[wire.GraphFieldVariables]; ok {
		t.Fatal("variables should be dropped")
	}
	if wire.MsgStr(out, wire.GraphFieldName) != "G" {
		t.Fatalf("name=%q", wire.MsgStr(out, wire.GraphFieldName))
	}
	fns := wire.MsgList(out, wire.GraphFieldFunctions)
	if len(fns) != 1 {
		t.Fatalf("fns=%d", len(fns))
	}
	fnOut := fns[0]
	if wire.MsgStr(fnOut, wire.FuncCallerFieldID) != "id" {
		t.Fatalf("id")
	}
	if _, ok := fnOut.V[wire.FuncCallerFieldSubCallerData]; ok {
		t.Fatal("SubCallerData should be dropped")
	}
	if _, ok := fnOut.V[wire.FuncCallerFieldUseUpvalue]; ok {
		t.Fatal("UseUpvalue should be dropped")
	}
	if _, ok := fnOut.V[wire.FuncCallerFieldParamTypes]; ok {
		t.Fatal("ParamTypes should be dropped")
	}
	if v, _ := wire.MsgVar(fnOut, wire.FuncCallerFieldReturnType); v != 99 {
		t.Fatalf("return type lost: %d", v)
	}
	if len(wire.MsgList(fnOut, wire.FuncCallerFieldParams)) != 1 {
		t.Fatalf("params lost")
	}
}
