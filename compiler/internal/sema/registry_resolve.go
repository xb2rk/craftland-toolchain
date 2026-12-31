package sema

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// LookupStatus classifies a Resolve outcome.
type LookupStatus uint8

const (
	LookupNotFound LookupStatus = iota
	LookupFound
	LookupAmbiguous
)

func (s LookupStatus) String() string {
	switch s {
	case LookupFound:
		return "found"
	case LookupAmbiguous:
		return "ambiguous"
	}
	return "not_found"
}

// LookupResult is the outcome of Resolve. Symbol is set only on
// Found; Candidates carries every competing symbol on Ambiguous
// (in index order) so diagnostics can name them all.
type LookupResult struct {
	Status     LookupStatus
	Symbol     Symbol
	Candidates []Symbol
}

// SourceModule returns the module identity of a file path,
// preferring Project, then Editor, then Builtin when the same
// path exists in several origins. Unknown paths fall back to a
// Project module with that path.
func (r *Registry) SourceModule(p string) Module {
	for _, origin := range [3]Origin{OriginProject, OriginEditor, OriginBuiltin} {
		if m := (Module{Origin: origin, Path: p}); r.modules[m] {
			return m
		}
	}
	return Module{Origin: OriginProject, Path: p}
}

// ImportsOf returns the resolved imports of m in source order.
func (r *Registry) ImportsOf(m Module) []ResolvedImport {
	src := r.imports[m]
	out := make([]ResolvedImport, 0, len(src))
	for _, im := range src {
		out = append(out, ResolvedImport{Module: im.module, Import: im.decl})
	}
	return out
}

// Entries returns every indexed top-level declaration of
// kind/name across origins, in index order.
func (r *Registry) Entries(kind Kind, name string) []Entry {
	var out []Entry
	for _, idx := range r.entries[declKey{kind, name}] {
		s := r.symbols[idx]
		out = append(out, Entry{Module: s.ID.Module, Symbol: s})
	}
	return out
}

// Symbols returns every indexed symbol (top-level and member)
// in index order. The slice is a copy; symbols are values.
func (r *Registry) Symbols() []Symbol {
	out := make([]Symbol, len(r.symbols))
	copy(out, r.symbols)
	return out
}

// MembersOf returns the direct member symbols of owner in
// source order (graph fields/functions/listeners, tuple and
// component fields, declare-graph members). The returned
// slice is registry-owned and read-only for callers (built
// once at Build; hand-assembled registries fall back to a
// fresh copy per call).
func (r *Registry) MembersOf(owner SymbolID) []Symbol {
	if r.memberSymbols != nil {
		return r.memberSymbols[owner]
	}
	var out []Symbol
	for _, idx := range r.members[owner] {
		out = append(out, r.symbols[idx])
	}
	return out
}

func (r *Registry) importCount(from, target Module, qualifier, name string) int {
	n := 0
	for _, im := range r.imports[from] {
		if im.module == target && (qualifier == "" || qualifier == im.decl.Alias) && (im.decl.Name == "" || im.decl.Name == name) {
			n++
		}
	}
	return n
}

// QualifiedImport returns the module bound to qualifier for
// name, or the zero Module when the alias is missing or
// duplicated. The alias count includes imports whose Ident does
// not match name: a duplicated alias is
// ambiguous even if only one of them could provide the name.
func (r *Registry) QualifiedImport(from Module, qualifier, name string) Module {
	var target Module
	count := 0
	for _, im := range r.imports[from] {
		if im.decl.Alias == qualifier {
			count++
			if im.decl.Name == "" || im.decl.Name == name {
				target = im.module
			}
		}
	}
	if count != 1 {
		return Module{}
	}
	return target
}

// Visible reports whether target is visible from from for name:
// through the unique qualified alias when qualifier is set,
// otherwise same-module or any import of target whose part
// name (Ident) is empty or equals name.
func (r *Registry) Visible(from, target Module, qualifier, name string) bool {
	if qualifier != "" {
		return target.Path != "" && r.QualifiedImport(from, qualifier, name) == target
	}
	return from == target || r.importCount(from, target, "", name) != 0
}

// preludeCtx is the input to the prelude-eligibility table:
// which tier the name lives in, which tier the lookup comes
// from, and the declaration kind being resolved.
type preludeCtx struct {
	Origin     Origin
	FromOrigin Origin
	Kind       Kind
}

// preludeRows decides whether the unqualified prelude
// fallback may rescue a name whose owning module was not
// imported. Ordered: the first deciding row wins. Deny is
// represented by a row deciding false; the final row allows.
var preludeRows = []contract.Row[preludeCtx, bool]{
	{
		Rule: contract.Rule{
			ID:     "prelude-deny-builtin-enum-from-project",
			Why:    "builtin enum decls looked up from project modules require importing the owning module; bare EmoteType without importing Collection.fcc is TypeUndefined in stock",
			Source: "stock probes 2026-12-31 (batch 1): builtin ENUM from project denies, while builtin types/components/defines and all editor-tier names keep the prelude (bare LevelObject/WeaponSkinID accept) and intra-builtin/editor lookups cross-reference freely",
		},
		Try: func(c preludeCtx) (bool, bool) {
			if c.Origin == OriginBuiltin && c.FromOrigin == OriginProject && c.Kind == KindEnum {
				return false, true
			}
			return false, false
		},
	},
	{
		Rule: contract.Rule{
			ID:     "prelude-allow",
			Why:    "every other unqualified lookup with the prelude enabled may fall back to a unique same-tier declaration",
			Source: "External prelude rule (bind/source_types.go); batch 1 visibility matrix",
		},
		Try: func(c preludeCtx) (bool, bool) {
			return true, true
		},
	},
}

// PreludeEligible reports whether an unimported unique decl
// of kind in origin may resolve from a module of fromOrigin
// under the prelude fallback.
func (r *Registry) PreludeEligible(fromOrigin, origin Origin, kind Kind) bool {
	ok, _, decided := contract.RunOrdered(preludeCtx{Origin: origin, FromOrigin: fromOrigin, Kind: kind}, preludeRows)
	return decided && ok
}

// Resolve finds the declaration of kind for a possibly qualified
// name ("Alias.Name" or "Name") in origin, as visible from the
// from module. When nothing visible exists and prelude is set
// with an unqualified name, a unique same-kind declaration in
// origin is the fallback when the prelude table allows it
// (External prelude rule; callers choose per origin/kind —
// the registry keeps no name table). More than one candidate
// in either tier is Ambiguous.
func (r *Registry) Resolve(from Module, origin Origin, kind Kind, qualified string, prelude bool) LookupResult {
	qualifier, name := splitQualified(qualified)
	var imported, fallback []Symbol
	for _, idx := range r.entries[declKey{kind, name}] {
		s := r.symbols[idx]
		if s.ID.Module.Origin != origin {
			continue
		}
		switch {
		case r.Visible(from, s.ID.Module, qualifier, name):
			imported = append(imported, s)
		case prelude && qualifier == "" && r.PreludeEligible(from.Origin, origin, kind):
			fallback = append(fallback, s)
		}
	}
	switch {
	case len(imported) == 1:
		return LookupResult{Status: LookupFound, Symbol: imported[0]}
	case len(imported) > 1:
		return LookupResult{Status: LookupAmbiguous, Candidates: imported}
	case len(fallback) == 1:
		return LookupResult{Status: LookupFound, Symbol: fallback[0]}
	case len(fallback) > 1:
		return LookupResult{Status: LookupAmbiguous, Candidates: fallback}
	}
	return LookupResult{Status: LookupNotFound}
}

func splitQualified(text string) (qualifier, name string) {
	q, n, ok := strings.Cut(text, ".")
	if !ok {
		return "", text
	}
	return q, n
}

// resolveImport maps one import declaration to its indexed
// module. Project files resolve local paths first (relative to
// the importing file, "./Assets/" stripped); a bare filename
// then resolves Editor before Builtin. Anything else is the
// zero Module (unresolved).
func (r *Registry) resolveImport(from Module, im *ast.ImportDecl) Module {
	target := unquoteImportPath(im.Path)
	if from.Origin == OriginProject {
		if p := localImportPath(from.Path, target); p != "" {
			if m := (Module{Origin: OriginProject, Path: p}); r.modules[m] {
				return m
			}
		}
	}
	if target == pathBase(target) {
		if m := (Module{Origin: OriginEditor, Path: target}); r.modules[m] {
			return m
		}
		if m := (Module{Origin: OriginBuiltin, Path: target}); r.modules[m] {
			return m
		}
	}
	return Module{}
}

func unquoteImportPath(raw string) string {
	if s, err := strconv.Unquote(raw); err == nil {
		return s
	}
	return strings.Trim(raw, `"`)
}

// localImportPath resolves a project-local import target
// against the importing file: a leading
// "./Assets/" is stripped and taken as project-root relative,
// absolute targets never resolve, and the cleaned result must
// stay inside the project (no ".." escape).
func localImportPath(file, target string) string {
	local := strings.TrimPrefix(target, "./Assets/")
	if filepath.IsAbs(target) {
		return ""
	}
	if local == target {
		local = path.Join(path.Dir(file), target)
	}
	name := path.Clean(local)
	if name == "." || name == ".." || strings.HasPrefix(name, "../") || path.IsAbs(name) {
		return ""
	}
	return name
}

func pathBase(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
