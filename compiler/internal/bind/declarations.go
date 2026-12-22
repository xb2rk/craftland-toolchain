package bind

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// DeclarationOrigin classifies the module a declaration came from.
type DeclarationOrigin uint8

const (
	ProjectDeclaration DeclarationOrigin = iota
	BuiltinDeclaration
	EditorDeclaration
)

// DeclarationModule identifies one indexed module: its origin and path.
type DeclarationModule struct {
	Origin DeclarationOrigin
	Path   string
}

// DeclarationKey indexes one declaration kind/name pair.
type DeclarationKey struct{ Kind, Name string }

type declarationKey = DeclarationKey

type declarationEntry struct {
	module DeclarationModule
	decl   *syntax.Decl
}

type declarationImport struct {
	module DeclarationModule
	syntax.Import
}

// DeclarationRegistry indexes immutable source declarations. Numeric
// mirror IDs and graph registrations are joined by the adapters in
// their own wire domains.
type DeclarationRegistry struct {
	entries map[declarationKey][]declarationEntry
	imports map[DeclarationModule][]declarationImport
	members map[*syntax.Decl]map[declarationKey][]*syntax.Member
}

// NewDeclarationRegistry builds the registry for a project index plus
// the builtin and editor declaration files.
func NewDeclarationRegistry(idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot) *DeclarationRegistry {
	r := &DeclarationRegistry{
		entries: map[declarationKey][]declarationEntry{},
		imports: map[DeclarationModule][]declarationImport{},
		members: map[*syntax.Decl]map[declarationKey][]*syntax.Member{},
	}
	add := func(origin DeclarationOrigin, files map[string]*syntax.FileIndex) {
		for _, path := range slices.Sorted(maps.Keys(files)) {
			file := files[path]
			if file == nil || file.ParseErrs != 0 {
				continue
			}
			module := DeclarationModule{origin, path}
			r.imports[module] = nil
			for i := range file.Decls {
				d := &file.Decls[i]
				key := declarationKey{d.Kind, d.Name}
				r.entries[key] = append(r.entries[key], declarationEntry{module, d})
				if len(d.Members) != 0 {
					members := map[declarationKey][]*syntax.Member{}
					for j := range d.Members {
						m := &d.Members[j]
						key := declarationKey{m.Kind, m.Name}
						members[key] = append(members[key], m)
					}
					r.members[d] = members
				}
			}
			for _, im := range file.Imports {
				target := ResolveDeclarationImport(idx, bs, editor, module, im.Target)
				r.imports[module] = append(r.imports[module], declarationImport{target, im})
			}
		}
	}
	if idx != nil {
		add(ProjectDeclaration, idx.Files)
	}
	if bs != nil {
		add(BuiltinDeclaration, bs.DeclarationFiles)
	}
	if editor != nil {
		add(EditorDeclaration, editor.DeclarationFiles)
	}
	return r
}

// ResolveDeclarationImport resolves an import target from a module to
// its indexed module identity (project paths first, then unique
// library basenames in editor/builtin files).
func ResolveDeclarationImport(idx *syntax.ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, from DeclarationModule, target string) DeclarationModule {
	if from.Origin == ProjectDeclaration && idx != nil {
		if path := ManifestImportTarget(from.Path, target, idx); path != "" {
			return DeclarationModule{ProjectDeclaration, path}
		}
	}
	if target == pathBase(target) {
		if editor != nil && (editor.DeclarationFiles[target] != nil || editor.Files[target] != "") {
			return DeclarationModule{EditorDeclaration, target}
		}
		if bs != nil && bs.Libraries[target] {
			return DeclarationModule{BuiltinDeclaration, target}
		}
	}
	return DeclarationModule{}
}

// ManifestImportTarget resolves an import target from file to a
// project file path, or "" when it does not resolve locally.
func ManifestImportTarget(file, target string, idx *syntax.ProjectIndex) string {
	name := localImportPath(file, target)
	if idx.Files[name] != nil {
		return name
	}
	return ""
}

func localImportPath(file, target string) string {
	local := strings.TrimPrefix(target, "./Assets/")
	if filepath.IsAbs(target) {
		return ""
	}
	if local == target {
		local = filepath.Join(filepath.Dir(file), target)
	}
	name := filepath.ToSlash(filepath.Clean(local))
	if !filepath.IsLocal(name) || name == "." {
		return ""
	}
	return name
}

func pathBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}

// QualifiedDeclaration splits a dotted declaration name into qualifier
// and bare name.
func QualifiedDeclaration(text string) (qualifier, name string) {
	qualifier, name, ok := strings.Cut(text, ".")
	if !ok {
		return "", text
	}
	return qualifier, name
}

func (r *DeclarationRegistry) sourceModule(file string) DeclarationModule {
	for _, origin := range [...]DeclarationOrigin{ProjectDeclaration, EditorDeclaration, BuiltinDeclaration} {
		module := DeclarationModule{origin, file}
		if _, exists := r.imports[module]; exists {
			return module
		}
	}
	return DeclarationModule{ProjectDeclaration, file}
}

// SourceModule returns the module identity of a file path.
func (r *DeclarationRegistry) SourceModule(file string) DeclarationModule {
	return r.sourceModule(file)
}

func (r *DeclarationRegistry) importCount(from, target DeclarationModule, qualifier, name string) int {
	count := 0
	for _, im := range r.imports[from] {
		if im.module == target && (qualifier == "" || qualifier == im.Alias) && (im.Ident == "" || im.Ident == name) {
			count++
		}
	}
	return count
}

func (r *DeclarationRegistry) qualifiedImport(from DeclarationModule, qualifier, name string) DeclarationModule {
	var target DeclarationModule
	count := 0
	for _, im := range r.imports[from] {
		if im.Alias == qualifier {
			count++
			if im.Ident == "" || im.Ident == name {
				target = im.module
			}
		}
	}
	if count != 1 {
		return DeclarationModule{}
	}
	return target
}

// QualifiedImport returns the module bound to qualifier for name, or
// the zero module when the alias is missing or ambiguous.
func (r *DeclarationRegistry) QualifiedImport(from DeclarationModule, qualifier, name string) DeclarationModule {
	return r.qualifiedImport(from, qualifier, name)
}

// Visible reports whether target is visible from from for name.
func (r *DeclarationRegistry) Visible(from, target DeclarationModule, qualifier, name string) bool {
	if qualifier != "" {
		return target.Path != "" && r.qualifiedImport(from, qualifier, name) == target
	}
	return from == target || r.importCount(from, target, "", name) != 0
}

// External finds the unique declaration of kind/name in origin visible
// from file (with the prelude fallback when allowed).
func (r *DeclarationRegistry) External(file string, origin DeclarationOrigin, kind, qualified string, prelude bool) (*syntax.Decl, bool) {
	qualifier, name := QualifiedDeclaration(qualified)
	from := r.sourceModule(file)
	var imported, fallback *syntax.Decl
	imports, fallbacks := 0, 0
	for _, entry := range r.entries[declarationKey{kind, name}] {
		if entry.module.Origin != origin {
			continue
		}
		if r.Visible(from, entry.module, qualifier, name) {
			imported, imports = entry.decl, imports+1
		} else if prelude && qualifier == "" {
			fallback, fallbacks = entry.decl, fallbacks+1
		}
	}
	if imports != 0 {
		return imported, imports == 1
	}
	return fallback, fallbacks == 1
}

// MembersOf returns the indexed members of d by kind/name.
func (r *DeclarationRegistry) MembersOf(d *syntax.Decl) map[declarationKey][]*syntax.Member {
	return r.members[d]
}

// ProjectImportModules returns the resolved imports of a project
// file (pipeline manifest use: proof of import reachability).
func (r *DeclarationRegistry) ProjectImportModules(file string) []ResolvedImport {
	var out []ResolvedImport
	for _, im := range r.imports[DeclarationModule{ProjectDeclaration, file}] {
		out = append(out, ResolvedImport{Module: im.module, Import: im.Import})
	}
	return out
}

// ProjectImports returns the resolved imports of a module.
func (r *DeclarationRegistry) ProjectImports(m DeclarationModule) []ResolvedImport {
	return r.ProjectImportModules(m.Path)
}

// EntriesFor returns the indexed entries for a kind/name pair.
func (r *DeclarationRegistry) EntriesFor(kind, name string) []Entry {
	var out []Entry
	for _, e := range r.entries[declarationKey{kind, name}] {
		out = append(out, Entry{Module: e.module, Decl: e.decl})
	}
	return out
}

// Entry is one indexed declaration with its module identity.
type Entry struct {
	Module DeclarationModule
	Decl   *syntax.Decl
}

// ResolvedImport is one import with its resolved module identity.
type ResolvedImport struct {
	Module DeclarationModule
	Import syntax.Import
}
