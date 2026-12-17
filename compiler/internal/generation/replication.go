package generation

import (
	"slices"

	"craftland/compiler/internal/compwire"
)

// SameReplication compares ordered symbolic operands, including cases
// where a wrong ID happens to be another valid property of the same
// graph. Ordered symbolic prop operands must match across spaces.
func SameReplication(ctx *Context, a, b *compwire.Msg, from, to map[uint64]string) bool {
	refs := func(g *compwire.Msg, names map[uint64]string) []string {
		var result []string
		ScanGraphIDs(ctx, g, nil, nil, nil, func(f *compwire.Msg) {
			if ctx.RoleOf(f).Space != "prop" {
				return
			}
			args := compwire.MsgList(f, compwire.FuncCallerFieldParams)
			pos := ctx.RoleOf(f).Position
			if len(args) <= pos {
				return
			}
			id, ok := compwire.MsgVar(args[pos], compwire.VarValueFieldInt64Value)
			if !ok {
				return
			}
			name := names[id]
			if name == "" {
				name = "#" + U64s(id)
			}
			result = append(result, compwire.MsgStr(f, compwire.FuncCallerFieldName)+":"+name)
		})
		return result
	}
	return slices.Equal(refs(a, from), refs(b, to))
}
