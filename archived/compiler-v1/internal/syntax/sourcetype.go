package syntax

import "strings"

// SourceType is a type reference: its rendered spelling, the file it
// was written in, and the syntax node it came from. Keeping the node
// matters: a rendered spelling alone loses parameter boundaries in
// inline function types. Moved from internal/compiler in V2-3d so the
// IR vocabulary can reference it without a cycle.
type SourceType struct {
	Text string
	File string
	Node *Node
}

// TypeAt builds a SourceType from a type syntax node in file.
func TypeAt(n *Node, file string) SourceType {
	return SourceType{Text: n.TokenText(), File: file, Node: n}
}

// Collection decomposes a collection type into family, key type and
// value type. Node-carried Map/List types decompose their type
// arguments from the syntax tree; other spellings fall back to the
// textual decomposition of CollectionTypes.
func (t SourceType) Collection() (string, SourceType, SourceType, bool) {
	if fields := unwrapToNode(t.Node, KindMapT).FindChildren(KindDomainType); len(fields) == 2 {
		return "Map", TypeAt(fields[0], t.File), TypeAt(fields[1], t.File), true
	}
	if item := unwrapToNode(t.Node, KindListT).FindChild(KindDomainType); item != nil {
		return "List", SourceType{Text: "int", File: t.File}, TypeAt(item, t.File), true
	}
	family, key, value, ok := CollectionTypes(t.Text)
	return family, SourceType{Text: key, File: t.File}, SourceType{Text: value, File: t.File}, ok
}

// CollectionTypes decomposes a textual collection spelling such as
// "List<int>" or "Map<string, int>" (arguments may nest angle
// brackets). Key is "int" for List.
func CollectionTypes(typ string) (family, key, value string, ok bool) {
	family, args, found := strings.Cut(typ, "<")
	if !found || !strings.HasSuffix(args, ">") {
		return "", "", "", false
	}
	args = args[:len(args)-1]
	if family == "List" && args != "" {
		return family, "int", args, true
	}
	if family != "Map" {
		return "", "", "", false
	}
	depth := 0
	for i, r := range args {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 && i > 0 && i+1 < len(args) {
				return family, strings.TrimSpace(args[:i]), strings.TrimSpace(args[i+1:]), true
			}
		}
	}
	return "", "", "", false
}

// unwrapToNode walks single-child chains down to the first node of
// kind k, or nil when the chain ends elsewhere (the compiler-side
// unwrapTo helper, which lives with bind).
func unwrapToNode(n *Node, k Kind) *Node {
	for n != nil {
		if n.Kind == k {
			return n
		}
		if len(n.Children) != 1 {
			break
		}
		n = n.Children[0]
	}
	return nil
}
