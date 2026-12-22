package compiler

import (
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
	"maps"
	"slices"
	"strings"
)

type declarationOrigin uint8

const (
	projectDeclaration declarationOrigin = iota
	builtinDeclaration
	editorDeclaration
)

type declarationModule struct {
	origin declarationOrigin
	path   string
}

type declarationKey struct{ kind, name string }

type declarationEntry struct {
	module declarationModule
	decl   *syntax.Decl
}

type declarationImport struct {
	module declarationModule
	syntax.Import
}

// The registry indexes immutable source declarations. Numeric mirror IDs and
// graph registrations are joined by the adapters in their own wire domains.
type declarationRegistry struct {
	entries map[declarationKey][]declarationEntry
	imports map[declarationModule][]declarationImport
	members map[*syntax.Decl]map[declarationKey][]*syntax.Member
}

func newDeclarationRegistry(idx *ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot) *declarationRegistry {
	r := &declarationRegistry{
		entries: map[declarationKey][]declarationEntry{},
		imports: map[declarationModule][]declarationImport{},
		members: map[*syntax.Decl]map[declarationKey][]*syntax.Member{},
	}
	add := func(origin declarationOrigin, files map[string]*syntax.FileIndex) {
		for _, path := range slices.Sorted(maps.Keys(files)) {
			file := files[path]
			if file == nil || file.ParseErrs != 0 {
				continue
			}
			module := declarationModule{origin, path}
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
				target := resolveDeclarationImport(idx, bs, editor, module, im.Target)
				r.imports[module] = append(r.imports[module], declarationImport{target, im})
			}
		}
	}
	if idx != nil {
		add(projectDeclaration, idx.Files)
	}
	if bs != nil {
		add(builtinDeclaration, bs.DeclarationFiles)
	}
	if editor != nil {
		add(editorDeclaration, editor.DeclarationFiles)
	}
	return r
}

func resolveDeclarationImport(idx *ProjectIndex, bs *loader.BuiltinSymbol, editor *loader.EditorSnapshot, from declarationModule, target string) declarationModule {
	if from.origin == projectDeclaration && idx != nil {
		if path := manifestImportTarget(from.path, target, idx); path != "" {
			return declarationModule{projectDeclaration, path}
		}
	}
	if target == pathBase(target) {
		if editor != nil && (editor.DeclarationFiles[target] != nil || editor.Files[target] != "") {
			return declarationModule{editorDeclaration, target}
		}
		if bs != nil && bs.Libraries[target] {
			return declarationModule{builtinDeclaration, target}
		}
	}
	return declarationModule{}
}

func qualifiedDeclaration(text string) (qualifier, name string) {
	qualifier, name, ok := strings.Cut(text, ".")
	if !ok {
		return "", text
	}
	return qualifier, name
}

func (r *declarationRegistry) sourceModule(file string) declarationModule {
	for _, origin := range [...]declarationOrigin{projectDeclaration, editorDeclaration, builtinDeclaration} {
		module := declarationModule{origin, file}
		if _, exists := r.imports[module]; exists {
			return module
		}
	}
	return declarationModule{projectDeclaration, file}
}

// importCount retains duplicate import aliases as an ambiguity and respects
// selective imports. Exact module identity includes the declaration origin.
func (r *declarationRegistry) importCount(from, target declarationModule, qualifier, name string) int {
	count := 0
	for _, im := range r.imports[from] {
		if im.module == target && (qualifier == "" || qualifier == im.Alias) && (im.Ident == "" || im.Ident == name) {
			count++
		}
	}
	return count
}

func (r *declarationRegistry) qualifiedImport(from declarationModule, qualifier, name string) declarationModule {
	var target declarationModule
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
		return declarationModule{}
	}
	return target
}

func (r *declarationRegistry) visible(from, target declarationModule, qualifier, name string) bool {
	if qualifier != "" {
		return target.path != "" && r.qualifiedImport(from, qualifier, name) == target
	}
	return from == target || r.importCount(from, target, "", name) != 0
}

func (r *declarationRegistry) external(file string, origin declarationOrigin, kind, qualified string, prelude bool) (*syntax.Decl, bool) {
	qualifier, name := qualifiedDeclaration(qualified)
	from := r.sourceModule(file)
	var imported, fallback *syntax.Decl
	imports, fallbacks := 0, 0
	for _, entry := range r.entries[declarationKey{kind, name}] {
		if entry.module.origin != origin {
			continue
		}
		if r.visible(from, entry.module, qualifier, name) {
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

func (c *graphCtx) declarations() *declarationRegistry {
	if c.idx != nil && c.idx.declarations != nil {
		return c.idx.declarations
	}
	var editor *loader.EditorSnapshot
	if c.alloc != nil {
		editor = c.editor
	}
	return newDeclarationRegistry(c.idx, c.bs, editor)
}
