package bind

import (
	"fmt"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

// BindEditorIDs binds editor components, events, enums and props into
// the canonical ID tables.
func BindEditorIDs(ids Bindings, e *loader.EditorSnapshot) error {
	for name, id := range e.Components {
		if err := BindKey(ids, NamedBindingKey(TypeSpace, "editor-type", name), id); err != nil {
			return err
		}
	}
	for site, signature := range e.Events {
		if err := BindKey(ids, NamedBindingKey(EventSpace, "editor-event", loader.SymbolName(site)), signature.ID); err != nil {
			return err
		}
	}
	for id, name := range e.EnumTypes {
		if err := BindKey(ids, NamedBindingKey(TypeSpace, "editor-enum", name), id); err != nil {
			return err
		}
	}
	for id, p := range e.Props {
		if err := BindKey(ids, NamedBindingKey(PropSpace, "editor-prop", p.Component+"."+p.Name), id); err != nil {
			return err
		}
	}
	return nil
}

// BindStockReceiverTypes binds the stock receiver type witness: the
// stock binary uses one return type per receiver kind in a generation,
// bound only at the no-argument intrinsic with the matching opcode and
// name. An inconsistent or colliding witness cannot authorize
// comparison.
func BindStockReceiverTypes(graphs map[string]*wire.Msg, ids Bindings, seed uint64) error {
	seen := map[string]uint64{}
	for _, g := range graphs {
		err := WalkCallers(g, "Graph", func(f *wire.Msg) error {
			op, _ := wire.MsgVar(f, wire.FuncCallerFieldType)
			if op != DefaultOpcodeTable().GlobalEntity && op != DefaultOpcodeTable().ThisEntity {
				return nil
			}
			bk := ReceiverBindingKey(false)
			label, key := "Invoke ThisEntity", bk.Name
			if op == DefaultOpcodeTable().GlobalEntity {
				bk = ReceiverBindingKey(true)
				label, key = "Invoke GetGlobalEntity", bk.Name
			}
			if wire.MsgStr(f, wire.FuncCallerFieldName) != label || len(f.V[wire.FuncCallerFieldParams]) != 0 {
				return fmt.Errorf("unproved receiver shape for %s", label)
			}
			id, ok := wire.MsgVar(f, wire.FuncCallerFieldReturnType)
			if !ok || id <= seed || (seen[key] != 0 && seen[key] != id) {
				return fmt.Errorf("unproved receiver type %d for %s", id, label)
			}
			seen[key] = id
			return BindKey(ids, bk, id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
