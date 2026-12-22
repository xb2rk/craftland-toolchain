package compiler

import (
	"encoding/json"
	"fmt"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

type editorGraphSymbol struct {
	Name  string
	ID    json.RawMessage
	Props []struct {
		Name string
		ID   json.RawMessage
	}
}

type editorGraphField struct {
	id, typ string
}

type editorGraph struct {
	id, library string
	fields      map[string]editorGraphField
	fieldIDs    map[string]bool
}

// EditorGen serializes external registration IDs separately from the
// exported names and types in its FCC. Pair each field by declaration.
func (e *editorSnapshot) pairGraphDeclarations(library string, declarations map[string]syntax.Decl, symbols []editorGraphSymbol) error {
	for _, symbol := range symbols {
		decl, declared := declarations[symbol.Name]
		if !declared {
			continue
		}
		var id string
		if json.Unmarshal(symbol.ID, &id) != nil || id == "" {
			continue
		}
		site := editorSymbolSite(library, symbol.Name)
		if e.graphs[site].id != "" || e.graphIDs[id].id != "" {
			return fmt.Errorf("ambiguous EditorGen registration for %s", symbol.Name)
		}
		memberIDs := map[string]string{}
		for _, member := range symbol.Props {
			var value string
			if json.Unmarshal(member.ID, &value) != nil || value == "" || member.Name == "" || memberIDs[member.Name] != "" {
				return fmt.Errorf("unpaired EditorGen property in %s", symbol.Name)
			}
			memberIDs[member.Name] = value
		}
		g := editorGraph{id: id, library: library, fields: map[string]editorGraphField{}, fieldIDs: map[string]bool{}}
		for _, field := range decl.Members {
			if field.Kind != "field" {
				continue
			}
			memberID := memberIDs[field.Name]
			if memberID == "" || field.TypeText == "" || g.fieldIDs[memberID] || g.fields[field.Name].id != "" {
				return fmt.Errorf("unpaired EditorGen property %s.%s", symbol.Name, field.Name)
			}
			g.fields[field.Name] = editorGraphField{id: memberID, typ: field.TypeText}
			g.fieldIDs[memberID] = true
		}
		e.graphs[site] = g
		e.graphIDs[id] = g
	}
	return nil
}

func (c *graphCtx) bindEditorGraphField(local, name string) (editorGraph, editorGraphField, bool) {
	e := c.alloc.editor
	fi := c.idx.Files[c.file]
	if e == nil || fi == nil {
		return editorGraph{}, editorGraphField{}, false
	}
	if _, shadowed := c.value(local); shadowed {
		return editorGraph{}, editorGraphField{}, false
	}
	var picked editorGraph
	r := c.declarations()
	for _, im := range r.imports[r.sourceModule(c.file)] {
		if im.Ident == "" {
			continue
		}
		alias := im.Alias
		if alias == "" {
			alias = im.Ident
		}
		if alias != local {
			continue
		}
		g := e.graphs[editorSymbolSite(im.module.path, im.Ident)]
		if picked.id != "" || g.id == "" || im.module.origin != editorDeclaration {
			return editorGraph{}, editorGraphField{}, false
		}
		picked = g
	}
	field, ok := picked.fields[name]
	return picked, field, ok
}

func (b *bundleBuilder) validateEditorGraphLink(op uint64, target editorGraph, fieldID string, receiver *wire.Msg) error {
	host := wire.MsgFirst(receiver, wire.VarValueFieldFuncValue)
	hostOp, _ := wire.MsgVar(host, wire.FuncCallerFieldType)
	if op != opGetGraphField || !target.fieldIDs[fieldID] || hostOp != opGlobalEntity ||
		wire.MsgStr(host, wire.FuncCallerFieldName) != "Invoke GetGlobalEntity" || len(wire.MsgList(host, wire.FuncCallerFieldParams)) != 0 {
		return fmt.Errorf("invalid external graph field reference")
	}
	return nil
}
