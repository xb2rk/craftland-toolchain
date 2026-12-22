package compiler

import (
	"fmt"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

func (b *bundleBuilder) validateEditorGraphLink(op uint64, target loader.EditorGraph, fieldID string, receiver *wire.Msg) error {
	host := wire.MsgFirst(receiver, wire.VarValueFieldFuncValue)
	hostOp, _ := wire.MsgVar(host, wire.FuncCallerFieldType)
	if op != opGetGraphField || !target.FieldIDs[fieldID] || hostOp != opGlobalEntity ||
		wire.MsgStr(host, wire.FuncCallerFieldName) != "Invoke GetGlobalEntity" || len(wire.MsgList(host, wire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph field reference")
	}
	return nil
}
