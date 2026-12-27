package emit

import (
	"strconv"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

func (c *EmitCtx) emitAlias(d syntax.Decl) []*wire.Msg {
	var entries []*wire.Msg
	var emit func(*syntax.Node, uint64, string, string)
	emit = func(node *syntax.Node, id uint64, name, site string) {
		op, leaf, children := bind.AliasNode(node)
		field := wire.UgcTypeFieldAcceptTypeIDs
		var refs []uint64
		if op == "" {
			refs = append(refs, c.typeIDOfSource(syntax.SourceType{Text: leaf, File: c.File, Node: node}))
		} else {
			if op == "&" {
				field = wire.UgcTypeFieldBaseTypeIDs
			}
			for i, child := range children {
				if _, childType, _ := bind.AliasNode(child); childType != "" {
					refs = append(refs, c.typeIDOfSource(syntax.SourceType{Text: childType, File: c.File, Node: child}))
				} else {
					childSite := site + "/" + strconv.Itoa(i)
					childID := c.Alloc.StableID("alias", childSite)
					emit(child, childID, "", childSite)
					refs = append(refs, childID)
				}
			}
		}
		m := wire.NewMsg(map[int][]any{wire.UgcTypeFieldDeclare: wire.V64(4), wire.UgcTypeFieldID: wire.V64(id), field: {refs}})
		if name != "" {
			m.V[wire.UgcTypeFieldName] = wire.S1(name)
		}
		entries = append(entries, m)
	}
	emit(d.AliasExpr, c.Alloc.Types[d.Name], d.Name, d.File+"#"+d.Name)
	return entries
}
