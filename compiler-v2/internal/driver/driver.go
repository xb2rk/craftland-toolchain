package driver

import (
	"fmt"
	"path/filepath"
	"strings"
	"encoding/json"
	"runtime"
	"sort"
	"sync"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/cache"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/lowering"
	"craftland/compiler-v2/internal/sema"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
	"craftland/compiler-v2/internal/validate"
)

// Options configures one compilation session.
// It is a data value (not flags/env) so the driver stays deterministic and
// testable; CLI/env parsing lives at the edge (cmd/).
type Options struct {
	// Workers controls parallelism. <=0 means runtime.NumCPU().
	Workers int

	// Schema selects the OB56 wire schema. Nil means stock OB56 schema.
	Schema compwire.Schema
	// SchemaVersion is part of the cache key. Empty defaults to "stock-ob56-v1".
	SchemaVersion string

	// Cache enables content-addressed L1/L2 caching when non-nil.
	Cache *cache.Memory

	// ID allocation (stock-compat). Nil = deterministic hash (DEBT-M4B-010).
	IDAlloc *ob56.IDAlloc
}

// Artifact is one emitted output.
type Artifact struct {
	Name  string
	Bytes []byte
}

// Result is the observable outcome of a session.
// Keeping it structured (not just files on disk) lets tests assert on the
// result without scraping the filesystem.
type Result struct {
	Artifacts   []Artifact
	Diagnostics diag.Diagnostics
}

// Session orchestrates a single compilation:
// load(snapshot) -> parse -> sema -> lower -> emit -> verify.
//
// Why a session object: it owns the shared immutable snapshots (sources, model,
// cache handles) so we read once and reuse, and it gives one place to enforce
// determinism and stage ordering.
type Session struct {
	Files   *source.FileSet
	Options Options
	idAlloc *ob56.IDAlloc
}

// New builds a session with an empty source set.
func New(opts Options) *Session {
	if opts.Workers <= 0 {
		opts.Workers = runtime.NumCPU()
	}
	if opts.Schema == nil {
		opts.Schema = compwire.StockOB56Schema()
	}
	if opts.SchemaVersion == "" {
		opts.SchemaVersion = "stock-ob56-v1"
	}
	return &Session{
		Files:   &source.FileSet{},
		Options: opts,
		idAlloc: opts.IDAlloc,
	}
}

// AddSource snapshots a source file (read-once) and returns its ID.
// Callers should add sources in a stable order (e.g. sorted paths) for
// deterministic output ordering.
func (s *Session) AddSource(name string, content []byte) source.ID {
	return s.Files.Add(name, content)
}

// Run executes the pipeline. Files are parsed in parallel, but results are
// merged in the original (stable) file order so output is deterministic
// regardless of worker scheduling.
func (s *Session) Run() Result {
	files := s.Files.Files()
	if len(files) == 0 {
		return Result{}
	}

	// --- L1: parse (parallel, stable merge) ---
	parsed := make([]parseResult, len(files))
	workParallel(s.Options.Workers, len(files), func(i int) {
		parsed[i] = s.parseOne(files[i])
	})

	var allDiags diag.Diagnostics
	for i := range parsed {
		allDiags = append(allDiags, parsed[i].diags...)
	}
	if allDiags.HasError() {
		return Result{Diagnostics: allDiags}
	}

	// Collect cross-file type declarations (alias/component) for seeding.
	var extras []sema.ExtraType
	for i := range parsed {
		for _, d := range parsed[i].file.Decls {
			switch n := d.(type) {
			case *ir.AliasDecl:
				under := ""
				if n.Target != nil { under = n.Target.Name }
				extras = append(extras, sema.ExtraType{Name: n.Name, Kind: sema.TypeAlias, Underlying: under})
			case *ir.ComponentDecl:
				extras = append(extras, sema.ExtraType{Name: n.Name, Kind: sema.TypeComponent})
			}
		}
	}

	// --- sema pass (all files) to resolve symbols/types before building index ---
	resolved := make([]*ir.File, len(parsed))
	for i := range parsed {
		r, rdiags := sema.ResolveWithExtraTypes(parsed[i].file, extras)
		allDiags = append(allDiags, rdiags...)
		if rdiags.HasError() {
			continue
		}
		resolved[i] = r.File
	}
	if allDiags.HasError() {
		return Result{Diagnostics: allDiags}
	}

	// Build cross-file index (names/IDs/func spans/types) for lowering/emission.
	index := lowering.NewGraphIndex()
	for i := range resolved {
		file := resolved[i]
		if file == nil { continue }
		src := files[i]
		srcName := src.Name
		mkSpan := func(pos diag.Pos) string {
			line, col := source.LineCol(src, pos)
			if col > 0 { col = col - 1 }
			return fmt.Sprintf("./Assets/%s:%d:%d", srcName, line, col)
		}
		for _, d := range file.Decls {
			switch n := d.(type) {
			case *ir.AliasDecl:
				index.AddType(n.Name, lowering.TypeKindAlias)
			case *ir.ComponentDecl:
				index.AddType(n.Name, lowering.TypeKindComponent)
			case *ir.GraphDecl:
				g := n
				gi := &lowering.GraphInfo{Name: g.Name, GraphID: ob56.StockGraphID(g.Name), Funcs: map[string]lowering.FuncInfo{}, Fields: map[string]lowering.FieldInfo{}}
				for _, m := range g.Members {
					switch n := m.(type) {
					case *ir.FuncDecl:
						rt := ir.TypeID(0)
						if n.Return != nil { rt = n.Return.TypeID }
						gi.Funcs[n.Name] = lowering.FuncInfo{Name: n.Name, ReturnType: rt, Span: mkSpan(n.Span)}
					case *ir.FieldDecl:
						gi.Fields[n.Name] = lowering.FieldInfo{Name: n.Name, Type: n.TypeID, Span: mkSpan(n.Span)}
					}
				}
				index.Add(gi)
			}
		}
	}

	// --- lower + emit (parallel per file, stable merge) ---
	// Stock-seq ID mode requires deterministic global allocation order, so run
	// sequentially in file order (matches stock single-threaded compile behavior).
	workers := s.Options.Workers
	if s.idAlloc != nil && s.idAlloc.Mode == ob56.IDModeStockSeq {
		workers = 1
	}
	built := make([]buildResult, len(files))
	workParallel(workers, len(files), func(i int) {
		built[i] = s.buildOneResolved(resolved[i], files[i].Name, files[i], files[i].Hash, index)
	})

	var artifacts []Artifact
	for i := range built {
		allDiags = append(allDiags, built[i].diags...)
		if built[i].ok {
			artifacts = append(artifacts, built[i].artifact)
		}
	}
	if allDiags.HasError() {
		return Result{Diagnostics: allDiags}
	}

	// Stable ordering by artifact name (files were already in stable order, but
	// we make the invariant explicit).
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Name < artifacts[j].Name })

	// Emit a minimal ScriptManifest.json for graph artifacts (stock-shaped).
	manifest := buildManifest(built)
	if manifest != nil {
		artifacts = append(artifacts, *manifest)
		sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Name < artifacts[j].Name })
	}

	return Result{Artifacts: artifacts, Diagnostics: allDiags}
}

type parseResult struct {
	file  *ir.File
	diags diag.Diagnostics
}

type buildResult struct {
	artifact  Artifact
	graphID   string
	graphName string
	source    string
	depends   []string // graph IDs / module names
	modules   []string
	diags     diag.Diagnostics
	ok        bool
}

func (s *Session) parseOne(f source.File) parseResult {
	// L1 key: source content hash only (parse does not depend on schema/options).
	key := cache.Key("l1:parse:" + f.Hash)
	if s.Options.Cache != nil {
		if v, ok := s.Options.Cache.Get(key); ok {
			if pf, ok2 := v.(*ir.File); ok2 && pf != nil {
				return parseResult{file: pf}
			}
			// Bad cache entry shape: fall through to recompute.
		}
	}

	parsed, diags := syntax.Parse(f)
	if !diags.HasError() && s.Options.Cache != nil && parsed != nil {
		s.Options.Cache.Put(key, parsed)
	}
	return parseResult{file: parsed, diags: diags}
}

func (s *Session) buildOneResolved(file *ir.File, sourceName string, src source.File, srcHash string, index *lowering.GraphIndex) buildResult {
	_ = srcHash
	var diags diag.Diagnostics
	if file == nil {
		return buildResult{diags: diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "nil resolved file"}}}
	}

	spanFn := func(pos diag.Pos) string {
		line, col := source.LineCol(src, pos)
		// Stock spans use 0-based columns (observed from live oracle mini diff).
		if col > 0 { col = col - 1 }
		return fmt.Sprintf("./Assets/%s:%d:%d", sourceName, line, col)
	}
	lp, ldiags := lowering.LowerWithIndex(file, index, spanFn)
	diags = append(diags, ldiags...)
	if diags.HasError() {
		return buildResult{diags: diags}
	}
	// Non-graph files (e.g. .fcc alias/component): emit assembly (.fccb).
	if len(lp.Graphs) == 0 {
		asm, adiags := ob56.EmitAssemblyWithAlloc(file, sourceName, s.Options.Schema, s.idAlloc)
		diags = append(diags, adiags...)
		if diags.HasError() || asm == nil {
			return buildResult{ok: false, diags: diags}
		}
		return buildResult{artifact: Artifact{Name: asm.Name, Bytes: asm.Bytes}, ok: true}
	}

	em := ob56.NewEmitter(s.Options.Schema)
	em.ResolveStorageType = func(name string) (uint64, bool) {
		switch index.TypeKindOf(name) {
		case lowering.TypeKindAlias:
			return 0, true // PinObject (v1 carrier, proven by stock mini Uses)
		case lowering.TypeKindComponent:
			if s.idAlloc != nil { return s.idAlloc.ID("component", name), true }
			return ob56.StableTypeID("component", name), true
		case lowering.TypeKindEnum:
			if s.idAlloc != nil { return s.idAlloc.ID("enum", name), true }
			return ob56.StableTypeID("enum", name), true
		default:
			if s.idAlloc != nil {
				if id, ok := s.idAlloc.FixedID("component", name); ok { return id, true }
				if id, ok := s.idAlloc.FixedID("type", name); ok { return id, true }
			}
			return 0, false
		}
	}
	bytesOut, ediags := em.Emit(lp)
	diags = append(diags, ediags...)
	if diags.HasError() {
		return buildResult{diags: diags}
	}

	vdiags := validate.ValidateGraphBytes(bytesOut, s.Options.Schema)
	diags = append(diags, vdiags...)
	if diags.HasError() {
		return buildResult{diags: diags}
	}

	name := graphNameOf(file)
	gid := ""
	if name != "" {
		gid = ob56.StockGraphID(name)
	}
	outName := artifactName(file)
	if gid != "" {
		outName = gid
	}
	outSource := ""
	if name != "" {
		outSource = "./Assets/" + name + ".fcg"
	}
	// collect deps from imports (graph refs and stdlib module names)
	var depends []string
	var modules []string
	for _, imp := range file.Imports {
		base := filepath.Base(imp.Path)
		n := strings.TrimSuffix(base, filepath.Ext(base))
		ext := strings.ToLower(filepath.Ext(base))
		if ext == ".fcg" {
			depends = append(depends, ob56.StockGraphID(n))
		} else if ext == ".fcc" {
			if strings.EqualFold(n, "stdlibibrary") || strings.EqualFold(imp.Alias, "StdLibrary") {
				modules = append(modules, n)
			} else {
				// fcc dependency (component/alias) referenced as graph-like id in stock manifest
				depends = append(depends, ob56.StockGraphIDFromPath("./Assets/"+n+".fcc"))
			}
		}
	}
	return buildResult{artifact: Artifact{Name: outName, Bytes: bytesOut}, graphID: gid, graphName: name, source: outSource, depends: depends, modules: modules, ok: true}
}

func artifactName(file *ir.File) string {
	name := graphNameOf(file)
	if name != "" {
		return name + ".ob56"
	}
	return "unit.ob56"
}

func graphNameOf(file *ir.File) string {
	for _, d := range file.Decls {
		if g, ok := d.(*ir.GraphDecl); ok && g.Name != "" {
			return g.Name
		}
	}
	return ""
}

func buildManifest(built []buildResult) *Artifact {
	type scriptDep struct {
		Scripts          []string       `json:"Scripts"`
		ComponentItems   []any          `json:"ComponentItems"`
		PartialPropItems map[string]any `json:"PartialPropItems"`
		EnumItems        []any          `json:"EnumItems"`
		EventItems       []any          `json:"EventItems"`
	}
	type manifest struct {
		ScriptDepend        map[string]scriptDep `json:"ScriptDepend"`
		ModuleDepend        []string             `json:"ModuleDepend"`
		ForceExportScripts  map[string]any       `json:"ForceExportScripts"`
		GraphID2Path        map[string]string    `json:"GraphID2Path"`
		ElementEnumValueIDs map[string]any       `json:"ElementEnumValueIDs"`
	}
	m := manifest{
		ScriptDepend:        map[string]scriptDep{},
		ModuleDepend:        []string{},
		ForceExportScripts:  map[string]any{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]any{},
	}
	has := false
	modSet := map[string]bool{}
	for _, b := range built {
		if !b.ok || b.graphID == "" || b.graphName == "" {
			continue
		}
		has = true
		m.GraphID2Path[b.graphID] = "./Assets/" + b.graphName + ".fcg"
		for _, mod := range b.modules {
			if modSet[mod] { continue }
			modSet[mod] = true
			m.ModuleDepend = append(m.ModuleDepend, mod)
		}
		if len(b.depends) > 0 {
			m.ScriptDepend[b.graphID] = scriptDep{
				Scripts:          append([]string{}, b.depends...),
				ComponentItems:   nil,
				PartialPropItems: map[string]any{},
				EnumItems:        nil,
				EventItems:       nil,
			}
		}
	}
	if !has {
		return nil
	}
	sort.Strings(m.ModuleDepend)
	bs, err := jsonMarshal(m)
	if err != nil {
		return nil
	}
	return &Artifact{Name: "ScriptManifest.json", Bytes: bs}
}

func jsonMarshal(v any) ([]byte, error) {
	// local tiny wrapper to avoid adding encoding/json in many places
	return _jsonMarshal(v)
}

// workParallel runs fn(i) for i in [0,n) with up to workers goroutines.
// Each i is executed exactly once; completion is awaited before return.
// Determinism comes from callers merging by index, not from execution order.
func workParallel(workers, n int, fn func(i int)) {
	if workers <= 1 || n <= 1 {
		for i := 0; i < n; i++ {
			fn(i)
		}
		return
	}
	if workers > n {
		workers = n
	}

	jobs := make(chan int)
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func() {
			defer wg.Done()
			for i := range jobs {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
}


func _jsonMarshal(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil { return nil, err }
	b = append(b, 10) // newline
	return b, nil
}


func sourceNameOf(file *ir.File) string {
	for _, d := range file.Decls {
		switch n := d.(type) {
		case *ir.AliasDecl:
			return n.Name + ".fcc"
		case *ir.ComponentDecl:
			return n.Name + ".fcc"
		}
	}
	return "unknown.fcc"
}
