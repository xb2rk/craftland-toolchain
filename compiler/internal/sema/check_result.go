package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Resolved is the checker's verdict for one AST node: the Ref
// lower copies into IR (when the node kind carries one), the
// resolved type, and the statement-level facts lower/emit
// need that are not name resolutions (per-operand $modify
// temp capture for compound writes, synthesized for-index
// step). Structural nodes carry Type only and must have
// HasRef=false; value nodes whose kind requires a Ref are
// HasRef=true. Lower fails closed on any node violating that
// split.
type Resolved struct {
	Ref               Ref
	HasRef            bool
	Type              TypeHandle
	HasType           bool
	TempCaptureObject bool
	TempCaptureIndex  bool
	StepDelta         int64
	HasStepDelta      bool
	// LitCast is the stamped literal-cast action (
	//), present only on cast nodes whose operand is a
	// literal; lower copies it into ir.CastPayload verbatim.
	LitCast    dialect.CastLitAction
	HasLitCast bool
}

// ResolvedParam is one resolved signature parameter.
// DeclSpan is the wire declPos anchor for locals bound to
// this parameter: the name token, or the `out` keyword span
// for out params (stock anchor rule).
type ResolvedParam struct {
	Name       string
	NameSpan   contract.Span
	DeclSpan   contract.Span
	Type       TypeHandle
	HasType    bool
	Out        bool
	HasDefault bool
	Default    *Resolved
}

// ResolvedSig is one resolved signature (func decl, header
// func, anon func, declare func). Lower renders it into IR
// without re-resolving any spelling.
type ResolvedSig struct {
	Async     bool
	Params    []ResolvedParam
	Result    TypeHandle
	HasResult bool
}

// ResolvedField is one field declaration's resolved type:
// declared, or inferred from its initializer during the graph
// pre-pass.
type ResolvedField struct {
	Type    TypeHandle
	HasType bool
}

// CheckResult is the immutable output of CheckProgram. ByNode
// is keyed by AST node pointer identity (parser nodes are
// distinct allocations); Sigs/Fields are keyed by the decl
// nodes that own signatures and field declarations, because
// DomainType values are neither hashable nor pointer-stable.
type CheckResult struct {
	ByNode   map[ast.Node]Resolved
	Sigs     map[ast.Node]ResolvedSig
	Fields   map[*ast.FieldDecl]ResolvedField
	Diags    *contract.Bag
	Elements *ElementEnumRecorder
	// TypesBySpan records every type position the checker
	// resolved by its source span: DomainType values are not
	// pointer-stable keys, so body type positions (cast,
	// typeof, generic args, literal element types, var-decl
	// declared types) are keyed by span for lower to copy
	// without re-resolving spellings.
	TypesBySpan map[contract.Span]TypeHandle
	// TypeOrder lists every type handle the checker
	// recorded, in encounter order (node verdicts and type
	// positions interleaved as checking produced them).
	// InternDerivedTypes walks it directly instead of
	// re-sorting the side-maps by span.
	TypeOrder []TypeHandle
}
