package sema

import (
	"path/filepath"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/toolchain"
)

// Graph reference resolution ports V1 bind/project_calls.go
// (audit 15.1) and bind/editor_graphs.go (15.27) over the
// registry: qualifier imports to graph declarations with
// instance/static projection, alias and entity<Domain>
// selectors, graph field typing, project call candidates,
// editor graph fields via the toolchain snapshot, and graph
// field write modes. Graph registration IDs (stock blob IDs)
// join at assembly; targets here are registry identities.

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

func (r *Registry) graphNamed(mod Module, name string, instance bool) (SymbolID, bool) {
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
	return ok && v.Type.Class == TypeGeneric && p.Family == "entity"
}

// ResolveGraphProjection resolves a selector to its graph:
// a receiver projects to the instance graph, no receiver to
// the static one; a globalEntity receiver falls back to the
// static graph when no instance graph matches (V1
// graphProjection). Domain selectors require an entity
// receiver.
func (r *Registry) ResolveGraphProjection(from Module, owner string, sel Selector, shadowed bool) (GraphTarget, bool) {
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

// GraphFieldType resolves a declared graph field's type from
// the target graph. Duplicate field names reject; fields
// written without a type fail here (initializer inference is
// the expression checker family's job, recorded in the row).
// Declare graphs (EditorGenLib) carry their property types
// in source: DeclarePropDecl members resolve the same way.
func (r *Registry) GraphFieldType(target GraphTarget, name string) (TypeHandle, bool) {
	if d, ok := r.declOf(target.Graph).(*ast.DeclareGraphDecl); ok {
		var found TypeHandle
		seen := false
		for _, m := range d.Body {
			p, ok := m.(*ast.DeclarePropDecl)
			if !ok || p.Name != name {
				continue
			}
			if seen {
				return TypeHandle{}, false
			}
			seen = true
			h, ok := r.ResolveType(target.Module, p.Type)
			if !ok {
				return TypeHandle{}, false
			}
			found = h
		}
		return found, seen
	}
	d, ok := r.declOf(target.Graph).(*ast.GraphDecl)
	if !ok {
		return TypeHandle{}, false
	}
	var found TypeHandle
	seen := false
	for i := range d.Body {
		f, ok := d.Body[i].(*ast.FieldDecl)
		if !ok || f.Name != name {
			continue
		}
		if seen {
			return TypeHandle{}, false
		}
		seen = true
		if f.Type == nil {
			return TypeHandle{}, false
		}
		h, ok := r.ResolveType(target.Module, *f.Type)
		if !ok {
			return TypeHandle{}, false
		}
		found = h
	}
	return found, seen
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
		out = append(out, cand)
	}
	return out
}

// EditorGraphField is one resolved editor graph field identity
// (snapshot registration IDs). Type is joined by the resolver
// return, not stored here (no struct bloat; Pattern C).
type EditorGraphField struct {
	GraphID string
	FieldID string
	Library string
	Graph   string
}

// ResolveEditorGraphField resolves a field of an editor graph
// imported by part import (V1 bindEditorGraphField): the
// local name matches the import's alias (or its Ident when no
// alias), the snapshot must carry exactly one such graph, and
// the field must be registered. The field type is joined from
// the editor declare-graph decl when available (single join).
func (r *Registry) ResolveEditorGraphField(ed *toolchain.EditorSnapshot, from Module, local, field string) (EditorGraphField, TypeHandle, bool) {
	if ed == nil {
		return EditorGraphField{}, TypeHandle{}, false
	}
	var picked *toolchain.EditorGraph
	var pickedSite string
	var pickedMod Module
	for _, im := range r.imports[from] {
		if im.decl.Name == "" {
			continue
		}
		alias := im.decl.Alias
		if alias == "" {
			alias = im.decl.Name
		}
		if alias != local {
			continue
		}
		if im.module.Origin != OriginEditor {
			return EditorGraphField{}, TypeHandle{}, false
		}
		site := im.module.Path + "\x00" + im.decl.Name
		g, ok := ed.Graphs[site]
		if picked != nil || !ok || g.ID == "" {
			return EditorGraphField{}, TypeHandle{}, false
		}
		gg := g
		picked = &gg
		pickedSite = site
		pickedMod = im.module
	}
	if picked == nil {
		return EditorGraphField{}, TypeHandle{}, false
	}
	fid, ok := picked.FieldIDs[field]
	if !ok || fid == "" {
		return EditorGraphField{}, TypeHandle{}, false
	}
	_, graphName, _ := strings.Cut(pickedSite, "\x00")
	out := EditorGraphField{
		GraphID: picked.ID, FieldID: fid,
		Library: picked.Library, Graph: graphName,
	}
	t, _ := r.editorDeclareGraphFieldType(pickedMod, graphName, field)
	return out, t, true
}

func (r *Registry) editorDeclareGraphFieldType(mod Module, graph, field string) (TypeHandle, bool) {
	// Editor declare graphs are registered as graph declarations
	// in the editor module; find by name.
	for _, idx := range r.entries[declKey{KindGraph, graph}] {
		s := r.symbols[idx]
		if moduleOf(s.ID) != mod {
			continue
		}
		return r.GraphFieldType(GraphTarget{Module: mod, Graph: s.ID}, field)
	}
	// Declare graphs may be indexed under their actual kind/name;
	// scan module symbols as fallback.
	for i := range r.symbols {
		s := &r.symbols[i]
		if s.ID.Owner != "" || s.ID.Name != graph || moduleOf(s.ID) != mod {
			continue
		}
		if s.ID.Kind != KindGraph {
			continue
		}
		return r.GraphFieldType(GraphTarget{Module: mod, Graph: s.ID}, field)
	}
	return TypeHandle{}, false
}

// GraphFieldWriteOK reports whether writing value to a graph
// field under assignment (plain or compound by op) is legal:
// editor-external fields are never writable from project code
// (V1 lowerGraphFieldWrite); plain writes need assignability;
// compound writes additionally need a valid property
// assignment mode for the field type (V1
// propertyAssignmentMode) and a typechecking compound result.
func (r *Registry) GraphFieldWriteOK(fieldType TypeHandle, value CastValue, op ast.BinaryOp, compound bool, external bool) bool {
	if external {
		return false
	}
	if value.Form.Kind == FormNil && !compound {
		return r.NilAssignable(fieldType)
	}
	if !value.Type.Valid() {
		return false
	}
	if !compound {
		return r.Assignable(fieldType, value.Type, false)
	}
	c, ok := scalarCarrierOf(fieldType)
	if !ok {
		return false
	}
	switch op {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod:
		switch c {
		case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat,
			dialect.BuiltinNumber, dialect.BuiltinBigFloat:
		default:
			return false
		}
	case ast.OpBitAnd, ast.OpBitOr, ast.OpBitXor, ast.OpShl, ast.OpShr:
		if c != dialect.BuiltinInt {
			return false
		}
	default:
		return false
	}
	result, ok := r.BinaryResultMode(op, RuntimeValue(fieldType), value, true)
	return ok && r.Assignable(fieldType, result, false)
}
