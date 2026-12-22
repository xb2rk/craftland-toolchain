package syntax

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Node is one node of the typed AST. A node is either a rule node
// (Kind >= 0, Children holds the grammar children in source order) or a
// terminal node (Kind == KindNone, Tok and the token fields are set).
// KindError nodes keep the legacy reflect-derived name in RawRule.
type Node struct {
	Kind Kind

	// RawRule is only set for KindError nodes: the reflect type string
	// the legacy dumpTree fallback would have produced. It exists for
	// debugging and equivalence tests, never for matching.
	RawRule string

	// Tok is the terminal token text. It is empty on rule nodes.
	Tok string

	// TokType is the ANTLR token type of a terminal node (see TokKindXYZ
	// constants). The field keeps the ANTLR name so ports of legacy
	// token comparisons stay mechanical.
	TokType TokKind

	// Channel is the ANTLR token channel; channel 0 is the main channel
	// every legacy helper read.
	Channel int

	Line int
	Col  int

	// Children holds rule and terminal children in source order,
	// including terminals on non-main channels, exactly as the parse
	// tree presents them.
	Children []*Node
}

// IsTerminal reports whether n is a terminal (token) node.
func (n *Node) IsTerminal() bool { return n != nil && n.Kind == KindNone }

// IsRule reports whether n is a grammar rule node.
func (n *Node) IsRule() bool { return n != nil && n.Kind >= 0 }

// Chan0Tokens returns the main-channel terminal tokens under n in
// document order. Port of the legacy chan0Toks walk.
func (n *Node) Chan0Tokens() []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(x *Node) {
		if x == nil {
			return
		}
		if x.Kind == KindNone {
			if x.Channel == 0 {
				out = append(out, x)
			}
			return
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(n)
	return out
}

// TokenText joins the main-channel token texts under n. Port of the
// legacy tokTextJoined.
func (n *Node) TokenText() string {
	var sb strings.Builder
	for _, t := range n.Chan0Tokens() {
		sb.WriteString(t.Tok)
	}
	return sb.String()
}

// Hash returns the legacy hashNode digest: the first 16 hex chars of the
// SHA-256 over "TokType NUL Tok NUL" for each main-channel token. It is
// the SigHash/BodyHash algorithm; keeping it byte-identical is what makes
// the dual-run safe.
func (n *Node) Hash() string {
	if n == nil {
		return ""
	}
	h := sha256.New()
	for _, t := range n.Chan0Tokens() {
		fmt.Fprintf(h, "%d\x00%s\x00", int(t.TokType), t.Tok)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// FirstToken returns the first main-channel terminal token under n, or
// nil. Port of the legacy firstTok helper.
func (n *Node) FirstToken() *Node {
	toks := n.Chan0Tokens()
	if len(toks) == 0 {
		return nil
	}
	return toks[0]
}

// IdentText returns the text of the first main-channel token under n.
// Port of the legacy identOf helper, used for qualifiedIdent and other
// single-identifier subtrees.
func (n *Node) IdentText() string {
	if t := n.FirstToken(); t != nil {
		return t.Tok
	}
	return ""
}

// FindChild returns the first direct child of Kind k, or nil.
func (n *Node) FindChild(k Kind) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Kind == k {
			return c
		}
	}
	return nil
}

// FindChildren returns every direct child of Kind k in source order.
func (n *Node) FindChildren(k Kind) []*Node {
	var out []*Node
	if n == nil {
		return out
	}
	for _, c := range n.Children {
		if c.Kind == k {
			out = append(out, c)
		}
	}
	return out
}

// DomainTypeName extracts the named type from a domainType subtree: the
// first general_identifier_token not nested inside a generic argument.
// Port of the legacy domainTypeName helper in ast.go.
func DomainTypeName(dt *Node) string {
	if dt == nil {
		return ""
	}
	var walk func(n *Node, nested bool) string
	walk = func(n *Node, nested bool) string {
		if n.Kind == KindGeneralIdentifierToken && !nested {
			return n.IdentText()
		}
		for _, c := range n.Children {
			if s := walk(c, nested || c.Kind == KindDomainType && c != dt); s != "" {
				return s
			}
		}
		return ""
	}
	if s := walk(dt, false); s != "" {
		return s
	}
	toks := dt.Chan0Tokens()
	if len(toks) > 0 {
		return toks[0].Tok
	}
	return ""
}

// TypeNameOf extracts the named type from a type_ node: its first
// identifier-ish token, skipping generic arguments. Port of the legacy
// typeNameOf helper in ast.go.
func TypeNameOf(t *Node) string {
	if t == nil {
		return ""
	}
	var walk func(n *Node) string
	walk = func(n *Node) string {
		if n.Kind == KindGeneralIdentifierToken {
			return n.IdentText()
		}
		for _, c := range n.Children {
			if c.Kind == KindDomainType {
				continue
			}
			if s := walk(c); s != "" {
				return s
			}
		}
		return ""
	}
	if s := walk(t); s != "" {
		return s
	}
	toks := t.Chan0Tokens()
	if len(toks) > 0 {
		return toks[0].Tok
	}
	return ""
}
