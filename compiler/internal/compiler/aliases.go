package compiler

import "strings"

// A disjunction accepts any of its declared alternatives. Intersection
// constraints need a separate type proof and leave this path unavailable.
func aliasAlternatives(node *gnode) []string {
	if node == nil {
		return nil
	}
	k := node.Children
	switch {
	case len(k) == 1 && k[0].Rule == "domainType":
		return []string{tokTextJoined(k[0])}
	case len(k) == 3 && k[0].Tok == "(" && k[2].Tok == ")":
		return aliasAlternatives(k[1])
	case len(k) == 3 && k[1].Tok == "|":
		left, right := aliasAlternatives(k[0]), aliasAlternatives(k[2])
		if len(left) != 0 && len(right) != 0 {
			return append(left, right...)
		}
	}
	return nil
}

func (c *graphCtx) visibleAliasTypes(file, typ string) []string {
	name := typ[strings.LastIndex(typ, ".")+1:]
	if c.alloc.Types[name] != 0 {
		if d, ok := c.visibleDeclAt(file, "alias", typ); ok {
			return d.aliasTypes
		}
		return nil
	}
	if choices := c.bs.aliases[typ]; len(choices) == 1 {
		return choices[0]
	}
	return nil
}

func (c *graphCtx) aliasAccepts(file, typ string, v typedOperand) bool {
	choices := c.visibleAliasTypes(file, typ)
	if len(choices) == 0 {
		return false
	}
	seen := map[string]bool{typ: true}
	var accepts func([]string) bool
	accepts = func(types []string) bool {
		for _, choice := range types {
			if operandAssignable(choice, v) || c.componentTypeAssignable(v.source.file, choice, v.typ) {
				return true
			}
			if !seen[choice] {
				seen[choice] = true
				if accepts(c.visibleAliasTypes(file, choice)) {
					return true
				}
			}
		}
		return false
	}
	return accepts(choices)
}
