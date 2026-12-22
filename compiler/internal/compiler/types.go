package compiler

import (
	"craftland/compiler/internal/syntax"
	"encoding/json"
	"strings"
)

type typeShape struct {
	kind, key, name string
	parts           []string
}

func findTypeShape(idx *ProjectIndex, typ string) (typeShape, bool) {
	if family, key, elem, ok := syntax.CollectionTypes(typ); ok {
		parts := []string{cleanType(elem)}
		if family == "Map" {
			parts = append([]string{cleanType(key)}, parts...)
		}
		sig, _ := json.Marshal(parts)
		return typeShape{kind: family, key: family + string(sig), parts: parts}, true
	}
	if idx == nil {
		return typeShape{}, false
	}
	var tuple *syntax.Decl
	for _, fi := range idx.Files {
		for i, d := range fi.Decls {
			if d.Kind != "tuple" || d.Name != typ {
				continue
			}
			if tuple != nil {
				return typeShape{}, false
			}
			tuple = &fi.Decls[i]
		}
	}
	if tuple == nil {
		return typeShape{}, false
	}
	var fields [][2]string
	var parts []string
	for _, m := range tuple.Members {
		if m.Kind != "tuple-field" || m.Name == "" || m.TypeText == "" {
			return typeShape{}, false
		}
		parts = append(parts, cleanType(m.TypeText))
		fields = append(fields, [2]string{m.Name, parts[len(parts)-1]})
	}
	sig, _ := json.Marshal(fields)
	return typeShape{kind: "tuple", key: "tuple:" + tuple.Name + ":" + string(sig), name: tuple.Name, parts: parts}, true
}

func cleanType(s string) string { return strings.Join(strings.Fields(s), "") }

func (c *emitCtx) derivedTypeOf(text string, path map[string]bool) (uint64, bool) {
	if c.alloc.DerivedTable() == nil {
		return 0, false
	}
	shape, ok := findTypeShape(c.idx, cleanType(text))
	if !ok {
		return 0, false
	}
	if shape.kind == "tuple" && c.editor != nil && c.editor.Contract.TupleAssembly {
		return c.alloc.Types[shape.name], true
	}
	if id := c.alloc.DerivedTable()[shape.key].ID; id != 0 {
		c.recordDerived(shape.key)
		return id, true
	}
	if path[shape.key] {
		c.unres("recursive type " + text)
		return 0, true
	}
	path[shape.key] = true
	defer delete(path, shape.key)
	var parts []uint64
	for _, part := range shape.parts {
		id, ok := c.derivedTypeOf(part, path)
		if !ok {
			id = c.typeIDOfSource(syntax.SourceType{Text: part, File: c.file})
		}
		if id == 0 && part != "object" {
			c.unres("unresolved type member " + part)
			return 0, true
		}
		parts = append(parts, id)
	}
	if c.editor != nil && c.editor.Contract.TupleAssembly {
		if family := assemblyGenericFamily[shape.kind]; family != 0 && allObjectTypes(parts) {
			return family, true
		}
	}
	id := c.alloc.InternType(shape.key, shape.kind, parts)
	if id != 0 {
		c.recordDerived(shape.key)
	}
	return id, true
}

// internType routes graph-scope type requests through a per-graph derived
// witness map so a successful lowering can be persisted in the L2 cache.
func (c *graphCtx) internType(key, kind string, parts []uint64) uint64 {
	id := c.alloc.InternType(key, kind, parts)
	if id != 0 && c.usedDerived != nil {
		if t, ok := c.alloc.DerivedTable()[key]; ok {
			c.usedDerived[key] = t
		}
	}
	return id
}
