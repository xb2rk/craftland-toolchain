package compiler

// Thin wrappers over the compwire message constructors (V2-3e-3b).
// Bind code calls the compwire forms directly after its move; emit
// code keeps these established shapes.

import (
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
)

func msg(fields map[int][]any) *wire.Msg { return wire.NewMsg(fields) }
func strVal(s string) *wire.Msg          { return wire.VarValueString(s) }
func intVal(n int64) *wire.Msg           { return wire.VarValueInt(n) }
func boolVal(b bool) *wire.Msg           { return wire.VarValueBool(b) }
func v64(v uint64) []any                 { return wire.V64(v) }
func s1(s string) []any                  { return wire.S1(s) }
func sub(m *wire.Msg) []any              { return wire.Sub(m) }
func msgsToAny(msgs []*wire.Msg) []any   { return wire.MsgsToAny(msgs) }

func funcVal(caller *wire.Msg) *wire.Msg { return wire.FuncVal(caller) }
func listVal(items []*wire.Msg) *wire.Msg {
	return wire.ListVal(items)
}

func caller(idPos string, name string, typ uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	return wire.Caller(idPos, name, typ, params, subs)
}

func statementCaller(pos, name string, op uint64, ops, body []*wire.Msg) *wire.Msg {
	m := caller(pos, name, op, ops, body)
	m.V[wire.FuncCallerFieldReturnType] = v64(bind.RetSub)
	return m
}
