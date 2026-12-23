// Package resolve builds the declaration index over parsed files:
// which declaration lives where, how imports resolve, and how names
// intern. It is the only stage allowed to merge files; everything
// downstream asks the Index instead of scanning ASTs itself.
//
// Resolution model (stock-shaped, intentionally small at this stage):
//   - Every top-level declaration is keyed by Site{File, Name}.
//   - Imports resolve relative paths against the importing file,
//     with a case-insensitive fallback for Windows filesystems (a
//     case-variant spelling still denotes the same physical file).
//   - Unqualified lookup searches the importing file first, then its
//     imports in declaration order. Ambiguity is reported as data
//     (multiple candidates), never silently resolved here — picking
//     winners is the binder's job, with type information in hand.
package resolve

import (
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"craftland/compiler2/internal/ast"
)

// Site identifies one declaration by (file, name).
type Site struct {
	File string
	Name string
}

// ResolvedImport is one import with its target file resolved against
// the index. Resolved is "" when the target is not among the indexed
// files (e.g. a toolchain library parsed separately by the caller).
type ResolvedImport struct {
	From     string // importing file
	Alias    string
	Member   string // selective member, "" for whole-file imports
	Target   string // raw import target as written
	Resolved string // canonical indexed path, "" if external
}

// Interner assigns stable small IDs to names. It is safe for
// concurrent use so driver-level parallel parsing can intern during
// resolution without extra synchronization at call sites.
type Interner struct {
	mu    sync.Mutex
	ids   map[string]uint32
	names []string
}

// NewInterner returns an empty interner.
func NewInterner() *Interner {
	return &Interner{ids: map[string]uint32{}}
}

// ID returns the stable ID for name, allocating on first use.
func (n *Interner) ID(name string) uint32 {
	n.mu.Lock()
	defer n.mu.Unlock()
	if id, ok := n.ids[name]; ok {
		return id
	}
	id := uint32(len(n.names))
	n.ids[name] = id
	n.names = append(n.names, name)
	return id
}

// Name returns the string for an interned ID ("" if out of range).
func (n *Interner) Name(id uint32) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if int(id) < len(n.names) {
		return n.names[id]
	}
	return ""
}

// Len returns how many names have been interned.
func (n *Interner) Len() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.names)
}

// Index is the merged declaration index over a set of files.
type Index struct {
	files    map[string]*ast.File
	order    []string
	decls    map[Site]*ast.Decl
	byName   map[string][]Site
	imports  map[string][]ResolvedImport
	folded   map[string]string // lower(path) -> canonical path (unique only)
	interner *Interner
}

// Build indexes files (any order; canonical order is sorted by path).
func Build(files []*ast.File) *Index {
	idx := &Index{
		files:    make(map[string]*ast.File, len(files)),
		decls:    map[Site]*ast.Decl{},
		byName:   map[string][]Site{},
		imports:  map[string][]ResolvedImport{},
		folded:   map[string]string{},
		interner: NewInterner(),
	}
	sorted := append([]*ast.File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	for _, f := range sorted {
		if f == nil {
			continue
		}
		if _, dup := idx.files[f.Path]; dup {
			continue
		}
		idx.files[f.Path] = f
		idx.order = append(idx.order, f.Path)
		for _, d := range f.Decls {
			site := Site{File: f.Path, Name: d.Name}
			if _, exists := idx.decls[site]; exists {
				continue // first declaration wins; binder diagnoses dups
			}
			idx.decls[site] = d
			idx.byName[d.Name] = append(idx.byName[d.Name], site)
			idx.interner.ID(d.Name)
		}
	}
	// Case-folded path map for Windows spellings (unique folds only).
	for _, p := range idx.order {
		lower := strings.ToLower(p)
		if prev, exists := idx.folded[lower]; exists && prev != p {
			delete(idx.folded, lower)
		} else {
			idx.folded[lower] = p
		}
	}
	// Resolve imports now that the file set is known.
	for _, p := range idx.order {
		f := idx.files[p]
		for _, imp := range f.Imports {
			resolved := idx.ResolveImportPath(p, imp.Target)
			idx.imports[p] = append(idx.imports[p], ResolvedImport{
				From: p, Alias: imp.Alias, Member: imp.Member, Target: imp.Target, Resolved: resolved,
			})
		}
	}
	return idx
}

// Interner exposes the name interner built during indexing.
func (i *Index) Interner() *Interner { return i.interner }

// Files returns indexed files in canonical (sorted path) order.
func (i *Index) Files() []*ast.File {
	out := make([]*ast.File, 0, len(i.order))
	for _, p := range i.order {
		out = append(out, i.files[p])
	}
	return out
}

// FileByPath returns one indexed file.
func (i *Index) FileByPath(path string) (*ast.File, bool) {
	if i == nil {
		return nil, false
	}
	f, ok := i.files[path]
	return f, ok
}

// Decl returns the declaration at a site.
func (i *Index) Decl(site Site) (*ast.Decl, bool) {
	if i == nil {
		return nil, false
	}
	d, ok := i.decls[site]
	return d, ok
}

// Sites returns every declaration site in canonical order.
func (i *Index) Sites() []Site {
	out := make([]Site, 0, len(i.decls))
	for _, p := range i.order {
		f := i.files[p]
		for _, d := range f.Decls {
			site := Site{File: p, Name: d.Name}
			if _, ok := i.decls[site]; ok {
				out = append(out, site)
			}
		}
	}
	return out
}

// Lookup finds declarations named `name` visible from `fromFile`:
// same-file declarations first, then imported files in import
// order. It returns all candidates (possibly several on ambiguity)
// in deterministic order; the caller decides.
func (i *Index) Lookup(name, fromFile string) []*ast.Decl {
	if i == nil {
		return nil
	}
	seen := map[Site]bool{}
	var out []*ast.Decl
	add := func(site Site) {
		if seen[site] {
			return
		}
		seen[site] = true
		if d, ok := i.decls[site]; ok {
			out = append(out, d)
		}
	}
	for _, site := range i.byName[name] {
		if site.File == fromFile {
			add(site)
		}
	}
	for _, imp := range i.imports[fromFile] {
		if imp.Resolved == "" {
			continue
		}
		if site, ok := i.decls[Site{File: imp.Resolved, Name: name}]; ok {
			_ = site
			add(Site{File: imp.Resolved, Name: name})
		}
	}
	return out
}

// LookupQualified resolves `Alias.Name` from fromFile through imports.
func (i *Index) LookupQualified(alias, name, fromFile string) (*ast.Decl, bool) {
	if i == nil {
		return nil, false
	}
	for _, imp := range i.imports[fromFile] {
		if imp.Alias != alias {
			continue
		}
		if imp.Resolved == "" {
			return nil, false
		}
		// Selective imports expose exactly their member under the
		// alias; whole-file imports expose every declaration.
		if imp.Member != "" && imp.Member != name {
			return nil, false
		}
		d, ok := i.decls[Site{File: imp.Resolved, Name: name}]
		return d, ok
	}
	return nil, false
}

// ImportsOf returns resolved imports for one file, in source order.
func (i *Index) ImportsOf(file string) []ResolvedImport {
	if i == nil {
		return nil
	}
	return append([]ResolvedImport(nil), i.imports[file]...)
}

// ResolveImportPath resolves a raw import target from an importing
// file to a canonical indexed path, or "" when external. Relative
// targets ("./x.fcc", "sub/x.fcc") join the importer's directory;
// bare targets name files at the root. A case-insensitive match is
// accepted when it is unique (Windows filesystem reality).
func (i *Index) ResolveImportPath(fromFile, target string) string {
	target = filepath.ToSlash(target)
	var joined string
	if strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") {
		joined = path.Join(path.Dir(fromFile), target)
	} else {
		joined = path.Clean(target)
	}
	if _, ok := i.files[joined]; ok {
		return joined
	}
	if canonical, ok := i.folded[strings.ToLower(joined)]; ok {
		return canonical
	}
	return ""
}
