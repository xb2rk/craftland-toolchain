package emit

import (
	"fmt"
	"slices"
	"strings"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
)

type exportedGraphMembers struct {
	functions map[string]string
	fields    map[string]bool
}

// Check registration, import edge and declaration independently of
// the binder. A valid graph ID alone does not authorize another graph's
// property or function declaration.
func (b *Builder) validateGraphLinks() error {
	members := map[string]exportedGraphMembers{}
	for _, g := range b.graphs {
		id := wire.MsgStr(g, wire.GraphFieldID)
		m := exportedGraphMembers{functions: map[string]string{}, fields: map[string]bool{}}
		for _, f := range wire.MsgList(g, wire.GraphFieldFunctions) {
			m.functions[wire.MsgStr(f, wire.FuncCallerFieldID)] = wire.MsgStr(f, wire.FuncCallerFieldName)
		}
		for _, v := range wire.MsgList(g, wire.GraphFieldVariables) {
			m.fields[wire.MsgStr(v, wire.VarDefFieldID)] = true
		}
		members[id] = m
	}
	for file, g := range b.graphs {
		from := wire.MsgStr(g, wire.GraphFieldID)
		row := b.manifest.ScriptDepend[from]
		err := bind.WalkCallers(g, "Graph", func(f *wire.Msg) error {
			op, _ := wire.MsgVar(f, wire.FuncCallerFieldType)
			fn := op == b.opcodes().InvokeGraphFunc || op == b.opcodes().StartGraphFunc
			if !fn && op != b.opcodes().GetGraphField && op != b.opcodes().SetGraphField {
				return nil
			}
			p := wire.MsgList(f, wire.FuncCallerFieldParams)
			if len(p) < 3 {
				return fmt.Errorf("incomplete graph link")
			}
			to := wire.MsgStr(p[1], wire.VarValueFieldStringValue)
			at := wire.MsgStr(p[2], wire.VarValueFieldStringValue)
			if ext, external := b.Editor.GraphIDs[to]; external {
				if b.manifest.GraphID2Path[to] != "" || slices.Contains(row.Scripts, to) {
					return fmt.Errorf("external graph registration appears in project inventory")
				}
				return b.validateEditorGraphLink(op, ext, at, p[0])
			}
			target, ok := members[to]
			if !ok || b.manifest.GraphID2Path[to] == "" || to != from && !slices.Contains(row.Scripts, to) {
				return fmt.Errorf("unknown graph link or missing script dependency")
			}
			if fn {
				name := strings.TrimPrefix(wire.MsgStr(f, wire.FuncCallerFieldName), "Invoke ")
				if target.functions[at] == "" || target.functions[at] != name {
					return fmt.Errorf("function %s does not belong to linked graph", name)
				}
			} else if !target.fields[at] {
				return fmt.Errorf("property does not belong to linked graph")
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
	}
	return nil
}
