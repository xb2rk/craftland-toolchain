package validate

import (
	"fmt"

	"craftland/compiler/internal/wire"
)

// decodeBlob requires the UGC envelope (field 2) and a
// non-empty payload, then schema-decodes.
func decodeBlob(data []byte, kind wire.MessageKind) *wire.Msg {
	var wrapped bool
	for _, f := range wire.ParseFields(data) {
		if f.Num == 2 && f.Wire == 2 {
			wrapped = true
			break
		}
	}
	if !wrapped {
		return nil
	}
	inner := wire.UnwrapBlob(data)
	if len(inner) == 0 {
		return nil
	}
	return wire.DecodeMsg(inner, kind)
}

// checkUnknown rejects any message carrying fields the schema
// did not claim (unknown numbers or wire mismatches land in U).
func checkUnknown(m *wire.Msg) error {
	if m == nil {
		return nil
	}
	if len(m.U) != 0 {
		return fmt.Errorf("unknown %s field(s)", m.Kind)
	}
	for _, spec := range wire.Schemas[m.Kind] {
		if spec.Kind != wire.KindMessage {
			continue
		}
		for _, sub := range m.GetMessages(spec.Field) {
			if err := checkUnknown(sub); err != nil {
				return err
			}
		}
	}
	return nil
}

// walkCallers visits every FuncCaller in the tree rooted at m.
func walkCallers(m *wire.Msg, visit func(*wire.Msg) error) error {
	if m == nil {
		return nil
	}
	if m.Kind == wire.MsgFuncCaller {
		if err := visit(m); err != nil {
			return err
		}
	}
	for _, spec := range wire.Schemas[m.Kind] {
		if spec.Kind != wire.KindMessage {
			continue
		}
		for _, sub := range m.GetMessages(spec.Field) {
			if err := walkCallers(sub, visit); err != nil {
				return err
			}
		}
	}
	return nil
}
