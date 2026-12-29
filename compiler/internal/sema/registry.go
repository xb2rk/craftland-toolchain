package sema

import (
	"sort"

	"craftland/compiler/internal/frontend/ast"
)

// Origin classifies the module a declaration came from. The
// declaration order is not precedence: import basename
// resolution prefers Editor over Builtin, and SourceModule
// prefers Project over Editor over Builtin (V1 semantics).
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

// Kind classifies a registered declaration. The set mirrors the
// AST declaration forms and the V1 syntax decl kinds ("type",
// "enum", "alias", "funcpoint", "tuple", "component", "graph",
// "func", "event", member "field"/"tuple-field"), typed instead
// of stringly.
type Kind uint8

const (
	KindType Kind = iota + 1
	KindEnum
	KindAlias
	KindFuncPoint
	KindTuple
	KindComponent
	KindGraph
	KindFunc
	KindEvent
	KindField
)

func (k Kind) String() string {
	switch k {
	case KindType:
		return "type"
	case KindEnum:
		return "enum"
	case KindAlias:
		return "alias"
	case KindFuncPoint:
		return "funcpoint"
	case KindTuple:
		return "tuple"
	case KindComponent:
		return "component"
	case KindGraph:
		return "graph"
	case KindFunc:
		return "func"
	case KindEvent:
		return "event"
	case KindField:
		return "field"
	}
	return "unknown"
}

// SymbolID is the structural identity of one declaration:
// (origin, module, kind, owner, name). Owner qualifies members
// nested in a graph/tuple/component/declare-graph; it is the
// owner's bare name (module+origin in the same ID disambiguate
// same-named owners). Type identity never derives from reparsed
// spelling beyond this key.
type SymbolID struct {
	Origin Origin
	Module string
	Kind   Kind
	Owner  string
	Name   string
}

// String renders the canonical identity form
// origin/module/kind/[owner.]name. Allocator identity keys for
// named symbols are built from this form (Phase 3 alloc part 2),
// so the format is part of the ID contract, not display text.
func (id SymbolID) String() string {
	s := id.Origin.String() + "/" + id.Module + "/" + id.Kind.String() + "/"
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
// (absolute path, ../ escape, or unknown file); the raw import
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
	members map[SymbolID][]int
	imports map[Module][]resolvedImport
	modules map[Module]bool
	// compBases caches [combine] bases per component name,
	// precomputed at Build (the registry is immutable after).
	compBases map[string][]TypeHandle
}

// Build indexes already-parsed files per origin. Parsing is the
// caller's job (session parses Generation libs once, single-read
// law); files are sorted by path within each origin so the index
// is a pure function of the file set, never of argument order.
// Origins are indexed Project, then Builtin, then Editor.
func Build(project, builtin, editor []*ast.File) *Registry {
	r := &Registry{
		entries: map[declKey][]int{},
		members: map[SymbolID][]int{},
		imports: map[Module][]resolvedImport{},
		modules: map[Module]bool{},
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
		// Split declarations: one abstract component plus
		// partial continuations in other files (and [partial]
		// enums) are a single stock declaration. They index
		// as one canonical symbol — the first part in sorted
		// file order — with unioned members, or every
		// prelude lookup of the name reads ambiguous.
		type splitKey struct {
			kind Kind
			name string
		}
		type splitState struct {
			idx   int
			id    SymbolID
			parts []ast.Decl
		}
		splits := map[splitKey]*splitState{}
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
				id := SymbolID{Origin: origin, Module: f.Path, Kind: kind, Name: name}
				if kind == KindComponent || kind == KindEnum {
					key := splitKey{kind, name}
					if st, exists := splits[key]; exists && splitMergeable(st.parts, d) {
						st.parts = append(st.parts, d)
						id = st.id
						for _, m := range memberDecls(d) {
							mkind, mname, mok := declKindName(m)
							if !mok || mname == "" {
								continue
							}
							mid := SymbolID{Origin: origin, Module: f.Path, Kind: mkind, Owner: name, Name: mname}
							r.symbols = append(r.symbols, Symbol{ID: mid, Decl: m})
							r.members[id] = append(r.members[id], len(r.symbols)-1)
						}
						continue
					}
					if _, exists := splits[key]; !exists {
						splits[key] = &splitState{id: id, parts: []ast.Decl{d}}
					}
				}
				r.symbols = append(r.symbols, Symbol{ID: id, Decl: d})
				idx := len(r.symbols) - 1
				if kind == KindComponent || kind == KindEnum {
					splits[splitKey{kind, name}].idx = idx
				}
				r.entries[declKey{kind, name}] = append(r.entries[declKey{kind, name}], idx)
				for _, m := range memberDecls(d) {
					mkind, mname, mok := declKindName(m)
					if !mok || mname == "" {
						continue
					}
					mid := SymbolID{Origin: origin, Module: f.Path, Kind: mkind, Owner: name, Name: mname}
					r.symbols = append(r.symbols, Symbol{ID: mid, Decl: m})
					r.members[id] = append(r.members[id], len(r.symbols)-1)
				}
			}
			for _, im := range f.Imports {
				raw = append(raw, pending{mod, im})
			}
		}
		for _, st := range splits {
			if len(st.parts) > 1 {
				r.symbols[st.idx].Decl = mergeSplitDecl(st.parts)
			}
		}
	}
	add(OriginProject, project)
	add(OriginBuiltin, builtin)
	add(OriginEditor, editor)
	for _, p := range raw {
		r.imports[p.from] = append(r.imports[p.from], resolvedImport{module: r.resolveImport(p.from, p.decl), decl: p.decl})
	}
	// Precompute [combine] bases per component name now that
	// imports are resolved (queries stay pure lookups).
	r.compBases = map[string][]TypeHandle{}
	for key := range r.entries {
		if key.kind == KindComponent {
			r.compBases[key.name] = r.computeComponentBases(key.name)
		}
	}
	return r
}

// splitMergeable reports whether d continues an already
// indexed split declaration: a component when either side
// carries an abstract/partial modifier (GRAMMAR §4.6), an
// enum when either side is [partial] (§4.4). Plain duplicate
// declarations never merge — ambiguity stays fail-closed.
func splitMergeable(parts []ast.Decl, d ast.Decl) bool {
	for _, p := range parts {
		switch p := p.(type) {
		case *ast.ComponentDecl:
			if p.Modifier != "" {
				return true
			}
		case *ast.EnumDecl:
			if p.Partial {
				return true
			}
		}
	}
	switch d := d.(type) {
	case *ast.ComponentDecl:
		return d.Modifier != ""
	case *ast.EnumDecl:
		return d.Partial
	}
	return false
}

// mergeSplitDecl folds split parts into one declaration view:
// fields/members and decorators union in part order (a later
// part may carry the [combine …] bases or [element] decorator
// the first part lacks); identity comes from the first part.
func mergeSplitDecl(parts []ast.Decl) ast.Decl {
	switch first := parts[0].(type) {
	case *ast.ComponentDecl:
		out := *first
		for _, p := range parts[1:] {
			part := p.(*ast.ComponentDecl)
			out.Fields = append(out.Fields, part.Fields...)
			// Union decorators: a later part may carry the
			// [combine …] base list the first part lacks
			// (stock Player: combine on the StdLibrary main
			// part, partials elsewhere sorted earlier).
			out.Decorators = append(out.Decorators, part.Decorators...)
		}
		return &out
	case *ast.EnumDecl:
		out := *first
		for _, p := range parts[1:] {
			part := p.(*ast.EnumDecl)
			out.Members = append(out.Members, part.Members...)
			out.Decorators = append(out.Decorators, part.Decorators...)
		}
		return &out
	}
	return parts[0]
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

func moduleOf(id SymbolID) Module { return Module{Origin: id.Origin, Path: id.Module} }
