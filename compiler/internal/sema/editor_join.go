package sema

import (
	"strconv"
	"strings"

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
	text string
	base TypeHandle
}

// joinEditorTables pairs every snapshot editor graph/enum
// with its declaration. Graphs without a registration ID and
// enums without a matching editor declaration are skipped
// (they can never resolve, exactly as the on-demand joins
// behaved). Field/element types resolve through the registry
// now that imports are indexed.
func (r *Registry) joinEditorTables(ed *toolchain.EditorSnapshot) {
	r.editorGraphs = map[string]joinedEditorGraph{}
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
		joined := joinedEditorGraph{
			id: g.ID, library: g.Library, graph: graphName,
			fields: make(map[string]joinedEditorField, len(g.FieldIDs)),
		}
		for fieldName, fid := range g.FieldIDs {
			t, tok := r.editorDeclareGraphFieldType(mod, graphName, fieldName)
			joined.fields[fieldName] = joinedEditorField{id: fid, typ: t, hasType: tok}
		}
		r.editorGraphs[site] = joined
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
		base, ok := r.enumBaseHandle(d, moduleOf(id))
		if !ok {
			continue
		}
		joined := make(map[string]joinedEditorEnumItem, len(members))
		for memberName, v := range members {
			text := strconv.FormatInt(v.Integer, 10)
			if v.IsString {
				text = strconv.Quote(v.Str)
			}
			joined[memberName] = joinedEditorEnumItem{text: text, base: base}
		}
		r.editorEnums[id] = joined
	}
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
		Base: item.base, Text: item.text,
	}, true
}
