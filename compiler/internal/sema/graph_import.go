package sema

import (
	"path/filepath"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Graph reference resolution ports V1 bind/project_calls.go
// (audit 15.1) and bind/editor_graphs.go (15.27) over the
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
// instance wants a non-static graph, static wants a static one
// (V1 graphImport's IsStatic != instance test).
func (r *Registry) graphInModule(mod Module, instance bool) (SymbolID, bool) {
	if r.graphFirst != nil {
		id, ok := r.graphFirst[graphFirstKey{mod: mod, instance: instance}]
		return id, ok
	}
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Kind != KindGraph || s.ID.Owner != "" || moduleOf(s.ID) != mod {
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

// ResolveGraphImport resolves a qualifier to a graph in the
// target module. Rules (V1 graphImport): empty qualifier
// fails; a shadowed local qualifier fails for static lookups;
// the owner graph itself resolves in-file; otherwise the
// qualifier must be the alias of exactly one library import
// (part imports with Ident set never qualify) whose target is
// a project .fcg file.
func (r *Registry) ResolveGraphImport(from Module, owner, qualifier string, instance, shadowed bool) (GraphTarget, bool) {
	if qualifier == "" {
		return GraphTarget{}, false
	}
	if !instance && shadowed {
		return GraphTarget{}, false
	}
	if owner != "" && qualifier == owner {
		if gid, ok := r.graphNamed(from, qualifier, instance); ok {
			return GraphTarget{Module: from, Graph: gid, Static: !instance, Self: true}, true
		}
		return GraphTarget{}, false
	}
	var target Module
	found := false
	for _, im := range r.imports[from] {
		if im.decl.Alias != qualifier {
			continue
		}
		if found || im.decl.Name != "" {
			return GraphTarget{}, false
		}
		target = im.module
		found = true
		if target.Origin != OriginProject || filepath.Ext(target.Path) != ".fcg" {
			return GraphTarget{}, false
		}
	}
	if !found {
		return GraphTarget{}, false
	}
	gid, ok := r.graphInModule(target, instance)
	if !ok {
		return GraphTarget{}, false
	}
	return GraphTarget{Module: target, Graph: gid, Static: !instance, Self: target == from}, true
}

// ResolvePartImportGraph resolves a qualifier bound by exactly
// one part import (`import Name as Alias from "Lib.fcc"`, alias
// defaulting to Name) to the declare graph it names in an
// editor-tier module (V1 bindEditorGraphField): duplicated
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
		if moduleOf(s.ID) != target {
			continue
		}
		if d, ok := r.declOf(s.ID).(*ast.DeclareGraphDecl); ok {
			return GraphTarget{Module: target, Graph: s.ID, Static: d.Static, Self: target == from}, true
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
		if s.ID.Owner != "" || moduleOf(s.ID) != mod {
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
		if s.ID.Kind != KindGraph || s.ID.Name != name || moduleOf(s.ID) != mod {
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
// same module, or through an import alias to a project .fcg —
// instance tried before static (V1 typid.go entityInnerSource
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

// ResolveGraphRef resolves a bare graph name as a value
// (V1 bindGraphRef): instance graphs type as ScriptID, static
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

// Selector is a project selector as written: an alias
// qualifier, or an entity<Domain> domain with its receiver.
type Selector struct {
	Qualifier    string
	Domain       *ast.DomainType
	Receiver     CastValue
	HasReceiver  bool
	GlobalEntity bool
}

func (s Selector) qualifierText() string {
	if s.Domain == nil {
		return s.Qualifier
	}
	if s.Domain.Qualifier != "" {
		return s.Domain.Qualifier + "." + s.Domain.Type.Name
	}
	return s.Domain.Type.Name
}

func isEntityReceiver(v CastValue) bool {
	if c, ok := scalarCarrierOf(v.Type); ok {
		return c == dialect.BuiltinEntity
	}
	p, ok := v.Type.Payload.(*GenericTypePayload)
	return ok && v.Type.Class == TypeGeneric && p.Family == dialect.FamilyEntity
}

// resolveGraphProjection resolves a selector to its graph:
// a receiver projects to the instance graph, no receiver to
// the static one; a globalEntity receiver falls back to the
// static graph when no instance graph matches (V1
// graphProjection). Domain selectors require an entity
// receiver.
func (r *Registry) resolveGraphProjection(from Module, owner string, sel Selector, shadowed bool) (GraphTarget, bool) {
	if sel.Domain != nil && (!sel.HasReceiver || !isEntityReceiver(sel.Receiver)) {
		return GraphTarget{}, false
	}
	q := sel.qualifierText()
	tgt, ok := r.ResolveGraphImport(from, owner, q, sel.HasReceiver, shadowed)
	if !ok && sel.HasReceiver && sel.GlobalEntity {
		return r.ResolveGraphImport(from, owner, q, false, shadowed)
	}
	return tgt, ok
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
			if gd, ok := r.declOf(target.Graph).(*ast.GraphDecl); ok {
				cand.Platform = GraphPlatform(gd.Decorators)
			}
		}
		out = append(out, cand)
	}
	return out
}
