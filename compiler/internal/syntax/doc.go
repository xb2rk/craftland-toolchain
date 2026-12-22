// Package syntax owns the typed FCG AST built from the generated ANTLR
// parse tree (D-049, wave V2-1).
//
// Status after V2-1b: this package started as an additive dual-run
// (V2-1a); the compiler index builders and every bind/emit signature
// that consumed the legacy gnode tree have since migrated onto Node in
// V2-1b - the FileIndex graph tree, the Decl/Member/Param node fields
// and sourceType's node are all *Node, and the parse/L2 cache codecs
// serialize Node directly (formats bumped with no migration: FCL2IDX,
// fcg-l2-graph-v2). The contract remains pinned by the equivalence
// tests in syntax_test.go, which walk the ANTLR tree independently.
// The index model (Decl/Member/Param/Import/FileIndex in index.go)
// also lives here since V2-3a, with its *Node fields exported for the
// sibling zones; ProjectIndex stays in the pipeline package until the
// declaration-registry ownership redesign (see V2-3-ZONES.md). The
// index builders (IndexParsedFile and the header/member builders in
// indexbuild.go) also live here since V2-3c-1b, so the loader can
// index library sources without importing the pipeline package.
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
// Migration roadmap (D-048/D-049): V2-3 moves bind into its own package
// and deletes the thin helper wrappers in internal/compiler/ast.go
// (findChild, tokTextJoined, hashNode, ...) in favour of the Node
// methods; V2-5 relocates the cache codec into the incremental zone.
// Statement/header wrapper views are added with those consumers;
// wrapper.go currently covers the expression family, QualifiedIdent
// and DomainType.
package syntax
