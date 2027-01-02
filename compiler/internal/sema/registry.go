package sema

import (
	"sort"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/toolchain"
)

// Origin classifies the module a declaration came from. The
// declaration order is not precedence: import basename
// resolution prefers Editor over Builtin, and SourceModule
// prefers Project over Editor over Builtin.
type Origin uint8

const (
	OriginProject Origin = iota + 1
	OriginBuiltin
	OriginEditor
)

func (o Origin) String() string {
	switch o {
	case OriginProject:
		return "project"
	case OriginBuiltin:
		return "builtin"
	case OriginEditor:
		return "editor"
	}
	return "unknown"
}

// Module identifies one indexed source file: origin + path.
// The zero Module (empty Path) is the unresolved sentinel for
// imports that do not resolve (see ResolvedImport).
type Module struct {
	Origin Origin
	Path   string
}

// Kind classifies a registered declaration. It is an alias
// of the canonical dialect.DeclKind vocabulary (including
// its String spellings); the Kind* names below are the
// registry-side spellings of the same values.
type Kind = dialect.DeclKind

const (
	KindType      = dialect.DeclType
	KindEnum      = dialect.DeclEnum
	KindAlias     = dialect.DeclAlias
	KindFuncPoint = dialect.DeclFuncPoint
	KindTuple     = dialect.DeclTuple
	KindComponent = dialect.DeclComponent
	KindGraph     = dialect.DeclGraph
	KindFunc      = dialect.DeclFunc
	KindEvent     = dialect.DeclEvent
	KindField     = dialect.DeclField
)

// SymbolID is the structural identity of one declaration:
// (module, kind, owner, name), where Module carries origin
// + path. Owner qualifies members nested in a
// graph/tuple/component/declare-graph; it is the owner's
// bare name (the embedded module disambiguates same-named
// owners). Type identity never derives from reparsed
// spelling beyond this key.
type SymbolID struct {
	Module Module
	Kind   Kind
	Owner  string
	Name   string
}

// String renders the canonical identity form
// origin/module/kind/[owner.]name. Allocator identity keys for
// named symbols are built from this form,
// so the format is part of the ID contract, not display text.
func (id SymbolID) String() string {
	s := id.Module.Origin.String() + "/" + id.Module.Path + "/" + id.Kind.String() + "/"
	if id.Owner != "" {
		s += id.Owner + "."
	}
	return s + id.Name
}

// Symbol is one registered declaration: its identity plus the
// AST node it came from. Decl is an ast.Node (not ast.Decl) so
// declare-graph members, which are not top-level Decls, fit the
// same carrier.
type Symbol struct {
	ID   SymbolID
	Decl ast.Node
}

// Entry is one indexed top-level declaration with its module.
type Entry struct {
	Module Module
	Symbol Symbol
}

// ResolvedImport is one import with its resolved target module.
// Module is the zero Module when the target does not resolve
// (absolute path,../ escape, or unknown file); the raw import
// is kept so callers can diagnose with the import's span.
type ResolvedImport struct {
	Module Module
	Import *ast.ImportDecl
}

type declKey struct {
	kind Kind
	name string
}

type resolvedImport struct {
	module Module
	decl   *ast.ImportDecl
}

// Registry indexes the declarations of one compilation. It is
// immutable after Build; every query is a pure lookup.
type Registry struct {
	entries map[declKey][]int
	symbols []Symbol
	// declIndex maps a symbol ID to its first index in
	// symbols, built once at the end of Build.
	// Nil means not built (hand-assembled registries in
	// tests); declOf then falls back to the linear scan.
	declIndex map[SymbolID]int
	members   map[SymbolID][]int
	// memberSymbols is the materialized MembersOf view
	// (built with declIndex); nil falls back to per-call
	// copies. graphFirst is the first graph symbol per
	// (module, instance-projection), same build point;
	// graphInModule/graphNamed fall back to scans without it.
	memberSymbols map[SymbolID][]Symbol
	graphFirst    map[graphFirstKey]SymbolID
	imports       map[Module][]resolvedImport
	modules       map[Module]bool
	// shadowDefines holds plain type defines declared in
	// project files (module -> define name -> bare target
	// name, "" when the target is qualified/generic/absent).
	// Stock parses them but never registers them as types
	// (probes 2026-12-31: every project define reports
	// IdentifierUndefined at its own declaration, used or
	// not; only builtin metadata defines resolve). The
	// checker diagnoses each shadow define at its decl;
	// qualified uses resolve to a permissive broken handle
	// (shadowDefineHandle) with no use-site diagnostic —
	// except cyclic bare-target chains, which stock
	// rejects at the use site (REA probes 2027-01-02) —
	// while bare uses fail like any unknown type.
	shadowDefines map[Module]map[string]string
	// declInfos holds the normalized per-symbol fact rows
	// parallel to symbols, computed at Build after imports
	// resolve (decl_info.go). Nil for hand-assembled
	// registries that never ran Build.
	declInfos []DeclInfo
	// compBases caches [combine] bases per component name,
	// precomputed at Build (the registry is immutable after).
	compBases map[string][]TypeHandle
	// Editor joins precomputed at Build (editor_join.go):
	// snapshot registration IDs paired with declared types.
	editorGraphs map[SymbolID]joinedEditorGraph
	editorEnums  map[SymbolID]map[string]joinedEditorEnumItem
	// wireIDs holds stock wire IDs for builtin/editor named
	// parts (mirror/editor tables), joined at Build/AttachMirror;
	// project parts resolve through the allocator instead.
	wireIDs map[SymbolID]dialect.ID
	// mirror is retained by AttachMirror so storage
	// resolution can name stock erased/carrier types
	// (List<object>, FuncPoint, Property) that have no
	// single registry symbol to join through wireIDs.
	mirror *toolchain.Mirror
	// alloc is retained by AttachAllocator
	// so emit consumes numeric identity through Registry
	// oracle methods instead of holding the allocator (and
	// the mirror) itself.
	alloc *alloc.Allocator
	// hasEditor records whether Build saw an editor snapshot;
	// receiver return stamping is editor-gated.
	hasEditor bool
	// implicitEnums is the reviewed builtin element-enum value
	// table retained by AttachImplicitEnums; nil means no table
	// attached (hand-built test registries fall back to the
	// sequential member value), non-nil (even empty) means
	// attached and missing keys fail closed.
	implicitEnums map[string]dialect.ImplicitEnumValue
}

// Build indexes already-parsed files per origin. Parsing is the
// caller's job (session parses Generation libs once, single-read
// law); files are sorted by path within each origin so the index
// is a pure function of the file set, never of argument order.
// Origins are indexed Project, then Builtin, then Editor.
func Build(project, builtin, editor []*ast.File, ed *toolchain.EditorSnapshot) *Registry {
	r := &Registry{
		entries:       map[declKey][]int{},
		members:       map[SymbolID][]int{},
		imports:       map[Module][]resolvedImport{},
		modules:       map[Module]bool{},
		shadowDefines: map[Module]map[string]string{},
		hasEditor:     ed != nil,
	}
	type pending struct {
		from Module
		decl *ast.ImportDecl
	}
	var raw []pending
	add := func(origin Origin, files []*ast.File) {
		sorted := append([]*ast.File(nil), files...)
		sort.Slice(sorted, func(i, j int) bool {
			pi, pj := "", ""
			if sorted[i] != nil {
				pi = sorted[i].Path
			}
			if sorted[j] != nil {
				pj = sorted[j].Path
			}
			return pi < pj
		})
		si := newSplitIndexer()
		for _, f := range sorted {
			if f == nil {
				continue
			}
			mod := Module{Origin: origin, Path: f.Path}
			r.modules[mod] = true
			if _, ok := r.imports[mod]; !ok {
				r.imports[mod] = nil
			}
			var tops []ast.Decl
			if f.Graph != nil {
				tops = append(tops, f.Graph)
			}
			tops = append(tops, f.HeaderDecls...)
			for _, d := range tops {
				kind, name, ok := declKindName(d)
				if !ok || name == "" {
					continue
				}
				// Plain project defines never register
				// (shadowDefines, registry.go): record the
				// shadow and skip indexing. FuncPoint
				// defines (KindFuncPoint) register normally.
				if origin == OriginProject && kind == KindType {
					if r.shadowDefines[mod] == nil {
						r.shadowDefines[mod] = map[string]string{}
					}
					bareTarget := ""
					if def, isDef := d.(*ast.DefineTypeDecl); isDef && def.Domain != nil &&
						def.Domain.Qualifier == "" && def.Domain.Type.Kind == ast.TypeNamed {
						bareTarget = def.Domain.Type.Name
					}
					r.shadowDefines[mod][name] = bareTarget
					continue
				}
				id := SymbolID{Module: mod, Kind: kind, Name: name}
				if kind == KindComponent || kind == KindEnum {
					if canon, merged := si.continuation(kind, name, mod, d); merged {
						id = canon
						for _, m := range memberDecls(d) {
							mkind, mname, mok := declKindName(m)
							if !mok || mname == "" {
								continue
							}
							mid := SymbolID{Module: mod, Kind: mkind, Owner: name, Name: mname}
							r.symbols = append(r.symbols, Symbol{ID: mid, Decl: m})
							r.members[id] = append(r.members[id], len(r.symbols)-1)
						}
						continue
					}
					si.noteFirst(kind, name, id, d)
				}
				r.symbols = append(r.symbols, Symbol{ID: id, Decl: d})
				idx := len(r.symbols) - 1
				if kind == KindComponent || kind == KindEnum {
					si.noteIndexed(kind, name, idx)
				}
				r.entries[declKey{kind, name}] = append(r.entries[declKey{kind, name}], idx)
				for _, m := range memberDecls(d) {
					mkind, mname, mok := declKindName(m)
					if !mok || mname == "" {
						continue
					}
					mid := SymbolID{Module: mod, Kind: mkind, Owner: name, Name: mname}
					r.symbols = append(r.symbols, Symbol{ID: mid, Decl: m})
					r.members[id] = append(r.members[id], len(r.symbols)-1)
				}
			}
			for _, im := range f.Imports {
				raw = append(raw, pending{mod, im})
			}
		}
		si.finish(r)
	}
	add(OriginProject, project)
	add(OriginBuiltin, builtin)
	add(OriginEditor, editor)
	for _, p := range raw {
		r.imports[p.from] = append(r.imports[p.from], resolvedImport{module: r.resolveImport(p.from, p.decl), decl: p.decl})
	}
	r.buildDeclIndex()
	r.buildDeclInfo()
	r.joinEditorTables(ed)
	return r
}

// declKindName maps one AST declaration to its registry kind
// and bare name. ok is false for nodes that never register
// (anonymous functions, unnamed members).
func declKindName(d ast.Node) (Kind, string, bool) {
	switch d := d.(type) {
	case *ast.GraphDecl:
		return KindGraph, d.Name, true
	case *ast.FieldDecl:
		return KindField, d.Name, true
	case *ast.FuncDecl:
		return KindFunc, d.Name, true
	case *ast.EventListenerDecl:
		return KindEvent, joinSegments(d.Segments), true
	case *ast.DefineTypeDecl:
		return KindType, d.Name.Name, true
	case *ast.DefineFuncPointDecl:
		return KindFuncPoint, d.Name.Name, true
	case *ast.AliasDecl:
		return KindAlias, d.Name, true
	case *ast.EnumDecl:
		return KindEnum, d.Name.Type.Name, true
	case *ast.TupleDecl:
		return KindTuple, d.Name.Type.Name, true
	case *ast.ComponentDecl:
		return KindComponent, d.Name.Type.Name, true
	case *ast.FuncHeaderDecl:
		return KindFunc, d.Name, true
	case *ast.EventHeaderDecl:
		return KindEvent, d.Name, true
	case *ast.DeclareGraphDecl:
		return KindGraph, d.Name, true
	case *ast.DeclarePropDecl:
		return KindField, d.Name, true
	case *ast.DeclareFuncDecl:
		return KindFunc, d.Name, true
	}
	return 0, "", false
}

func joinSegments(segs []string) string {
	s := ""
	for i, seg := range segs {
		if i > 0 {
			s += "."
		}
		s += seg
	}
	return s
}

// memberDecls returns the direct member declarations of d in
// source order: graph body, tuple/component fields, and
// declare-graph members. Enum members are excluded in this
// increment (see package doc).
func memberDecls(d ast.Decl) []ast.Node {
	switch d := d.(type) {
	case *ast.GraphDecl:
		out := make([]ast.Node, 0, len(d.Body))
		for _, m := range d.Body {
			out = append(out, m)
		}
		return out
	case *ast.TupleDecl:
		out := make([]ast.Node, 0, len(d.Fields))
		for i := range d.Fields {
			out = append(out, &d.Fields[i])
		}
		return out
	case *ast.ComponentDecl:
		out := make([]ast.Node, 0, len(d.Fields))
		for i := range d.Fields {
			out = append(out, &d.Fields[i])
		}
		return out
	case *ast.DeclareGraphDecl:
		out := make([]ast.Node, 0, len(d.Body))
		for _, m := range d.Body {
			out = append(out, m)
		}
		return out
	}
	return nil
}
