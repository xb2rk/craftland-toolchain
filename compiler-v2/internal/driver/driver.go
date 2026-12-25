package driver

import (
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

	// --- sema + lower + emit (parallel per file, stable merge) ---
	// We keep sema/lower/emit per file as a unit so each unit is independent and
	// can be cached (L2) by (source hash + schema version).
	built := make([]buildResult, len(files))
	workParallel(s.Options.Workers, len(files), func(i int) {
		built[i] = s.buildOne(parsed[i].file, files[i].Hash)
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

func (s *Session) buildOne(file *ir.File, srcHash string) buildResult {
	// L2 key: source hash + schema version. The lowered/emit result is
	// deterministic for the same source+schema, so a cache hit preserves
	// byte-identical output.
	l2key := cache.Key("l2:lower:" + s.Options.SchemaVersion + ":" + srcHash)

	var prog *ir.Program
	if s.Options.Cache != nil && srcHash != "" {
		if v, ok := s.Options.Cache.Get(l2key); ok {
			if lp, ok2 := v.(*ir.Program); ok2 && lp != nil {
				prog = lp
			}
		}
	}

	var diags diag.Diagnostics
	if prog == nil {
		// Sema (fresh resolver per unit => deterministic IDs for same input).
		resolved, rdiags := sema.Resolve(file)
		diags = append(diags, rdiags...)
		if diags.HasError() {
			return buildResult{diags: diags}
		}

		// Lower.
		lp, ldiags := lowering.Lower(resolved.File)
		diags = append(diags, ldiags...)
		if diags.HasError() {
			return buildResult{diags: diags}
		}
		prog = lp
		if s.Options.Cache != nil && srcHash != "" {
			s.Options.Cache.Put(l2key, prog)
		}
	}

	// Emit.
	em := ob56.NewEmitter(s.Options.Schema)
	bytesOut, ediags := em.Emit(prog)
	diags = append(diags, ediags...)
	if diags.HasError() {
		return buildResult{diags: diags}
	}

	// Validate (independent).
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
		outName = gid // stock-style filename for graph blob
	}
	outSource := ""
	if name != "" { outSource = "./Assets/" + name + ".fcg" }
	return buildResult{artifact: Artifact{Name: outName, Bytes: bytesOut}, graphID: gid, graphName: name, source: outSource, ok: true}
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
	// Minimal stock-shaped manifest.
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
	for _, b := range built {
		if !b.ok || b.graphID == "" || b.graphName == "" {
			continue
		}
		has = true
		m.GraphID2Path[b.graphID] = "./Assets/" + b.graphName + ".fcg"
	}
	if !has {
		return nil
	}
	// stable
	b, err := jsonMarshal(m)
	if err != nil {
		return nil
	}
	return &Artifact{Name: "ScriptManifest.json", Bytes: b}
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
