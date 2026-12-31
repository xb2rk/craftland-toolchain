package compiler

import "craftland/compiler/internal/syntax"

// tokInfo is one channel-0 terminal in source order.
type tokInfo struct {
	Text string
	Type int
	Pos  int
	Line int
}

// parsePositioned parses one FCG source and returns its parse tree with
// rendered positions. Positions are not stored in a package-global map;
// callers that need token offsets walk the returned tree themselves.
func parsePositioned(src string) (*syntax.Node, []tokInfo, int) {
	root, errors := parseSourceTree(src)
	var toks []tokInfo
	pos := 0
	var assign func(n *syntax.Node)
	assign = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n.Kind == syntax.KindNone {
			if n.Channel == 0 {
				toks = append(toks, tokInfo{Text: n.Tok, Type: int(n.TokType), Pos: pos, Line: n.Line})
				pos++
			}
			return
		}
		for _, c := range n.Children {
			assign(c)
		}
	}
	assign(root)
	return root, toks, errors
}
