// Package syntax owns the typed FCG AST built from the generated ANTLR
// parse tree (D-049, wave V2-1).
//
// This package is the additive first sub-slice of the V2 syntax slice: it
// builds a typed tree next to the legacy gnode tree in
// craftland/compiler/internal/compiler, which production code still reads
// until the index/bind transition slices (V2-1b below, then V2-3) move the
// consumers over. Nothing in production imports this package yet; its
// contract is pinned by the equivalence tests in syntax_test.go.
//
// Equivalence guarantee (the reason the dual-run is safe):
//
//   - Build walks the same antlr.Tree dumpTree walks, preserving child
//     order and every terminal token (all channels, with TokType, Channel,
//     Line and Col).
//   - Rule nodes carry Kind from GetRuleIndex(); terminal nodes carry
//     KindNone. The legacy stringly-typed Rule field and its reflect-based
//     fallback are gone: a node the builder cannot classify gets KindError
//     and keeps the legacy reflect name in RawRule for debugging, instead
//     of silently inventing a rule name.
//   - Chan0Tokens, TokenText and Hash therefore reproduce the legacy
//     chan0Toks/tokTextJoined/hashNode results token-for-token, so
//     SigHash/BodyHash values do not change when consumers migrate.
//
// Kind and TokKind are generated tables aliasing gen.FCGParserRULE_* and
// gen.FCGParser<TOKEN> constants (kind.go, tokind.go). Guard tests pin
// them to parser.RuleNames() and to the FCGLexer.tokens vocabulary, so a
// grammar regeneration that reorders rules or renumbers tokens fails
// here first, loudly, instead of corrupting trees downstream.
//
// Migration roadmap (D-048/D-049): V2-1b moves the index builders
// (parseSourceTree, indexParsedFile, ast.go header builders) and the
// Decl/Member/Param node pointer fields onto Node; V2-3 moves bind;
// V2-5 moves the parse-cache codec. Statement/header wrapper views are
// added with those consumers; wrapper.go currently covers the expression
// family, QualifiedIdent and DomainType.
package syntax
