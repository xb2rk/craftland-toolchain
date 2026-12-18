// Package parser owns reusable recognizers for the pinned FCG/FCC grammar.
package parser

import (
	"craftland/compiler/internal/compiler/parser/antlr"
	gen "craftland/compiler/internal/compiler/parser/gen"
	lex "craftland/compiler/internal/compiler/parser/lexer"
)

// Source reuses the lexer and parser prediction tables across a sequence of
// files. Consume each tree before parsing the next file.
type Source struct {
	lexer  *lex.FCGLexer
	parser *gen.FCGParser
	errors syntaxErrors
}

type syntaxErrors struct {
	antlr.DefaultErrorListener
	count int
}

func (e *syntaxErrors) SyntaxError(antlr.Recognizer, any, int, int, string, antlr.RecognitionException) {
	e.count++
}

func (s *Source) Parse(text string) (*gen.SourceFileContext, int) {
	input := antlr.NewInputStream(text)
	if s.lexer == nil {
		s.lexer = lex.NewFCGLexer(input)
		s.lexer.RemoveErrorListeners()
		s.lexer.AddErrorListener(&s.errors)
		s.parser = gen.NewFCGParser(antlr.NewCommonTokenStream(s.lexer, 0))
		s.parser.RemoveErrorListeners()
		s.parser.AddErrorListener(&s.errors)
	} else {
		s.lexer.SetInputStream(input)
		s.parser.SetInputStream(antlr.NewCommonTokenStream(s.lexer, 0))
	}
	s.errors.count = 0
	tree := s.parser.SourceFile()
	return tree.(*gen.SourceFileContext), s.errors.count
}

// RuleNames returns the grammar rule names for the tree from Parse.
func (s *Source) RuleNames() []string { return s.parser.GetRuleNames() }
