// Package lower copies sema's verdicts into IR, verbatim.
//
// It walks the parsed AST and sema.CheckResult only: every
// expression's Ref and type come from the checker's side
// tables (ByNode for nodes, TypesBySpan for type positions the
// checker could not key by node), and every declaration
// signature comes from ResolvedSig/ResolvedField. Lower never
// resolves a name, matches a call, or re-derives a type — the
// archguard no-resolve test bans the sema resolution entry
// points here. Its only computations are mechanical: frame
// slot numbering (source traversal order, recycled on scope
// exit: the saved next-slot is restored on pop), numeric ID lookup through the
// frozen allocator, and default-argument padding from the
// winning declaration's AST signature.
//
// Missing verdicts are diagnostics, never fallbacks: a node
// whose kind requires a Ref must carry a valid one, a
// structural node must carry none, and every non-nil
// expression must carry a type. Session fails closed on the
// returned Bag.
package lower
