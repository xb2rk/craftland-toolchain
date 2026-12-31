package syntax

// Typed views over Node for the rules whose consumers today pattern-match
// by counting children and comparing token text (see
// TYPED-AST-INVENTORY.md section 2). Each view is a thin wrapper: the
// constructor checks the Kind, the methods name the child roles the
// legacy patterns encode. Views are nil-safe and report !ok instead of
// panicking when the shape does not match.

// QualifiedIdent is a qualifiedIdent node.
type QualifiedIdent struct{ *Node }

// AsQualifiedIdent wraps n if it is a qualifiedIdent node.
func AsQualifiedIdent(n *Node) (QualifiedIdent, bool) {
	if n == nil || n.Kind != KindQualifiedIdent {
		return QualifiedIdent{}, false
	}
	return QualifiedIdent{n}, true
}

// Ident returns the first identifier of the chain. Port of the legacy
// identOf(findChild(x, "qualifiedIdent")) idiom.
func (q QualifiedIdent) Ident() string {
	if q.Node == nil {
		return ""
	}
	return q.Node.IdentText()
}

// Chain returns the identifier chain segments in source order, splitting
// the main-channel tokens on "." separators.
func (q QualifiedIdent) Chain() []string {
	if q.Node == nil {
		return nil
	}
	var out []string
	for _, t := range q.Node.Chan0Tokens() {
		if t.Tok != "." {
			out = append(out, t.Tok)
		}
	}
	return out
}

// DomainType is a domainType node.
type DomainType struct{ *Node }

// AsDomainType wraps n if it is a domainType node.
func AsDomainType(n *Node) (DomainType, bool) {
	if n == nil || n.Kind != KindDomainType {
		return DomainType{}, false
	}
	return DomainType{n}, true
}

// Name returns the named type of the domainType (see DomainTypeName).
func (d DomainType) Name() string {
	if d.Node == nil {
		return ""
	}
	return DomainTypeName(d.Node)
}

// Text returns the joined main-channel token text of the domainType.
func (d DomainType) Text() string {
	if d.Node == nil {
		return ""
	}
	return d.Node.TokenText()
}

// Expression is an expression node. The methods port the child-counting
// patterns currently open-coded in binding.go and collection_ir.go:
//
//	(value)            -> Parenthesized
//	value.name         -> QualifiedAccess
//	value as Type      -> Cast
//	callee(args)       -> Call
//	value.name(args)   -> QualifiedCall
//	base[index]        -> Index
type Expression struct{ *Node }

// AsExpression wraps n if it is an expression node.
func AsExpression(n *Node) (Expression, bool) {
	if n == nil || n.Kind != KindExpression {
		return Expression{}, false
	}
	return Expression{n}, true
}

// Parenthesized reports the (inner) shape and returns the inner node.
func (e Expression) Parenthesized() (*Node, bool) {
	if e.Node == nil || len(e.Children) != 3 {
		return nil, false
	}
	if e.Children[0].Tok == "(" && e.Children[2].Tok == ")" {
		return e.Children[1], true
	}
	return nil, false
}

// QualifiedAccess reports the value.name shape: value.name returns the
// base node and the qualifiedIdent name node.
func (e Expression) QualifiedAccess() (base, name *Node, ok bool) {
	if e.Node == nil || len(e.Children) != 3 {
		return nil, nil, false
	}
	if e.Children[1].Tok == "." && e.Children[2].Kind == KindQualifiedIdent {
		return e.Children[0], e.Children[2], true
	}
	return nil, nil, false
}

// Cast reports the value as Type shape.
func (e Expression) Cast() (value, target *Node, ok bool) {
	if e.Node == nil || len(e.Children) != 3 {
		return nil, nil, false
	}
	if e.Children[1].Tok == "as" {
		return e.Children[0], e.Children[2], true
	}
	return nil, nil, false
}

// Call reports the callee(args) shape: callee is Children[0] and args
// starts at the "(" token (Children[1:]), matching the legacy
// collectCallArgs input slice.
func (e Expression) Call() (callee *Node, args []*Node, ok bool) {
	if e.Node == nil || len(e.Children) < 3 {
		return nil, nil, false
	}
	if e.Children[1].Tok == "(" {
		return e.Children[0], e.Children[1:], true
	}
	return nil, nil, false
}

// QualifiedCall reports the value.name(args) shape.
func (e Expression) QualifiedCall() (base, name *Node, args []*Node, ok bool) {
	if e.Node == nil || len(e.Children) < 4 {
		return nil, nil, nil, false
	}
	if e.Children[1].Tok == "." && e.Children[2].Kind == KindQualifiedIdent && e.Children[3].Tok == "(" {
		return e.Children[0], e.Children[2], e.Children[3:], true
	}
	return nil, nil, nil, false
}

// Index reports the base[index] shape.
func (e Expression) Index() (base, index *Node, ok bool) {
	if e.Node == nil || len(e.Children) != 2 {
		return nil, nil, false
	}
	if e.Children[1].Kind == KindIndex {
		return e.Children[0], e.Children[1], true
	}
	return nil, nil, false
}
