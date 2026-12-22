package loader

import (
	"encoding/json"
	"fmt"

	"craftland/compiler/internal/syntax"
)

type EditorGraphSymbol struct {
	Name  string
	ID    json.RawMessage
	Props []struct {
		Name string
		ID   json.RawMessage
	}
}

type EditorGraphField struct {
	ID  string
	Typ string
}

type EditorGraph struct {
	ID       string
	Library  string
	Fields   map[string]EditorGraphField
	FieldIDs map[string]bool
}

// EditorGen serializes external registration IDs separately from the
// exported names and types in its FCC. Pair each field by declaration.
func (e *EditorSnapshot) pairGraphDeclarations(library string, declarations map[string]syntax.Decl, symbols []EditorGraphSymbol) error {
	for _, symbol := range symbols {
		decl, declared := declarations[symbol.Name]
		if !declared {
			continue
		}
		var id string
		if json.Unmarshal(symbol.ID, &id) != nil || id == "" {
			continue
		}
		site := SymbolSite(library, symbol.Name)
		if e.Graphs[site].ID != "" || e.GraphIDs[id].ID != "" {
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
		g := EditorGraph{ID: id, Library: library, Fields: map[string]EditorGraphField{}, FieldIDs: map[string]bool{}}
		for _, field := range decl.Members {
			if field.Kind != "field" {
				continue
			}
			memberID := memberIDs[field.Name]
			if memberID == "" || field.TypeText == "" || g.FieldIDs[memberID] || g.Fields[field.Name].ID != "" {
				return fmt.Errorf("unpaired EditorGen property %s.%s", symbol.Name, field.Name)
			}
			g.Fields[field.Name] = EditorGraphField{ID: memberID, Typ: field.TypeText}
			g.FieldIDs[memberID] = true
		}
		e.Graphs[site] = g
		e.GraphIDs[id] = g
	}
	return nil
}
