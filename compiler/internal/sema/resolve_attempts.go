package sema

// Pattern G: named-resolution attempts are ordered data, one owner.
// Rows are semantic only; V1 source anchors live in comments.

type ResolvePurpose uint8

const (
	ResolveTypeName ResolvePurpose = iota + 1
	ResolveEnumDecl
)

type namedAttempt struct {
	origin  Origin
	kind    Kind
	prelude bool
}

type resolveAttempt struct {
	purpose ResolvePurpose
	origin  Origin
	kind    Kind
	prelude bool
}

// attemptMatrix is the single ordered table for named lookups.
// prelude=true => allow unimported unique same-origin fallback (V1
// nullableDeclaration / External prelude rule).
var attemptMatrix = []resolveAttempt{
	// Type-name resolution.
	// V1 bind/types.go namedTypeID (project) + nullableDeclaration origin loop (editor/builtin).
	{ResolveTypeName, OriginProject, KindType, false},
	{ResolveTypeName, OriginProject, KindEnum, false},
	{ResolveTypeName, OriginProject, KindTuple, false},
	{ResolveTypeName, OriginProject, KindAlias, false},
	{ResolveTypeName, OriginProject, KindComponent, false},
	{ResolveTypeName, OriginProject, KindFuncPoint, false},
	{ResolveTypeName, OriginEditor, KindType, true},
	{ResolveTypeName, OriginEditor, KindEnum, true},
	{ResolveTypeName, OriginEditor, KindTuple, true},
	{ResolveTypeName, OriginEditor, KindComponent, true},
	{ResolveTypeName, OriginBuiltin, KindType, true},
	{ResolveTypeName, OriginBuiltin, KindEnum, true},
	{ResolveTypeName, OriginBuiltin, KindTuple, true},
	{ResolveTypeName, OriginBuiltin, KindComponent, true},
	{ResolveTypeName, OriginBuiltin, KindAlias, true}, // V1 bind/aliases.go builtin alias prelude

	// Enum decl/member resolution.
	// V1 bind/enums.go bindEnum: project-visible, builtin
	// External(...,false); editor tier between them is the
	// declared-value editor-enum path (Phase 8: positive-ID
	// editor enums carry literals in the .fcc while the
	// snapshot Items stay empty). Bare editor members never
	// bind from decl alone — ResolveEnumItem requires a
	// literal value for editor-origin decls; snapshot values
	// join separately (ResolveEditorEnumItem, tried first by
	// the checker per V1 bindEditorEnum order).
	{ResolveEnumDecl, OriginProject, KindEnum, false},
	{ResolveEnumDecl, OriginEditor, KindEnum, true},   // declared-value editor enums only (see ResolveEnumItem)
	{ResolveEnumDecl, OriginBuiltin, KindEnum, false}, // builtin enum: External(...,false)
}

func attemptsFor(purpose ResolvePurpose) []namedAttempt {
	out := make([]namedAttempt, 0, len(attemptMatrix))
	for _, r := range attemptMatrix {
		if r.purpose != purpose {
			continue
		}
		out = append(out, namedAttempt{origin: r.origin, kind: r.kind, prelude: r.prelude})
	}
	return out
}

var (
	namedTypeAttempts = attemptsFor(ResolveTypeName)
	enumDeclAttempts  = attemptsFor(ResolveEnumDecl)
)

// resolveNamedByAttempts returns the first found symbol by
// ordered attempts; ambiguous/found stop the scan.
func (r *Registry) resolveNamedByAttempts(from Module, name string, attempts []namedAttempt) (SymbolID, bool) {
	for _, at := range attempts {
		res := r.Resolve(from, at.origin, at.kind, name, at.prelude)
		if res.Status == LookupAmbiguous {
			return SymbolID{}, false
		}
		if res.Status == LookupFound {
			return res.Symbol.ID, true
		}
	}
	return SymbolID{}, false
}
