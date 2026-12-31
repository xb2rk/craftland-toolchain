package sema

import "craftland/compiler/internal/contract"

// Pattern G: named-resolution attempts are ordered data, one owner.
// Each row embeds contract.Rule (ID/Why/Source); group-level
// rationale that spans rows stays in comments at the table.

type ResolvePurpose uint8

const (
	ResolveTypeName ResolvePurpose = iota + 1
	ResolveEnumDecl
)

type attempt struct {
	contract.Rule
	purpose ResolvePurpose
	origin  Origin
	kind    Kind
	prelude bool
}

// attemptMatrix is the single ordered table for named lookups.
// prelude=true => allow unimported unique same-origin fallback (
// nullableDeclaration / External prelude rule).
var attemptMatrix = []attempt{
	// Type-name resolution.
	// bind/types.go namedTypeID (project) + nullableDeclaration origin loop (editor/builtin).
	{contract.Rule{ID: "attempt-type-project-type", Why: "project type names first", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindType, false},
	{contract.Rule{ID: "attempt-type-project-enum", Why: "project enum names next", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindEnum, false},
	{contract.Rule{ID: "attempt-type-project-tuple", Why: "project tuple names next", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindTuple, false},
	{contract.Rule{ID: "attempt-type-project-alias", Why: "project alias names next", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindAlias, false},
	{contract.Rule{ID: "attempt-type-project-component", Why: "project component names next", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindComponent, false},
	{contract.Rule{ID: "attempt-type-project-funcpoint", Why: "project funcpoint names last in project tier", Source: "bind/types.go namedTypeID"}, ResolveTypeName, OriginProject, KindFuncPoint, false},
	{contract.Rule{ID: "attempt-type-editor-type", Why: "editor type names with prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginEditor, KindType, true},
	{contract.Rule{ID: "attempt-type-editor-enum", Why: "editor enum names with prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginEditor, KindEnum, true},
	{contract.Rule{ID: "attempt-type-editor-tuple", Why: "editor tuple names with prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginEditor, KindTuple, true},
	{contract.Rule{ID: "attempt-type-editor-component", Why: "editor component names with prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginEditor, KindComponent, true},
	// Builtin rows keep prelude=true; Resolve gates it by
	// referencing origin (project modules must import the
	// owning builtin module; builtin/editor modules
	// cross-reference freely).
	{contract.Rule{ID: "attempt-type-builtin-type", Why: "builtin type names with origin-gated prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginBuiltin, KindType, true},
	{contract.Rule{ID: "attempt-type-builtin-enum", Why: "builtin enum names with origin-gated prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginBuiltin, KindEnum, true},
	{contract.Rule{ID: "attempt-type-builtin-tuple", Why: "builtin tuple names with origin-gated prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginBuiltin, KindTuple, true},
	{contract.Rule{ID: "attempt-type-builtin-component", Why: "builtin component names with origin-gated prelude fallback", Source: "nullableDeclaration origin loop"}, ResolveTypeName, OriginBuiltin, KindComponent, true},
	{contract.Rule{ID: "attempt-type-builtin-alias", Why: "builtin alias names with origin-gated prelude fallback", Source: "bind/aliases.go builtin alias prelude"}, ResolveTypeName, OriginBuiltin, KindAlias, true},

	// Enum decl/member resolution.
	// bind/enums.go bindEnum: project-visible, builtin
	// External(...,false); editor tier between them is the
	// declared-value editor-enum path (: positive-ID
	// editor enums carry literals in the.fcc while the
	// snapshot Items stay empty). Bare editor members never
	// bind from decl alone — ResolveEnumItem requires a
	// literal value for editor-origin decls; snapshot values
	// join separately (ResolveEditorEnumItem, tried first by
	// the checker per bindEditorEnum order).
	{contract.Rule{ID: "attempt-enumdecl-project-enum", Why: "project-visible enum decls first", Source: "bind/enums.go bindEnum"}, ResolveEnumDecl, OriginProject, KindEnum, false},
	{contract.Rule{ID: "attempt-enumdecl-editor-enum", Why: "declared-value editor enums only (see ResolveEnumItem)", Source: "bind/enums.go bindEnum"}, ResolveEnumDecl, OriginEditor, KindEnum, true},
	{contract.Rule{ID: "attempt-enumdecl-builtin-enum", Why: "builtin enum: External(...,false)", Source: "bind/enums.go bindEnum"}, ResolveEnumDecl, OriginBuiltin, KindEnum, false},
}

func attemptsFor(purpose ResolvePurpose) []attempt {
	return contract.Filter(attemptMatrix, func(at attempt) bool { return at.purpose == purpose })
}

var (
	namedTypeAttempts = attemptsFor(ResolveTypeName)
	enumDeclAttempts  = attemptsFor(ResolveEnumDecl)
)

// resolveNamedByAttempts returns the first found symbol by
// ordered attempts; ambiguous/found stop the scan.
func (r *Registry) resolveNamedByAttempts(from Module, name string, attempts []attempt) (SymbolID, bool) {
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
