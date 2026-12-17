package compiler

import (
	"fmt"

	"craftland/compiler/internal/compiler/parser/antlr"
	gen "craftland/compiler/internal/compiler/parser/gen"
	lex "craftland/compiler/internal/compiler/parser/lexer"
)

// errListener collects lexer/parser syntax errors for a source file.
type errListener struct{ msgs []string }

func (e *errListener) SyntaxError(recognizer antlr.Recognizer, offendingSymbol any, line, col int, msg string, ex antlr.RecognitionException) {
	e.msgs = append(e.msgs, fmt.Sprintf("%d:%d %s", line, col, msg))
}

func (e *errListener) ReportAmbiguity(recognizer antlr.Parser, dfa *antlr.DFA, startIndex, stopIndex int, exact bool, ambigAlts *antlr.BitSet, configs antlr.ATNConfigSet) {
}

func (e *errListener) ReportAttemptingFullContext(recognizer antlr.Parser, dfa *antlr.DFA, startIndex, stopIndex int, conflictingAlts *antlr.BitSet, configs antlr.ATNConfigSet) {
}

func (e *errListener) ReportContextSensitivity(recognizer antlr.Parser, dfa *antlr.DFA, startIndex, stopIndex int, prediction int, configs antlr.ATNConfigSet) {
}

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
	lexer := lex.NewFCGLexer(antlr.NewInputStream(src))
	stream := antlr.NewCommonTokenStream(lexer, 0)
	parser := gen.NewFCGParser(stream)
	el := &errListener{}
	parser.RemoveErrorListeners()
	parser.AddErrorListener(el)
	lexErrs := &errListener{}
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(lexErrs)
	tree := parser.SourceFile()
	root := dumpTree(tree)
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
	return root, toks, len(el.msgs) + len(lexErrs.msgs)
}
