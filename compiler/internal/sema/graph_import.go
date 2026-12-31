package sema

import (
	"path/filepath"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Graph reference resolution ports bind/project_calls.go
// and bind/editor_graphs.go (15.27) over the
// registry: qualifier imports to graph declarations with
// instance/static projection, alias and entity<Domain>
// selectors, and project call candidates. Field typing lives
// in graph_field.go; editor snapshot fields in editor_graph.go.
// Graph registration IDs (stock blob IDs) join at assembly;
// targets here are registry identities.

// GraphTarget is one resolved graph declaration.
type GraphTarget struct {
	Module Module
	Graph  SymbolID
	Static bool
	Self   bool
}

// graphInModule returns the first graph declaration in mod
// (index order) matching the static/instance projection:
// instance wants a non-static graph, static wants a static one.
func (r *Registry) graphInModule(mod Module, instance bool) (SymbolID, bool) {
	if r.graphFirst != nil {
		id, ok := r.graphFirst[graphFirstKey{mod: mod, instance: instance}]
		return id, ok
	}
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Kind != KindGraph || s.ID.Owner != "" || s.ID.Module != mod {
			continue
		}
		d, ok := r.declOf(s.ID).(*ast.GraphDecl)
		if !ok {
			continue
		}
		if d.Static != instance {
			return s.ID, true
		}
	}
	return SymbolID{}, false
}

// graphHead is both projections of one qualifier: the
// instance and the static graph it names. Value positions
// prefer instance, call positions accept static only — one
// lookup serves both, consumers pick.
type graphHead struct {
	Instance    GraphTarget
	HasInstance bool
	Static      GraphTarget
	HasStatic   bool
}

// GraphHead resolves a qualifier to the graphs it names.
// Rules: empty qualifier resolves nothing; a shadowed local
// qualifier loses the static projection only; the owner
// graph itself resolves in-file; otherwise the qualifier
// must be the alias of exactly one library import (part
// imports with Ident set never qualify) whose target is a
// project.fcg file.
func (r *Registry) GraphHead(from Module, owner, qualifier string, shadowed bool) graphHead {
	var h graphHead
	if qualifier == "" {
		return h
	}
	if owner != "" && qualifier == owner {
		if gid, ok := r.graphNamed(from, qualifier, true); ok {
			h.Instance, h.HasInstance = GraphTarget{Module: from, Graph: gid, Self: true}, true
		}
		if !shadowed {
			if gid, ok := r.graphNamed(from, qualifier, false); ok {
				h.Static, h.HasStatic = GraphTarget{Module: from, Graph: gid, Static: true, Self: true}, true
			}
		}
		return h
	}
	var target Module
	found := false
	for _, im := range r.imports[from] {
		if im.decl.Alias != qualifier {
			continue
		}
		if found || im.decl.Name != "" {
			return graphHead{}
		}
		target = im.module
		found = true
		if target.Origin != OriginProject || filepath.Ext(target.Path) != ".fcg" {
			return graphHead{}
		}
	}
	if !found {
		return h
	}
	if gid, ok := r.graphInModule(target, true); ok {
		h.Instance, h.HasInstance = GraphTarget{Module: target, Graph: gid, Self: target == from}, true
	}
	if !shadowed {
		if gid, ok := r.graphInModule(target, false); ok {
			h.Static, h.HasStatic = GraphTarget{Module: target, Graph: gid, Static: true, Self: target == from}, true
		}
	}
	return h
}

// ResolveGraphImport resolves a qualifier to one projection
// (instance or static) of its graph head.
func (r *Registry) ResolveGraphImport(from Module, owner, qualifier string, instance, shadowed bool) (GraphTarget, bool) {
	h := r.GraphHead(from, owner, qualifier, shadowed)
	if instance {
		return h.Instance, h.HasInstance
	}
	return h.Static, h.HasStatic
}

// ResolvePartImportGraph resolves a qualifier bound by exactly
// one part import (`import Name as Alias from "Lib.fcc"`, alias
// defaulting to Name) to the declare graph it names in an
// editor-tier module: duplicated
// aliases and project/builtin part imports never resolve here —
// library imports own the project-graph path
// (ResolveGraphImport) instead.
func (r *Registry) ResolvePartImportGraph(from Module, qualifier string) (GraphTarget, bool) {
	if qualifier == "" {
		return GraphTarget{}, false
	}
	var (
		target Module
		name   string
		found  bool
	)
	for _, im := range r.imports[from] {
		if im.decl.Name == "" {
			continue
		}
		alias := im.decl.Alias
		if alias == "" {
			alias = im.decl.Name
		}
		if alias != qualifier {
			continue
		}
		if found {
			return GraphTarget{}, false
		}
		found, target, name = true, im.module, im.decl.Name
	}
	if !found || target.Origin != OriginEditor {
		return GraphTarget{}, false
	}
	for _, idx := range r.entries[declKey{KindGraph, name}] {
		s := r.symbols[idx]
		if s.ID.Module != target {
			continue
		}
		if info, ok := r.infoOf(s.ID); ok && info.DeclareGraphDecl {
			return GraphTarget{Module: target, Graph: s.ID, Static: info.Static, Self: target == from}, true
		}
	}
	return GraphTarget{}, false
}

func (r *Registry) graphNamed(mod Module, name string, instance bool) (SymbolID, bool) {
	// Entries are name-indexed at Build; iterate only the
	// candidates with this name (profile: full-symbol scans
	// per graph reference were a top checker cost).
	for _, idx := range r.entries[declKey{KindGraph, name}] {
		s := &r.symbols[idx]
		if s.ID.Owner != "" || s.ID.Module != mod {
			continue
		}
		d, ok := r.declOf(s.ID).(*ast.GraphDecl)
		if ok && d.Static != instance {
			return s.ID, true
		}
	}
	if r.entries != nil {
		return SymbolID{}, false
	}
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Kind != KindGraph || s.ID.Name != name || s.ID.Module != mod {
			continue
		}
		d, ok := r.declOf(s.ID).(*ast.GraphDecl)
		if ok && d.Static != instance {
			return s.ID, true
		}
	}
	return SymbolID{}, false
}

// resolveGraphTypeArg resolves a graph name in entity-argument
// position (entity<Graph>, postfix e<Graph>): the graph in the
// same module, or through an import alias to a project.fcg —
// instance tried before static (typid.go entityInnerSource
// graphImport loop). The alias need not equal the graph name.
func (r *Registry) resolveGraphTypeArg(from Module, dt ast.DomainType) (TypeHandle, bool) {
	if dt.Qualifier != "" || dt.Type.Kind != ast.TypeNamed {
		return TypeHandle{}, false
	}
	name := dt.Type.Name
	for _, instance := range []bool{true, false} {
		if gid, ok := r.graphNamed(from, name, instance); ok {
			return NamedType(gid), true
		}
		if tgt, ok := r.ResolveGraphImport(from, "", name, instance, false); ok {
			return NamedType(tgt.Graph), true
		}
	}
	return TypeHandle{}, false
}

// ResolveGraphRef resolves a bare graph name as a value: instance
// graphs type as ScriptID, static
// graphs as StaticScriptID; instance is tried first.
func (r *Registry) ResolveGraphRef(from Module, owner, qualifier string, shadowed bool) (GraphTarget, TypeHandle, bool) {
	if tgt, ok := r.ResolveGraphImport(from, owner, qualifier, true, shadowed); ok {
		return tgt, ScalarType(dialect.BuiltinScriptID), true
	}
	if tgt, ok := r.ResolveGraphImport(from, owner, qualifier, false, shadowed); ok {
		return tgt, ScalarType(dialect.BuiltinStaticScriptID), true
	}
	return GraphTarget{}, TypeHandle{}, false
}

// ProjectCandidates returns the call candidates named name in
// the target graph, in declaration order.
func (r *Registry) ProjectCandidates(target GraphTarget, name string) []Candidate {
	var out []Candidate
	for _, m := range r.MembersOf(target.Graph) {
		if m.ID.Kind != KindFunc || m.ID.Name != name {
			continue
		}
		cand, ok := r.CandidateFromDecl(m.ID)
		if !ok {
			continue
		}
		cand.Module = target.Module.Path
		if cand.Platform == PlatformAny {
			if info, ok := r.infoOf(target.Graph); ok && target.Graph.Kind == KindGraph {
				cand.Platform = info.Platform
			}
		}
		out = append(out, cand)
	}
	return out
}
