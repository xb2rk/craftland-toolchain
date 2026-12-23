package bind

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/ir"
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

type typeMemoKey struct {
	t    *ast.TypeExpr
	from string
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

	// typeMemo caches resolveType results per syntax node. The
	// symbol phase walks every TypeExpr and resolveType recurses
	// into children, so without memoization nested generics are
	// resolved repeatedly (walk visits children again). Safe under
	// the parallel lowering phase via typeMemoMu.
	typeMemoMu sync.RWMutex
	typeMemo   map[typeMemoKey]ir.TypeRef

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
		typeMemo:       map[typeMemoKey]ir.TypeRef{},
	}
	if workers <= 0 {
		workers = 4
	}

	// Library and EditorGen ASTs come from the Generation cache:
	// parsed exactly once per compile, shared by every bind. This
	// replaced per-BindProject re-parsing of 48 library files.
	libFiles, libDiags := gen.LibraryASTs(workers)
	for _, d := range libDiags {
		coll.Add(d)
	}
	editorFiles, editorDiags := gen.EditorASTs(workers)
	for _, d := range editorDiags {
		coll.Add(d)
	}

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
	reg.checkDuplicateDeclarations(coll)
	return reg
}

// checkDuplicateDeclarations diagnoses redeclarations that stock
// rejects: two top-level declarations with the same name in one
// file. The one tolerated shape is an identical event declaration
// repeated verbatim (stock's index merges those; see registerProjectSymbols).
func (r *Registry) checkDuplicateDeclarations(coll *diag.Collector) {
	if coll == nil {
		return
	}
	for _, path := range r.order {
		f := r.fileOf(path)
		if f == nil {
			continue
		}
		seen := map[string]*ast.Decl{}
		for _, d := range f.Decls {
			if prev, dup := seen[d.Name]; dup {
				if d.Kind == ast.DeclEvent && prev.Kind == ast.DeclEvent &&
					paramSigKey(prev.Params) == paramSigKey(d.Params) &&
					typeTextOf(prev.Result) == typeTextOf(d.Result) {
					continue
				}
				coll.Errorf("duplicate-declaration", path, d.Span, "%s %s redeclared", d.Kind, d.Name)
				continue
			}
			seen[d.Name] = d
		}
	}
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
