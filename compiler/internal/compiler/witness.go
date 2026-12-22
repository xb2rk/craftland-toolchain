package compiler

import (
	"fmt"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

func bindEditorIDs(ids bindings, e *loader.EditorSnapshot) error {
	for name, id := range e.Components {
		if err := ids.Bind(typeSpace, id, name); err != nil {
			return err
		}
	}
	for site, signature := range e.Events {
		if err := ids.Bind(eventSpace, signature.ID, loader.SymbolName(site)); err != nil {
			return err
		}
	}
	for id, name := range e.EnumTypes {
		if err := ids.Bind(typeSpace, id, name); err != nil {
			return err
		}
	}
	for id, p := range e.Props {
		if err := ids.Bind(propSpace, id, p.Component+"."+p.Name); err != nil {
			return err
		}
	}
	return nil
}

// The stock binary uses one return type per receiver kind in a generation.
// Bind it only at the no-argument intrinsic with the matching opcode and
// name. An inconsistent or colliding witness cannot authorize comparison.
func bindStockReceiverTypes(graphs map[string]*wire.Msg, ids bindings, seed uint64) error {
	seen := map[string]uint64{}
	for _, g := range graphs {
		err := bind.WalkCallers(g, "Graph", func(f *wire.Msg) error {
			op, _ := wire.MsgVar(f, wire.FuncCallerFieldType)
			if op != opGlobalEntity && op != opThisEntity {
				return nil
			}
			label, key := "Invoke ThisEntity", "struct:runtime:thisEntity"
			if op == opGlobalEntity {
				label, key = "Invoke GetGlobalEntity", "struct:runtime:globalEntity"
			}
			if wire.MsgStr(f, wire.FuncCallerFieldName) != label || len(f.V[wire.FuncCallerFieldParams]) != 0 {
				return fmt.Errorf("unproved receiver shape for %s", label)
			}
			id, ok := wire.MsgVar(f, wire.FuncCallerFieldReturnType)
			if !ok || id <= seed || (seen[key] != 0 && seen[key] != id) {
				return fmt.Errorf("unproved receiver type %d for %s", id, label)
			}
			seen[key] = id
			return ids.Bind(typeSpace, id, key)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// bindEventTypeWitness resolves one opaque event parameter type ID. Tuple
// witnesses are named by source declaration; generic/structural witnesses
// must agree with any pre-bound assembly generic name and share one ID per
// canonical shape.
func bindEventTypeWitness(prefix string, ids bindings, id uint64, shape bind.TypeShape, seen map[string]uint64, seed uint64) error {
	label := func(kind string) string {
		if prefix == "" {
			return kind
		}
		return prefix + " " + kind
	}
	key := "struct:" + shape.Key
	if shape.Kind == "tuple" {
		if name := ids[tupleSpace][id]; name != "" {
			if shape.Name != name {
				return fmt.Errorf("%s %d has incompatible witness %s", label("tuple"), id, shape.Key)
			}
			return nil
		}
	} else if name := ids[typeSpace][id]; name != "" {
		if name != key {
			return fmt.Errorf("%s %d has incompatible witness %s", label("type"), id, key)
		}
		return nil
	}
	if id <= seed || (seen[key] != 0 && seen[key] != id) {
		return fmt.Errorf("%s %d has incompatible witness %s", label("type"), id, key)
	}
	if err := ids.Bind(typeSpace, id, key); err != nil {
		return err
	}
	seen[key] = id
	return nil
}

// bindEventTypes names anonymous derived event parameter types by matching
// event declarations in source order. Stock and candidate assign different
// numeric IDs to the same structural type, so parity compares their names.
func bindEventTypes(idx *syntax.ProjectIndex, assemblies map[string]*wire.Msg, ids bindings, seed uint64) error {
	seen := map[string]uint64{}
	for file, asm := range assemblies {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		decls := map[string]syntax.Decl{}
		for _, d := range fi.Decls {
			if d.Kind != "event" {
				continue
			}
			if _, dup := decls[d.Name]; dup {
				return fmt.Errorf("duplicate source event %s", d.Name)
			}
			decls[d.Name] = d
		}
		for _, m := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			n := wire.MsgStr(m, wire.CustomEventFieldName)
			d, ok := decls[n]
			if !ok {
				continue
			}
			types := wire.MsgPacked(m, wire.CustomEventFieldArgsType)
			names := m.V[5]
			if len(types) != len(d.Params) || len(names) != len(d.Params) {
				continue
			}
			matches := true
			for i, p := range d.Params {
				if names[i] != p.Name {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			for i, p := range d.Params {
				shape, found := bind.FindTypeShape(idx, bind.CleanType(p.Type))
				if !found {
					continue
				}
				if err := bindEventTypeWitness("", ids, types[i], shape, seen, seed); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
