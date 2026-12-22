package bind

import (
	"strings"

	"craftland/compiler/internal/carrier"
	"craftland/compiler/internal/syntax"
)

// TypeIDOfSource resolves a carried syntax.SourceType: derived shapes
// key by spelling, collections and entity<...> are recognized from the
// parsed node when present, and everything else goes through the
// scoped namedTypeID lookup in baseTypeIDOf. Moved from emitCtx in
// V2-3e-3b: emit keeps a thin delegating wrapper.
func (c *GraphCtx) TypeIDOfSource(t syntax.SourceType) uint64 {
	return c.typeIDOfSourceAt(c.File, t)
}

func (c *GraphCtx) typeIDOfSourceAt(file string, t syntax.SourceType) uint64 {
	text := strings.TrimSpace(t.Text)
	if text == "" {
		c.unresAt(file, "<empty-type>")
		return 0
	}
	if id, ok := c.derivedTypeOf(text, map[string]bool{}, file); ok {
		return id
	}
	if t.Node != nil {
		if _, isFunc := c.functionSignature(t); isFunc {
			// Stock interns a derived func shape ID for every
			// func-typed position (fields, params, locals); intern
			// on demand during the symbol phase, fall back to the
			// FuncPoint carrier only after freeze on a miss.
			if class := c.FunctionResultClass(t); class != "" {
				if old, ok := c.Alloc.DerivedTable()[class]; ok {
					return old.ID
				}
				if id := c.Alloc.InternType(class, "func", nil); id != 0 {
					return id
				}
			}
			return c.BS.TypesByName["FuncPoint"]
		}
		if family, _, _, isCollection := t.Collection(); isCollection {
			if id, ok := c.BS.TypesByName[text]; ok {
				return id
			}
			return c.BS.TypesByName[family]
		}
		if inner := entityInnerSource(t); inner.Text != "" {
			for _, instance := range []bool{true, false} {
				if fi, decl, _, ok := c.graphImport(inner.Text, instance); ok && decl != nil {
					return c.Alloc.InternType("runtime:entity:"+fi.Path+"#"+decl.Name, "entity", nil)
				}
			}
			return c.typeIDOfSourceAt(file, inner)
		}
	}
	// Node-less structural spellings (derived parts, erased intrinsic
	// forms, EditorGen carrier names) are data-derived, not source
	// text: handle their shape here so baseTypeIDOf stays scoped-only.
	if strings.HasPrefix(text, "entity<") && strings.HasSuffix(text, ">") {
		inner := syntax.SourceType{Text: strings.TrimSpace(text[len("entity<") : len(text)-1]), File: t.File}
		for _, instance := range []bool{true, false} {
			if fi, decl, _, ok := c.graphImport(inner.Text, instance); ok && decl != nil {
				return c.Alloc.InternType("runtime:entity:"+fi.Path+"#"+decl.Name, "entity", nil)
			}
		}
		return c.typeIDOfSourceAt(file, inner)
	}
	if strings.HasPrefix(text, "List<") || strings.HasPrefix(text, "Map<") {
		if id, ok := c.BS.TypesByName[text]; ok {
			return id
		}
		family, _, _, _ := syntax.CollectionTypes(text)
		return c.BS.TypesByName[family]
	}
	return c.baseTypeIDOf(file, text)
}

func entityInnerSource(t syntax.SourceType) syntax.SourceType {
	et := unwrapTo(t.Node, syntax.KindEntityT)
	if et == nil {
		return syntax.SourceType{}
	}
	if dt := findChild(et, syntax.KindDomainType); dt != nil {
		return syntax.TypeAt(dt, t.File)
	}
	return syntax.SourceType{}
}

func (c *GraphCtx) baseTypeIDOf(file, text string) uint64 {
	text = strings.TrimSpace(text)
	if text == "" {
		c.unresAt(file, "<empty-type>")
		return 0
	}
	if c.Idx != nil && file != "" {
		if id, ok := c.namedTypeID(file, text); ok {
			return id
		}
	}
	// No bare-name fallback: every context carries a declaration site,
	// so an unscoped name fails closed instead of being rescued by a
	// global name index (audit A-06).
	c.unresAt(file, "unresolved-type:"+text)
	return 0
}

func (c *GraphCtx) unresAt(file, what string) {
	if c.Unresolved == nil {
		c.Unresolved = map[string]bool{}
	}
	c.Unresolved[file+":"+what] = true
}

func (c *GraphCtx) recordDerived(key string) {
	if c.UsedDerived == nil {
		return
	}
	if t, ok := c.Alloc.DerivedTable()[key]; ok {
		c.UsedDerived[key] = t
	}
}

func (c *GraphCtx) derivedTypeOf(text string, path map[string]bool, file string) (uint64, bool) {
	if c.Alloc.DerivedTable() == nil {
		return 0, false
	}
	shape, ok := FindTypeShape(c.SyntaxIndex(), CleanType(text))
	if !ok {
		return 0, false
	}
	if shape.Kind == "tuple" && c.Editor != nil && c.Editor.Contract.TupleAssembly {
		return c.Alloc.Types[shape.Name], true
	}
	if id := c.Alloc.DerivedTable()[shape.Key].ID; id != 0 {
		c.recordDerived(shape.Key)
		return id, true
	}
	if path[shape.Key] {
		c.unresAt(file, "recursive type "+text)
		return 0, true
	}
	path[shape.Key] = true
	defer delete(path, shape.Key)
	var parts []uint64
	for _, part := range shape.Parts {
		id, ok := c.derivedTypeOf(part, path, file)
		if !ok {
			id = c.typeIDOfSourceAt(file, syntax.SourceType{Text: part, File: file})
		}
		if id == 0 && part != "object" {
			c.unresAt(file, "unresolved type member "+part)
			return 0, true
		}
		parts = append(parts, id)
	}
	if c.Editor != nil && c.Editor.Contract.TupleAssembly {
		if family := AssemblyGenericFamily[shape.Kind]; family != 0 && AllObjectTypes(parts) {
			return family, true
		}
	}
	id := c.Alloc.InternType(shape.Key, shape.Kind, parts)
	if id != 0 {
		c.recordDerived(shape.Key)
	}
	return id, true
}

// AssemblyGenericFamily maps erased generic family names to their
// pinned assembly family IDs (shared with emit; see tuple assembly).
var AssemblyGenericFamily = map[string]uint64{"List": 1, "Map": 216}

var _ = carrier.PinString
