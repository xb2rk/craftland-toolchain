package bind

import (
	"fmt"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

// Stock uses the plain component ID for slots and parameter metadata.
// A function returning a component-qualified entity carries the ID of
// the corresponding entity type allocated within this generation.
func (c *GraphCtx) entityReturnClass(t syntax.SourceType, e *loader.EditorSnapshot) string {
	class, _ := c.entityReturnBinding(t, e)
	return class
}

func (c *GraphCtx) entityReturnBinding(t syntax.SourceType, e *loader.EditorSnapshot) (string, uint64) {
	owner, open := strings.CutPrefix(t.Text, "entity<")
	owner, close := strings.CutSuffix(owner, ">")
	if !open || !close {
		return "", 0
	}
	if decl, ok := c.visibleDeclAt(t.File, "component", owner); ok {
		var id uint64
		if c.Alloc != nil {
			id = c.Alloc.Types[decl.Name]
		}
		return "runtime:entity:" + decl.File + "#" + decl.Name, id
	}
	qualifier, name := QualifiedDeclaration(owner)
	var id uint64
	if qualifier == "" {
		if c.BS.Components[name] {
			id = c.BS.TypesByName[name]
		} else if e != nil {
			id = e.Components[name]
		}
	} else {
		r := c.Declarations()
		if d, ok := r.External(t.File, BuiltinDeclaration, "component", owner, false); ok {
			id = c.BS.ComponentMirror[d.File][name].ID
		} else if e != nil {
			if _, ok := r.External(t.File, EditorDeclaration, "component", owner, false); ok {
				id = e.Components[name]
			}
		}
	}
	if id == 0 {
		return "", 0
	}
	switch name {
	case "Entity":
		return "runtime:thisEntity", id
	case "Global":
		return "runtime:globalEntity", id
	}
	return "runtime:entity:" + strconv.FormatUint(id, 10), id
}

// A declared return and a caller share the type projection. Their respective
// no-result markers differ, and discarding a result preserves its type.
func (c *GraphCtx) callableReturnID(result syntax.SourceType, noResult uint64) uint64 {
	if result.Text == "" {
		return noResult
	}
	return c.returnTypeID(result)
}

func (c *GraphCtx) returnTypeID(t syntax.SourceType) uint64 {
	file, typ := t.File, t.Text
	if typ == "Property" {
		return c.BS.TypesByName[typ]
	}
	if _, id := c.projectEnumType(file, typ); id != 0 {
		return id
	}
	if c.Editor != nil {
		if id := c.Editor.Types[typ]; c.Editor.EnumTypes[id] == typ && id != 0 {
			return id
		}
		if key := c.entityReturnClass(t, c.Editor); key != "" {
			return c.internType(key, "entity", nil)
		}
		if key := c.FunctionResultClass(t); key != "" {
			return c.internType(key, "func", nil)
		}
	}
	if c.builtinEnumStorage(file, typ) != 0 {
		if d, ok := c.Declarations().External(file, BuiltinDeclaration, "enum", typ, true); ok {
			id := c.BS.EnumsByFile[d.File][d.Name]
			if id != 0 {
				return id
			}
		}
	}
	return c.storageTypeIDFor(file, t)
}

type builtinReturnKey struct {
	id   uint64
	name string
}

// Use stock function declaration sites and paired builtin declarations as
// independent witnesses. A conflicting raw ID leaves the corpus gate red.
func BindStockReturnTypes(graphs map[string]*wire.Msg, idx *Index, bs *loader.BuiltinSymbol, e *loader.EditorSnapshot, ids Bindings) error {
	ctx := GraphCtx{Idx: idx, Opcodes: idx.opcodes(), Carriers: idx.Carriers, BS: bs}
	classOf := func(typ syntax.SourceType) string {
		if key := ctx.entityReturnClass(typ, e); key != "" {
			return key
		}
		return ctx.FunctionResultClass(typ)
	}
	callTypes := map[builtinReturnKey]string{}
	conflicts := map[builtinReturnKey]bool{}
	for _, group := range bs.Callables {
		for _, f := range group {
			key := builtinReturnKey{f.APIID, "Invoke " + f.Name}
			class := classOf(syntax.SourceType{Text: f.Result, File: f.File, Node: f.ResultType})
			if old, seen := callTypes[key]; seen && old != class {
				conflicts[key] = true
			}
			callTypes[key] = class
		}
	}
	seen := map[string]uint64{}
	record := func(class string, f *wire.Msg) error {
		if class == "" {
			return nil
		}
		id, ok := wire.MsgVar(f, wire.FuncCallerFieldReturnType)
		if !ok || id == RetVoid || id == RetSub {
			return nil
		}
		if id <= e.Profile.Symbol.Seed || (seen[class] != 0 && seen[class] != id) {
			return fmt.Errorf("conflicting return-type witness %s=%d", class, id)
		}
		seen[class] = id
		return BindKey(ids, FuncDerivedBindingKey(class), id)
	}
	for file, graph := range graphs {
		fi := idx.Files[strings.TrimPrefix(file, "Assets/")]
		if fi == nil {
			continue
		}
		functions := map[string]*wire.Msg{}
		for _, f := range wire.MsgList(graph, wire.GraphFieldFunctions) {
			functions[wire.MsgStr(f, wire.FuncCallerFieldID)] = f
		}
		for _, d := range fi.Decls {
			for _, m := range d.Members {
				if m.Kind != "func" {
					continue
				}
				pos := fmt.Sprintf("%s:%d:%d", displayPath(fi.Path), m.Line, m.Col)
				f := functions[pos]
				if wire.MsgStr(f, wire.FuncCallerFieldName) == m.Name {
					if err := record(classOf(syntax.SourceType{Text: m.Result, File: fi.Path, Node: m.ResultNode}), f); err != nil {
						return err
					}
				}
			}
		}
		if err := WalkCallers(graph, "Graph", func(f *wire.Msg) error {
			op, _ := wire.MsgVar(f, wire.FuncCallerFieldType)
			key := builtinReturnKey{op, wire.MsgStr(f, wire.FuncCallerFieldName)}
			if conflicts[key] {
				return nil
			}
			return record(callTypes[key], f)
		}); err != nil {
			return err
		}
	}
	return nil
}
