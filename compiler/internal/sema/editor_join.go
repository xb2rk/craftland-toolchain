package sema

import (
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/toolchain"
)

// Pattern C: the editor snapshot × declaration join happens
// once, at Registry.Build. Snapshot registration IDs (graph
// fields) and snapshot enum values are paired with the typed
// handles/semantics of the editor declarations they belong
// to; afterwards every editor lookup in the checker/emitter
// is a pure map hit. The toolchain package owns parsing and
// pinning the snapshot bytes; this file owns the join.

type joinedEditorField struct {
	id      string
	typ     TypeHandle
	hasType bool
}

type joinedEditorGraph struct {
	id      string
	library string
	graph   string
	fields  map[string]joinedEditorField
}

type joinedEditorEnumItem struct {
	// value is built typed at join time from the snapshot's
	// already-typed EditorEnumValue (Phase 8R Increment 4);
	// emit never re-parses a rendered spelling.
	value dialect.LiteralValue
	base  TypeHandle
}

// joinEditorTables pairs every snapshot editor graph/enum
// with its declaration. Graphs without a registration ID and
// enums without a matching editor declaration are skipped
// (they can never resolve, exactly as the on-demand joins
// behaved). Field/element types resolve through the registry
// now that imports are indexed.
func (r *Registry) joinEditorTables(ed *toolchain.EditorSnapshot) {
	r.editorGraphs = map[SymbolID]joinedEditorGraph{}
	r.editorEnums = map[SymbolID]map[string]joinedEditorEnumItem{}
	r.joinEditorWireIDs(ed)
	if ed == nil {
		return
	}
	for site, g := range ed.Graphs {
		if g.ID == "" {
			continue
		}
		libPath, graphName, _ := strings.Cut(site, "\x00")
		mod := Module{Origin: OriginEditor, Path: libPath}
		// Key by the declare-graph symbol identity: checker and
		// emit both arrive with that identity (member refs carry
		// the target), never with an alias spelling to re-derive.
		var target SymbolID
		found := false
		for _, idx := range r.entries[declKey{KindGraph, graphName}] {
			if moduleOf(r.symbols[idx].ID) == mod {
				target = r.symbols[idx].ID
				found = true
				break
			}
		}
		if !found {
			continue
		}
		joined := joinedEditorGraph{
			id: g.ID, library: g.Library, graph: graphName,
			fields: make(map[string]joinedEditorField, len(g.FieldIDs)),
		}
		for fieldName, fid := range g.FieldIDs {
			t, tok := r.GraphFieldType(GraphTarget{Module: mod, Graph: target}, fieldName)
			joined.fields[fieldName] = joinedEditorField{id: fid, typ: t, hasType: tok}
		}
		r.editorGraphs[target] = joined
	}
	for site, members := range ed.Enums {
		libPath, enumName, _ := strings.Cut(site, "\x00")
		mod := Module{Origin: OriginEditor, Path: libPath}
		var id SymbolID
		found := false
		for _, idx := range r.entries[declKey{KindEnum, enumName}] {
			if moduleOf(r.symbols[idx].ID) == mod {
				id = r.symbols[idx].ID
				found = true
				break
			}
		}
		if !found {
			continue
		}
		d, ok := r.declOf(id).(*ast.EnumDecl)
		if !ok {
			continue
		}
		base, ok := r.editorEnumJoinBase(d, moduleOf(id), members)
		if !ok {
			continue
		}
		joined := make(map[string]joinedEditorEnumItem, len(members))
		for memberName, v := range members {
			value := dialect.LiteralValue{Kind: dialect.LitInt, I64: v.Integer, I64OK: true}
			if v.IsString {
				value = dialect.LiteralValue{Kind: dialect.LitString, Str: v.Str}
			}
			joined[memberName] = joinedEditorEnumItem{value: value, base: base}
		}
		r.editorEnums[id] = joined
	}
}

// editorEnumJoinBase picks the storage base for a snapshot-
// joined editor enum: the declaration's [element T] when
// present; else the carrier voted by literal members in the
// declaration; else (bare editor members carry no literals)
// the carrier voted by the snapshot values themselves —
// string-valued editor enums (e.g. scene-node keys holding
// "/204/..." IDs) stay string-backed instead of defaulting
// to int against their own quoted text.
func (r *Registry) editorEnumJoinBase(d *ast.EnumDecl, from Module, members map[string]toolchain.EditorEnumValue) (TypeHandle, bool) {
	if enumElementDecorator(d) != nil {
		return r.enumBaseHandle(d, from)
	}
	for _, m := range d.Members {
		if m.Value != nil {
			return r.enumBaseHandle(d, from)
		}
	}
	var carrier dialect.BuiltinType
	for _, v := range members {
		c := dialect.BuiltinInt
		if v.IsString {
			c = dialect.BuiltinString
		}
		if carrier == 0 {
			carrier = c
		} else if carrier != c {
			return TypeHandle{}, false
		}
	}
	if carrier == 0 {
		carrier = dialect.BuiltinInt
	}
	return ScalarType(carrier), true
}

// ResolveEditorEnumItem resolves an editor enum member from
// the Build-time join. A visible project enum of the same
// name wins (V1 Alloc.Types guard).
func (r *Registry) ResolveEditorEnumItem(from Module, typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	if shadowed {
		return ResolvedEnumItem{}, false
	}
	if res := r.Resolve(from, OriginProject, KindEnum, typeName, false); res.Status == LookupFound {
		return ResolvedEnumItem{}, false
	}
	res := r.Resolve(from, OriginEditor, KindEnum, typeName, false)
	if res.Status != LookupFound {
		return ResolvedEnumItem{}, false
	}
	item, ok := r.editorEnums[res.Symbol.ID][member]
	if !ok {
		return ResolvedEnumItem{}, false
	}
	return ResolvedEnumItem{
		Enum: res.Symbol.ID, Name: member,
		Base: item.base, Value: item.value,
	}, true
}
