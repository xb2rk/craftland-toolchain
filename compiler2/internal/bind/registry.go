package bind

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/parser"
	"craftland/compiler2/internal/resolve"
	"craftland/compiler2/internal/toolchain"
)

// Origin classifies where a declaration came from. Lookup scope
// rules differ per origin (see lookupTypeDecl), mirroring stock:
// project declarations are import-scoped, EditorGen declarations
// are ambient, and builtin types are visible unqualified only from
// the StdLibrary base scope.
type Origin int

const (
	OriginProject Origin = iota
	OriginLibrary
	OriginEditor
)

func (o Origin) String() string {
	switch o {
	case OriginProject:
		return "project"
	case OriginLibrary:
		return "library"
	case OriginEditor:
		return "editor"
	}
	return "unknown"
}

// declInfo is one declaration with its provenance.
type declInfo struct {
	decl   *ast.Decl
	file   string
	origin Origin
}

// Registry is the merged declaration universe for one compile:
// project files, toolchain library files (parsed from the pinned
// Generation's raw bytes) and EditorGen library files, all indexed
// together so ordinary import resolution finds builtin/editor
// declarations exactly like project ones.
type Registry struct {
	gen            *toolchain.Generation
	idx            *resolve.Index
	projectPaths   map[string]bool
	libraryPaths   map[string]bool
	editorPaths    map[string]bool
	libraryFiles   map[string]*ast.File // by basename path
	editorFiles    map[string]*ast.File
	stdLibBasename string

	alloc       *alloc.Allocator
	eventBySite map[string]uint64 // "file\x00name" -> event ID
	eventByName map[string]uint64 // bare name -> first event ID

	// Precomputed lookup caches (built once in buildRegistry).
	// Without these, scope fallbacks degenerate into per-name scans
	// over every file/enum, which measured ~20x slower on fish-it.
	order             []string                        // canonical file order
	projectDeclByName map[string]*declInfo            // first type decl per name across project files
	editorEnumMap     map[string]toolchain.EditorEnum // unambiguous symbol-only enums by name
	editorEventByName map[string]uint64               // first event ID by bare name (sorted sites)
	enumCarrierCache  map[string]string               // decl site -> carrier ("" = mixed/unknown)
	carrierMu         sync.Mutex
}

// buildRegistry parses library + editor sources (in parallel,
// deterministic merge by sorted path) and builds the combined index.
// Parse diagnostics go to coll (file-attributed by the parser).
func buildRegistry(gen *toolchain.Generation, projectFiles []*ast.File, workers int, coll *diag.Collector) *Registry {
	reg := &Registry{
		gen:            gen,
		projectPaths:   map[string]bool{},
		libraryPaths:   map[string]bool{},
		editorPaths:    map[string]bool{},
		libraryFiles:   map[string]*ast.File{},
		editorFiles:    map[string]*ast.File{},
		stdLibBasename: "StdLibrary.fcc",
	}
	if workers <= 0 {
		workers = 4
	}

	// Parse toolchain libraries from Generation raw bytes.
	libFiles := parseParallel(gen.LibrarySourceViews(), workers, coll)

	// Parse EditorGen .fcc sources from the Manager-backed snapshot.
	var editorItems []srcItemView
	if gen.Editor != nil {
		for path, f := range gen.Editor.Sources {
			if strings.EqualFold(pathExt(path), ".fcc") {
				editorItems = append(editorItems, srcItemView{path: path, text: string(f.Bytes)})
			}
		}
	}
	sort.Slice(editorItems, func(i, j int) bool { return editorItems[i].path < editorItems[j].path })
	editorFiles := parseParallelItems(editorItems, workers, coll)

	all := make([]*ast.File, 0, len(projectFiles)+len(libFiles)+len(editorFiles))
	for _, f := range projectFiles {
		reg.projectPaths[f.Path] = true
		all = append(all, f)
	}
	for _, f := range libFiles {
		reg.libraryPaths[f.Path] = true
		reg.libraryFiles[f.Path] = f
		all = append(all, f)
	}
	for _, f := range editorFiles {
		reg.editorPaths[f.Path] = true
		reg.editorFiles[f.Path] = f
		all = append(all, f)
	}
	reg.idx = resolve.Build(all)
	reg.buildCaches()
	return reg
}

// buildCaches precomputes every scan-heavy lookup registry-side so
// resolution is map lookups thereafter. Built in canonical order so
// "first" always means the deterministic first.
func (r *Registry) buildCaches() {
	files := r.idx.Files()
	r.order = make([]string, len(files))
	for i, f := range files {
		r.order[i] = f.Path
	}
	r.projectDeclByName = map[string]*declInfo{}
	for _, path := range r.order {
		if !r.projectPaths[path] {
			continue
		}
		f := r.fileOf(path)
		for _, d := range f.Decls {
			switch d.Kind {
			case ast.DeclDefine, ast.DeclAlias, ast.DeclEnum, ast.DeclComponent, ast.DeclTuple, ast.DeclGraph:
			default:
				continue
			}
			if _, exists := r.projectDeclByName[d.Name]; !exists {
				r.projectDeclByName[d.Name] = &declInfo{decl: d, file: path, origin: OriginProject}
			}
		}
	}
	r.editorEnumMap = map[string]toolchain.EditorEnum{}
	ambiguousEnum := map[string]bool{}
	var editorEnums map[toolchain.Site]toolchain.EditorEnum
	var editorEvents map[toolchain.Site]toolchain.EditorEvent
	if r.gen.Editor != nil {
		editorEnums = r.gen.Editor.Enums
		editorEvents = r.gen.Editor.Events
	}
	for _, site := range sortedSites(editorEnums) {
		en := r.gen.Editor.Enums[site]
		if _, exists := r.editorEnumMap[site.Name]; exists {
			ambiguousEnum[site.Name] = true
			delete(r.editorEnumMap, site.Name)
			continue
		}
		if ambiguousEnum[site.Name] {
			continue
		}
		r.editorEnumMap[site.Name] = en
	}
	r.editorEventByName = map[string]uint64{}
	for _, site := range sortedSites(editorEvents) {
		if _, exists := r.editorEventByName[site.Name]; !exists {
			r.editorEventByName[site.Name] = editorEvents[site].ID
		}
	}
	r.enumCarrierCache = map[string]string{}
}

func pathExt(p string) string {
	if i := strings.LastIndex(p, "."); i >= 0 {
		return p[i:]
	}
	return ""
}

// parseParallel parses raw library sources with a worker pool into
// indexed slots, then returns files in sorted-path order. Parse
// diagnostics are merged into coll (order irrelevant — the
// collector sorts).
func parseParallel(items []toolchain.LibrarySourceView, workers int, coll *diag.Collector) []*ast.File {
	files := make([]*ast.File, len(items))
	run := func(i int) {
		f, ds := parser.Parse(items[i].Path, items[i].Text)
		files[i] = f
		for _, d := range ds {
			coll.Add(d)
		}
	}
	parallelIndexed(workers, len(items), run)
	// Drop nils (cannot happen: Parse always returns a File).
	out := files[:0]
	for _, f := range files {
		if f != nil {
			out = append(out, f)
		}
	}
	return out
}

type srcItemView struct{ path, text string }

func parseParallelItems(items []srcItemView, workers int, coll *diag.Collector) []*ast.File {
	views := make([]toolchain.LibrarySourceView, len(items))
	for i, it := range items {
		views[i] = toolchain.LibrarySourceView{Path: it.path, Text: it.text}
	}
	return parseParallel(views, workers, coll)
}

func parallelIndexed(workers, n int, fn func(i int)) {
	if n == 0 {
		return
	}
	if workers > n {
		workers = n
	}
	if workers <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	var next atomic.Int64
	done := make(chan struct{}, workers)
	for w := 0; w < workers; w++ {
		go func() {
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					break
				}
				fn(i)
			}
			done <- struct{}{}
		}()
	}
	for w := 0; w < workers; w++ {
		<-done
	}
}

// originOf classifies a combined-index path.
func (r *Registry) originOf(path string) Origin {
	switch {
	case r.projectPaths[path]:
		return OriginProject
	case r.libraryPaths[path]:
		return OriginLibrary
	case r.editorPaths[path]:
		return OriginEditor
	}
	return OriginProject
}

// declAt returns declaration info for (file, name) in the combined index.
func (r *Registry) declAt(file, name string) *declInfo {
	d, ok := r.idx.Decl(resolve.Site{File: file, Name: name})
	if !ok {
		return nil
	}
	return &declInfo{decl: d, file: file, origin: r.originOf(file)}
}

// fileOf returns the AST file for a combined-index path.
func (r *Registry) fileOf(path string) *ast.File {
	f, _ := r.idx.FileByPath(path)
	return f
}

// importsOf returns resolved imports for a file.
func (r *Registry) importsOf(file string) []resolve.ResolvedImport {
	return r.idx.ImportsOf(file)
}

// lookupTypeDecl finds an unqualified type declaration visible from
// fromFile, in stock scope order: same file, whole-file imports in
// order, EditorGen (ambient), then StdLibrary (base scope).
func (r *Registry) lookupTypeDecl(name, fromFile string) *declInfo {
	if d := r.declAt(fromFile, name); d != nil {
		return d
	}
	for _, imp := range r.importsOf(fromFile) {
		if imp.Member != "" {
			continue // selective imports expose only their member as a value/graph, not ambient types
		}
		if imp.Resolved == "" {
			continue
		}
		if d := r.declAt(imp.Resolved, name); d != nil {
			return d
		}
	}
	// Project declarations are ambient across project files: stock
	// resolves a tuple/component declared in another project .fcc
	// even without a direct import (observed on real projects where
	// a header is reached transitively). Import-scoped hits above
	// still win; this is only the fallback.
	if d, ok := r.projectDeclByName[name]; ok {
		return d
	}
	// EditorGen declarations are ambient (stock generated code is
	// visible project-wide without qualification).
	for _, path := range sortedFilePaths(r.editorFiles) {
		if d := r.declAt(path, name); d != nil {
			return d
		}
	}
	// StdLibrary base scope.
	if d := r.declAt(r.stdLibBasename, name); d != nil {
		return d
	}
	return nil
}

// lookupQualified finds `Alias.Name` where Alias is an import alias
// visible from fromFile. The remainder after the alias may itself
// be dotted (enum member access handled by callers).
func (r *Registry) lookupQualified(alias, rest, fromFile string) *declInfo {
	for _, imp := range r.importsOf(fromFile) {
		if imp.Alias != alias {
			continue
		}
		if imp.Member != "" && rest != imp.Member && !strings.HasPrefix(rest, imp.Member+".") {
			return nil
		}
		if imp.Resolved == "" {
			return nil
		}
		name := rest
		if imp.Member != "" && strings.HasPrefix(rest, imp.Member+".") {
			name = rest[len(imp.Member)+1:]
		}
		if d := r.declAt(imp.Resolved, name); d != nil {
			return d
		}
		// Dotted remainder (Enum.Member): return the enum decl;
		// callers split members themselves.
		if i := strings.Index(name, "."); i >= 0 {
			return r.declAt(imp.Resolved, name[:i])
		}
		return nil
	}
	return nil
}

func sortedFilePaths(m map[string]*ast.File) []string {
	paths := make([]string, 0, len(m))
	for p := range m {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}
