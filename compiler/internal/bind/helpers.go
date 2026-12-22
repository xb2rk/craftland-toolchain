package bind

// Transition helpers over syntax.Node (V2-1b shapes). Bind code calls
// these established forms; syntax.Node methods remain the underlying
// implementation. Deletion gate is the same as the compiler-side
// wrappers: zero call sites outside bind's own consumers.

import (
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

// WalkCallers visits every FuncCaller node in a wire tree under
// schema, depth-first in field order.
func WalkCallers(m *wire.Msg, schema string, visit func(*wire.Msg) error) error {
	if m == nil {
		return nil
	}
	if schema == "FuncCaller" {
		if err := visit(m); err != nil {
			return err
		}
	}
	for field, values := range m.V {
		spec := wire.Schemas[schema][field]
		for _, value := range values {
			if sub, ok := value.(*wire.Msg); ok {
				if err := WalkCallers(sub, spec.Sub, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func statementCaller(pos, name string, op uint64, ops, body []*wire.Msg) *wire.Msg {
	m := wire.Caller(pos, name, op, ops, body)
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(RetSub)
	return m
}

func findChild(n *syntax.Node, k syntax.Kind) *syntax.Node { return n.FindChild(k) }

func findChildren(n *syntax.Node, k syntax.Kind) []*syntax.Node { return n.FindChildren(k) }

func allChan0(n *syntax.Node) []*syntax.Node { return n.Chan0Tokens() }

func tokTextJoined(n *syntax.Node) string { return n.TokenText() }

func hashNode(n *syntax.Node) string { return n.Hash() }

func identOf(n *syntax.Node) string { return n.IdentText() }

func domainTypeName(dt *syntax.Node) string { return syntax.DomainTypeName(dt) }

func typeNameOf(t *syntax.Node) string { return syntax.TypeNameOf(t) }

func firstTok(n *syntax.Node) *syntax.Node { return n.FirstToken() }

func unquoteStringTok(n *syntax.Node) string {
	for _, t := range n.Chan0Tokens() {
		s := t.Tok
		if len(s) >= 2 && (s[0] == '"' || s[0] == '`') {
			s = s[1 : len(s)-1]
		}
		return s
	}
	return ""
}
