package loader

import "craftland/compiler/internal/syntax"

// Callable is one resolved call target: a builtin library function, a
// project function, or a graph function, with its signature and
// routing metadata. The loader builds the builtin entries; bind
// builds project/graph entries with the same shape.
type Callable struct {
	File     string
	Owner    string
	Name     string
	Position string
	Result   string
	GraphID  string
	Params   []syntax.Param
	APIID    uint64
	Builtin  bool
	Async    bool
	// ResultType is the declared result type syntax node, when the
	// declaration carried one (bind uses it for typed results).
	ResultType *syntax.Node
	Platform   string
}
