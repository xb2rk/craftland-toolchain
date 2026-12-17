package compiler

import (
	"fmt"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

// Stock uses the plain component ID for slots and parameter metadata.
// A function returning a component-qualified entity carries the ID of
// the corresponding entity type allocated within this generation.
func entityReturnClass(typ string, bs *builtinSymbol, e *editorSnapshot) string {
	owner, open := strings.CutPrefix(typ, "entity<")
	owner, close := strings.CutSuffix(owner, ">")
	if !open || !close {
		return ""
	}
	var id uint64
	if bs.components[owner] {
		id = bs.TypesByName[owner]
	} else if e != nil {
		id = e.components[owner]
	}
	if id == 0 {
		return ""
	}
	switch owner {
	case "Entity":
		return "runtime:thisEntity"
	case "Global":
		return "runtime:globalEntity"
	}
	return "runtime:entity:" + strconv.FormatUint(id, 10)
}

func (c *graphCtx) returnTypeID(t sourceType) uint64 {
	file, typ := t.file, t.text
	if typ == "Property" {
		return c.bs.TypesByName[typ]
	}
	if _, id := c.projectEnumType(file, typ); id != 0 {
		return id
	}
	if c.alloc.editor != nil {
		if id := c.alloc.editor.types[typ]; c.alloc.editor.enumTypes[id] == typ && id != 0 {
			return id
		}
		if key := entityReturnClass(typ, c.bs, c.alloc.editor); key != "" {
			return c.alloc.internType(key, "entity", nil)
		}
		if key := c.functionResultClass(t); key != "" {
			return c.alloc.internType(key, "func", nil)
		}
	}
	if c.builtinEnumStorage(file, typ) != 0 {
		name := typ[strings.LastIndex(typ, ".")+1:]
		if id := c.bs.EnumsByName[name]; id != 0 {
			return id
		}
	}
	return c.storageTypeIDAt(file, typ)
}

type builtinReturnKey struct {
	id   uint64
	name string
}

// Use stock function declaration sites and paired builtin declarations as
// independent witnesses. A conflicting raw ID leaves the corpus gate red.
func bindStockReturnTypes(graphs map[string]*wire.Msg, idx *ProjectIndex, bs *builtinSymbol, e *editorSnapshot, ids bindings) error {
	ctx := graphCtx{idx: idx, bs: bs}
	classOf := func(typ sourceType) string {
		if key := entityReturnClass(typ.text, bs, e); key != "" {
			return key
		}
		return ctx.functionResultClass(typ)
	}
	callTypes := map[builtinReturnKey]string{}
	conflicts := map[builtinReturnKey]bool{}
	for _, group := range bs.callables {
		for _, f := range group {
			key := builtinReturnKey{f.apiID, "Invoke " + f.name}
			class := classOf(sourceType{f.result, f.file, f.resultType})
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
		if !ok || id == retVoid || id == retSub {
			return nil
		}
		if id <= e.profile.Symbol.Seed || (seen[class] != 0 && seen[class] != id) {
			return fmt.Errorf("conflicting return-type witness %s=%d", class, id)
		}
		seen[class] = id
		return ids.bind(typeSpace, id, "struct:"+class)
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
					if err := record(classOf(sourceType{m.Result, fi.Path, m.resultNode}), f); err != nil {
						return err
					}
				}
			}
		}
		if err := walkCallers(graph, "Graph", func(f *wire.Msg) error {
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
