package compiler

// firstTok returns the first terminal node in a parse subtree.
func firstTok(n *gnode) *gnode {
	if n == nil {
		return nil
	}
	if n.Rule == "" {
		return n
	}
	for _, c := range n.Children {
		if t := firstTok(c); t != nil {
			return t
		}
	}
	return nil
}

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
func parsePositioned(src string) (*gnode, []tokInfo, int) {
	root, errors := parseSourceTree(src)
	var toks []tokInfo
	pos := 0
	var assign func(n *gnode)
	assign = func(n *gnode) {
		if n == nil {
			return
		}
		if n.Rule == "" {
			if n.Channel == 0 {
				toks = append(toks, tokInfo{Text: n.Tok, Type: n.TokType, Pos: pos, Line: n.Line})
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
