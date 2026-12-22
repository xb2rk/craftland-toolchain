package bind

import (
	"encoding/json"
	"strings"

	"craftland/compiler/internal/syntax"
)

type TypeShape struct {
	Kind, Key, Name string
	Parts           []string
}

func FindTypeShape(idx *syntax.ProjectIndex, typ string) (TypeShape, bool) {
	if family, key, elem, ok := syntax.CollectionTypes(typ); ok {
		parts := []string{CleanType(elem)}
		if family == "Map" {
			parts = append([]string{CleanType(key)}, parts...)
		}
		sig, _ := json.Marshal(parts)
		return TypeShape{Kind: family, Key: family + string(sig), Parts: parts}, true
	}
	if idx == nil {
		return TypeShape{}, false
	}
	var tuple *syntax.Decl
	for _, fi := range idx.Files {
		for i, d := range fi.Decls {
			if d.Kind != "tuple" || d.Name != typ {
				continue
			}
			if tuple != nil {
				return TypeShape{}, false
			}
			tuple = &fi.Decls[i]
		}
	}
	if tuple == nil {
		return TypeShape{}, false
	}
	var fields [][2]string
	var parts []string
	for _, m := range tuple.Members {
		if m.Kind != "tuple-field" || m.Name == "" || m.TypeText == "" {
			return TypeShape{}, false
		}
		parts = append(parts, CleanType(m.TypeText))
		fields = append(fields, [2]string{m.Name, parts[len(parts)-1]})
	}
	sig, _ := json.Marshal(fields)
	return TypeShape{Kind: "tuple", Key: "tuple:" + tuple.Name + ":" + string(sig), Name: tuple.Name, Parts: parts}, true
}

func CleanType(s string) string { return strings.Join(strings.Fields(s), "") }

// internType routes graph-scope type requests through a per-graph derived
// witness map so a successful lowering can be persisted in the L2 cache.
func (c *GraphCtx) internType(key, kind string, parts []uint64) uint64 {
	id := c.Alloc.InternType(key, kind, parts)
	if id != 0 && c.UsedDerived != nil {
		if t, ok := c.Alloc.DerivedTable()[key]; ok {
			c.UsedDerived[key] = t
		}
	}
	return id
}
