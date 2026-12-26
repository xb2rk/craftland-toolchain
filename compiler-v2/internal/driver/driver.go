package driver

import (
	"os"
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
	"craftland/compiler-v2/internal/moduleindex"
	"craftland/compiler-v2/internal/sema"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
	"craftland/compiler-v2/internal/validate"

	"craftland/compiler-v2/internal/symalloc")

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

	// ModuleIndex provides v1-proven module/enum metadata (optional).
	ModuleIndex *moduleindex.Index

	// Debt hooks (v1-proven type/builtin ids) until full type binding is ported.
	ResolveStorageType  func(string) (uint64, bool)
	BuiltinResultTypeID func(string) (uint64, bool)

	// EditorGenDir is the editorGen directory (contains EditorGenSymbol.json).
	// Used to seed stock-seq allocator from UIDSeed (F-M4B-003 root).
	EditorGenDir string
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
func collectElementEnumValues(file *ir.File, ix *moduleindex.Index, out map[string]map[string]bool) {
	if ix == nil { return }
	var walkExpr func(ir.Expr)
	walkExpr = func(e ir.Expr) {
		if e == nil { return }
		switch n := e.(type) {
		case *ir.MemberExpr:
			if n.EnumValue != nil && n.EnumValue.IsString {
				if ne, ok := n.Object.(*ir.NameExpr); ok {
					kind, kok := ix.EnumManifestKind[ne.Name]
					if !kok { kind = "" }
					if kind != "" {
						if out[kind] == nil { out[kind] = map[string]bool{} }
						out[kind][n.EnumValue.String] = true
					}
				}
			}
			walkExpr(n.Object)
		case *ir.CallExpr:
			walkExpr(n.Callee)
			for _, a := range n.Args { walkExpr(a) }
		case *ir.BinaryExpr:
			walkExpr(n.Left); walkExpr(n.Right)
		case *ir.UnaryExpr:
			walkExpr(n.X)
		case *ir.CastExpr:
			walkExpr(n.X)
		}
	}
	var walkBlock func(*ir.Block)
	walkBlock = func(b *ir.Block) {
		if b == nil { return }
		for _, st := range b.Stmts {
			switch n := st.(type) {
			case *ir.ExprStmt:
				walkExpr(n.Expr)
			case *ir.VarDecl:
				walkExpr(n.Init)
			case *ir.AssignStmt:
				walkExpr(n.Target); walkExpr(n.Value)
			case *ir.ReturnStmt:
				walkExpr(n.Value)
			case *ir.IfStmt:
				walkExpr(n.Cond); walkBlock(n.Then); walkBlock(n.Else)
			case *ir.WhileStmt:
				walkExpr(n.Cond); walkBlock(n.Body)
			}
		}
	}
	for _, d := range file.Decls {
		if g, ok := d.(*ir.GraphDecl); ok {
			for _, gd := range g.Members {
				if fn, ok := gd.(*ir.FuncDecl); ok {
					walkBlock(fn.Body)
				}
				if fd, ok := gd.(*ir.FieldDecl); ok { walkExpr(fd.Init) }
			}
		}
	}
}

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
		r, rdiags := sema.ResolveWithExtraTypesAndIndex(parsed[i].file, extras, s.Options.ModuleIndex)
		allDiags = append(allDiags, rdiags...)
		if rdiags.HasError() {
			continue
		}
		resolved[i] = r.File
	}
	if allDiags.HasError() {
		return Result{Diagnostics: allDiags}
	}

	// Collect v1-proven element-enum manifest values (debt: key mapping).
	elemEnums := map[string]map[string]bool{}
	for i := range resolved {
		if resolved[i] == nil { continue }
		collectElementEnumValues(resolved[i], s.Options.ModuleIndex, elemEnums)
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
						rtName := ""
						if n.Return != nil { rt = n.Return.TypeID; rtName = n.Return.Name }
						gi.Funcs[n.Name] = lowering.FuncInfo{Name: n.Name, ReturnType: rt, ReturnTypeName: rtName, Span: mkSpan(n.Span)}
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
	elemEnumIDs := map[string][]string{}
	for k, set := range elemEnums {
		vals := make([]string, 0, len(set))
		for v := range set { vals = append(vals, v) }
		sort.Strings(vals)
		elemEnumIDs[k] = vals
	}
	manifest := buildManifest(built, stockManifestPolicy(), elemEnumIDs)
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
				if pf.SourceName == "" { pf.SourceName = f.Name }
				return parseResult{file: pf}
			}
			// Bad cache entry shape: fall through to recompute.
		}
	}

	parsed, diags := syntax.Parse(f)
	if parsed != nil && parsed.SourceName == "" { parsed.SourceName = f.Name }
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
	for i := range lp.Graphs {
		if lp.Graphs[i].SourceName == "" { lp.Graphs[i].SourceName = sourceName }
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
	em.IDAlloc = s.idAlloc
	sa := symalloc.New(0)
	if s.idAlloc != nil && s.idAlloc.Mode == ob56.IDModeStockSeq {
		sa.Mode = symalloc.ModeStockSeq
		sa.Counter = s.idAlloc.Counter
		if sa.Counter == 0 && s.Options.EditorGenDir != "" {
			if seed, ok := readUIDSeed(filepath.Join(s.Options.EditorGenDir, "EditorGenSymbol.json")); ok {
				sa.Counter = seed
			}
		}
	}
	em.SymAlloc = sa
	em.BuiltinResultTypeID = s.Options.BuiltinResultTypeID
	userResolve := s.Options.ResolveStorageType
	em.ResolveStorageType = func(name string) (uint64, bool) {
		if userResolve != nil {
			if id, ok := userResolve(name); ok { return id, true }
		}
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
	assetBase := name
	assetExt := ".fcg"
	if sourceName != "" {
		b := filepath.Base(sourceName)
		assetExt = filepath.Ext(b)
		if assetExt == "" { assetExt = ".fcg" }
		assetBase = strings.TrimSuffix(b, assetExt)
		if assetBase == "" { assetBase = name }
	}
	gid := ""
	if assetBase != "" {
		gid = ob56.StockGraphIDFromPath("./Assets/" + assetBase + assetExt)
	}
	outName := artifactName(file)
	if gid != "" {
		outName = gid
	}
	outSource := ""
	if assetBase != "" {
		outSource = "./Assets/" + assetBase + assetExt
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
	// Stock ScriptManifest.json is MarshalIndent-style with no trailing newline
	// (confirmed by live oracle capture: mini.stock.ScriptManifest.json).
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil { return nil, err }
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

func readUIDSeed(path string) (uint64, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	var doc struct {
		NameSpace struct {
			UIDSeed uint64 `json:"UIDSeed"`
		} `json:"NameSpace"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return 0, false
	}
	if doc.NameSpace.UIDSeed == 0 {
		return 0, false
	}
	return doc.NameSpace.UIDSeed, true
}
