// Package bind lowers typed ASTs into bound IR.
//
// Pipeline (mirrors stock's shape, written fresh):
//  1. Build the merged declaration registry (project + toolchain
//     libraries + EditorGen) over one resolve.Index.
//  2. Symbol phase (sequential, canonical order): register every
//     named type/prop/event ID and every derived type the program
//     mentions — signatures, field types, locals, casts, typeofs —
//     into the allocator.
//  3. Freeze the allocator. From here IDs are read-only.
//  4. Lowering phase (parallel over graph files into indexed
//     slots): bind fields, functions, listeners and statements to
//     IR, collecting per-graph facts and diagnostics. Merge is in
//     sorted file order, so output never depends on scheduling.
//
// Duplicate identical event declarations collapse to one identity
// here (stock index behaviour), while genuinely conflicting
// duplicates stay distinct per-site identities.
package bind

import (
	"fmt"
	"sort"
	"strings"

	"craftland/compiler2/internal/alloc"
	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/diag"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/ir"
	"craftland/compiler2/internal/toolchain"
)

// Result is the bind output for a whole project.
type Result struct {
	Graphs      []*ir.GraphFile // sorted by (path, graph name)
	Assemblies  []*ir.AssemblyFile
	Alloc       *alloc.Allocator
	Diagnostics []contract.Diagnostic
	Registry    *Registry
}

// BindProject binds all graph declarations in projectFiles against
// the pinned Generation. projectFiles are the already-parsed project
// ASTs (from source.Manager bytes). Diagnostics never abort the
// bind: graphs with errors still produce partial IR plus findings,
// except that allocator exhaustion is reported as diagnostics too.
func BindProject(gen *toolchain.Generation, projectFiles []*ast.File, workers int) (*Result, error) {
	if gen == nil {
		return nil, fmt.Errorf("bind: generation is nil")
	}
	if workers <= 0 {
		workers = 4
	}
	coll := diag.New()
	reg := buildRegistry(gen, projectFiles, workers, coll)
	allocator := alloc.New(gen.EffectiveSeed, gen.Editor.Reserved)
	reg.alloc = allocator

	// Phase A1: named identities.
	reg.registerProjectSymbols(allocator, coll)
	// Phase A2: derived types everywhere they are mentioned.
	reg.registerDerivedTypes(allocator, workers, coll)

	allocator.Freeze()

	// Assembly declarations lower from the frozen tables (sequential;
	// header-sized work, deterministic by construction).
	assemblies := reg.lowerAssemblies(allocator, coll)

	// Phase B: lower graph bodies in parallel into indexed slots.
	type job struct {
		file  *ast.File
		decl  *ast.Decl
		index int
	}
	var jobs []job
	for _, f := range reg.projectGraphFiles(projectFiles) {
		for _, d := range f.Decls {
			if d.Kind == ast.DeclGraph {
				jobs = append(jobs, job{file: f, decl: d, index: len(jobs)})
			}
		}
	}
	graphs := make([]*ir.GraphFile, len(jobs))
	parallelIndexed(workers, len(jobs), func(i int) {
		g := newGraphBinder(reg, jobs[i].file, jobs[i].decl)
		graphs[i] = g.bind()
		coll.Merge(g.coll)
	})

	missing := allocator.Missing()
	for _, key := range missing {
		coll.Errorf("unresolved-type", "", emptySpan(), "type not registered in symbol phase: %s", key)
	}
	if allocator.Exceeded {
		coll.Errorf("id-space-exhausted", "", emptySpan(), "allocator ID space exhausted")
	}

	out := make([]*ir.GraphFile, 0, len(graphs))
	for _, g := range graphs {
		if g != nil {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Graph.Name < out[j].Graph.Name
	})
	return &Result{
		Graphs:      out,
		Assemblies:  assemblies,
		Alloc:       allocator,
		Diagnostics: coll.Diagnostics(),
		Registry:    reg,
	}, nil
}

func emptySpan() contract.Span { return contract.Span{} }

// registerProjectSymbols allocates named type/prop/event identities
// for project declarations in canonical (sorted file, decl order)
// sequence. Library/editor identities come from the mirror/snapshot
// and are never allocated here.
func (r *Registry) registerProjectSymbols(a *alloc.Allocator, coll *diag.Collector) {
	r.eventBySite = map[string]uint64{}
	r.eventByName = map[string]uint64{}

	// Count unqualified event names first: duplicated names get
	// per-site identities (stock behaviour), unique names get a
	// single name identity. Identical duplicate declarations of
	// the same event (same file, name and signature) collapse.
	type eventDeclRef struct {
		site string
		name string
		file string
		sig  string
	}
	var eventDecls []eventDeclRef
	// Graph listener members are collected separately: most of
	// them implement events declared elsewhere (headers, mirror
	// libraries, EditorGen) and must NOT receive a fresh project
	// identity — only genuinely undeclared listener events do.
	var listenerDecls []eventDeclRef
	nameCount := map[string]int{}
	addEvent := func(dst *[]eventDeclRef, file string, d *ast.Decl, memberName string) {
		bare := memberName
		if i := strings.LastIndex(bare, "."); i >= 0 {
			return // qualified graph events implement imported events; no fresh identity
		}
		site := file + "\x00" + bare
		sig := bare + "(" + paramSigKey(d.Params) + ")" + typeTextOf(d.Result)
		*dst = append(*dst, eventDeclRef{site: site, name: bare, file: file, sig: sig})
	}
	for _, path := range r.idxOrder() {
		if !r.projectPaths[path] {
			continue
		}
		f := r.fileOf(path)
		for _, d := range f.Decls {
			if d.Kind == ast.DeclEvent {
				addEvent(&eventDecls, path, d, d.Name)
			}
			if d.Kind == ast.DeclGraph {
				for _, m := range d.Members {
					if m.Kind == ast.MemberEvent {
						addEvent(&listenerDecls, path, &ast.Decl{Name: m.Name, Params: m.Params, Result: m.Result}, m.Name)
					}
				}
			}
		}
	}
	// Collapse identical duplicates within the same file first.
	collapse := func(decls []eventDeclRef) []eventDeclRef {
		seen := map[string]bool{}
		out := decls[:0]
		for _, ev := range decls {
			key := ev.site + "\x00" + ev.sig
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ev)
		}
		return out
	}
	uniqueEvents := collapse(eventDecls)
	for _, ev := range uniqueEvents {
		nameCount[ev.name]++
	}
	for _, ev := range uniqueEvents {
		var id uint64
		if nameCount[ev.name] > 1 {
			id = a.StableID(alloc.SpaceEvent, ev.name+"\x00"+ev.file)
			if _, taken := r.eventByName[ev.name]; !taken {
				r.eventByName[ev.name] = id
			}
		} else {
			id = a.StableID(alloc.SpaceEvent, ev.name)
			r.eventByName[ev.name] = id
		}
		r.eventBySite[ev.site] = id
	}
	// Listener events: allocate only when the event does not
	// resolve to a header declaration, a mirror library event or
	// an EditorGen event (listenerEventID applies the same order
	// at lowering time).
	headerNames := map[string]bool{}
	for _, ev := range uniqueEvents {
		headerNames[ev.name] = true
	}
	freshCount := map[string]int{}
	for _, ev := range collapse(listenerDecls) {
		if headerNames[ev.name] || r.listenerResolvesElsewhere(ev.file, ev.name) {
			continue
		}
		freshCount[ev.name]++
	}
	freshSeen := map[string]bool{}
	for _, ev := range collapse(listenerDecls) {
		if headerNames[ev.name] || r.listenerResolvesElsewhere(ev.file, ev.name) {
			continue
		}
		var id uint64
		if freshCount[ev.name] > 1 {
			id = a.StableID(alloc.SpaceEvent, ev.name+"\x00"+ev.file)
		} else {
			id = a.StableID(alloc.SpaceEvent, ev.name)
		}
		r.eventBySite[ev.site] = id
		if !freshSeen[ev.name] {
			r.eventByName[ev.name] = id
			freshSeen[ev.name] = true
		}
	}

	// Named types and props.
	for _, path := range r.idxOrder() {
		if !r.projectPaths[path] {
			continue
		}
		f := r.fileOf(path)
		for _, d := range f.Decls {
			siteKey := path + "\x00" + d.Name
			switch d.Kind {
			case ast.DeclEnum, ast.DeclAlias, ast.DeclDefine, ast.DeclComponent:
				a.StableID(alloc.SpaceType, siteKey)
			case ast.DeclTuple:
				if r.gen.Descriptor.Features.Has(dialect.FeatureTupleAssembly) {
					a.StableID(alloc.SpaceType, siteKey)
					// Tuple layouts reference field prop IDs in the
					// assembly exactly like components do, so tuple
					// fields need prop identities too.
					for _, m := range d.Members {
						if m.Kind == ast.MemberField {
							a.StableID(alloc.SpaceProp, siteKey+"\x00"+m.Name)
						}
					}
				}
			}
			if d.Kind == ast.DeclAlias && d.Target != nil {
				// Nested union/intersection subtrees of an alias get
				// their own unnamed UgcType entries at emit time;
				// their identities must exist before freeze.
				r.registerAliasSubtreeIDs(a, siteKey, d.Target, "")
			}
			if d.Kind == ast.DeclComponent {
				for _, m := range d.Members {
					if m.Kind == ast.MemberField {
						a.StableID(alloc.SpaceProp, siteKey+"\x00"+m.Name)
					}
				}
			}
		}
	}
}

// listenerResolvesElsewhere reports whether an event name used by
// a listener in file resolves to a mirror library event (via the
// file's imports or StdLibrary) or an EditorGen event, in which
// case bind must not allocate a fresh project event identity.
func (r *Registry) listenerResolvesElsewhere(file, name string) bool {
	if r.editorEventByName != nil {
		if _, ok := r.editorEventByName[name]; ok {
			return true
		}
	}
	for _, imp := range r.importsOf(file) {
		if imp.Resolved == "" {
			continue
		}
		base := toolchainLibraryBase(imp.Resolved)
		if r.gen.Mirror.EventsByFile[base][name] != 0 {
			return true
		}
	}
	return r.gen.Mirror.EventsByFile[r.stdLibBasename][name] != 0
}

func paramSigKey(params []ast.Param) string {
	parts := make([]string, len(params))
	for i, p := range params {
		out := ""
		if p.Out {
			out = "out "
		}
		parts[i] = out + typeTextOf(p.Type)
	}
	return strings.Join(parts, ",")
}

func typeTextOf(t *ast.TypeExpr) string {
	if t == nil {
		return ""
	}
	return t.String()
}

// registerDerivedTypes walks every type mention in every indexed
// file (project, library, editor) and interns derived types in the
// allocator. Files are visited in sorted order so collision probing
// is deterministic; the walk itself is parallel per file only in
// the sense that resolution is pure — registration stays sequential
// here for determinism of probing order.
func (r *Registry) registerDerivedTypes(a *alloc.Allocator, workers int, coll *diag.Collector) {
	// Func signatures of every func decl/member first (their whole
	// sig is a derived key, not just the constituent types).
	for _, path := range r.idxOrder() {
		f := r.fileOf(path)
		ast.WalkFile(f, ast.Visitor{
			Type: func(t *ast.TypeExpr) {
				r.resolveType(t, path, a, true, coll)
			},
			Expr: func(e *ast.Expr) {
				registerRuntimeEntities(e, a)
			},
		})
		for _, d := range f.Decls {
			if d.Kind == ast.DeclFunc {
				r.internFuncSig(d.Params, d.Result, path, a, coll)
			}
			for _, m := range d.Members {
				if m.Kind == ast.MemberFunc || m.Kind == ast.MemberEvent {
					r.internFuncSig(m.Params, m.Result, path, a, coll)
				}
			}
		}
	}
}

// registerRuntimeEntities interns the runtime entity types stock
// allocates for thisEntity/globalEntity operands and for
// cross-graph call receivers (which are globalEntity values). The
// keys mirror the proven allocator vocabulary ("runtime:<name>",
// kind "entity"); emit reads the IDs back after freeze.
func registerRuntimeEntities(e *ast.Expr, a *alloc.Allocator) {
	if e == nil {
		return
	}
	switch e.Kind {
	case ast.ExprIdent:
		name := lastSegment(e.Name)
		if name == "thisEntity" || name == "globalEntity" {
			a.InternDerived("runtime:"+name, "entity", nil)
		}
	case ast.ExprCall:
		if e.Func != nil && e.Func.Kind == ast.ExprIdent && strings.Contains(e.Func.Name, ".") {
			a.InternDerived("runtime:globalEntity", "entity", nil)
		}
	}
}

func (r *Registry) internFuncSig(params []ast.Param, result *ast.TypeExpr, fromFile string, a *alloc.Allocator, coll *diag.Collector) ir.TypeRef {
	sig := &ir.FuncSig{}
	for _, p := range params {
		sig.Params = append(sig.Params, ir.ParamSig{
			Name: p.Name, Out: p.Out,
			Type: r.resolveType(p.Type, fromFile, a, true, coll),
		})
	}
	if result != nil {
		sig.Result = r.resolveType(result, fromFile, a, true, coll)
	}
	ref := ir.TypeRef{Kind: ir.TypeFunc, Func: sig}
	r.registerDerived(&ref, a, true, coll, fromFile, resultSpan(result))
	return ref
}

func resultSpan(t *ast.TypeExpr) contract.Span {
	if t != nil {
		return t.Span
	}
	return contract.Span{}
}

// projectGraphFiles returns project files in canonical order.
func (r *Registry) projectGraphFiles(in []*ast.File) []*ast.File {
	out := append([]*ast.File(nil), in...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (r *Registry) idxOrder() []string {
	if r.order != nil {
		return r.order
	}
	files := r.idx.Files()
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}
