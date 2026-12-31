package syntax

import (
	"reflect"
	"strings"

	"craftland/compiler/internal/parser/antlr"
)

// Build converts an ANTLR parse tree into the typed AST. ruleNames is the
// parser rule-name table (antlroracle.Source.RuleNames()); it is used only to
// recognize out-of-range rule indexes, never as the Kind source - Kind
// comes from GetRuleIndex() directly.
//
// The walk mirrors the legacy dumpTree exactly: same child order, every
// terminal preserved with its token type, channel and position. Two
// cases dumpTree handled by inventing a rule name become explicit here:
//
//   - a tree node that is neither a terminal nor a RuleContext, and
//   - a RuleContext whose rule index falls outside ruleNames,
//
// both produce a KindError node carrying the legacy reflect-derived name
// in RawRule, so equivalence tests can show such nodes never occur on
// well-formed parses instead of silently propagating a made-up name.
func Build(tree antlr.Tree, ruleNames []string) *Node {
	if tn, ok := tree.(antlr.TerminalNode); ok {
		sym := tn.GetSymbol()
		return &Node{
			Kind:    KindNone,
			Tok:     sym.GetText(),
			TokType: TokKind(sym.GetTokenType()),
			Channel: sym.GetChannel(),
			Line:    sym.GetLine(),
			Col:     sym.GetColumn(),
		}
	}
	rc, ok := tree.(antlr.RuleContext)
	if !ok {
		return &Node{Kind: KindError, RawRule: reflect.TypeOf(tree).String()}
	}
	index := rc.GetRuleIndex()
	if index < 0 || index >= len(ruleNames) {
		name := reflect.TypeOf(tree).String()
		name = name[strings.LastIndex(name, ".")+1:]
		name = strings.TrimSuffix(strings.TrimPrefix(name, "*"), "Context")
		raw := strings.ToLower(name[:1]) + name[1:]
		return &Node{Kind: KindError, RawRule: raw}
	}
	n := &Node{Kind: Kind(index)}
	if children := rc.GetChildren(); len(children) != 0 {
		n.Children = make([]*Node, len(children))
		for i, child := range children {
			n.Children[i] = Build(child, ruleNames)
		}
	}
	return n
}
