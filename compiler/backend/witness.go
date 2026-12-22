package backend

import (
	"fmt"

	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

// bindEventTypeWitness resolves one opaque event parameter type ID. Tuple
// witnesses are named by source declaration; generic/structural witnesses
// must agree with any pre-bound assembly generic name and share one ID per
// canonical shape.
func bindEventTypeWitness(prefix string, ids bind.Bindings, id uint64, shape bind.TypeShape, seen map[string]uint64, seed uint64) error {
	label := func(kind string) string {
		if prefix == "" {
			return kind
		}
		return prefix + " " + kind
	}
	key := "struct:" + shape.Key
	if shape.Kind == "tuple" {
		if name := ids[bind.TupleSpace][id]; name != "" {
			if shape.Name != name {
				return fmt.Errorf("%s %d has incompatible witness %s", label("tuple"), id, shape.Key)
			}
			return nil
		}
	} else if name := ids[bind.TypeSpace][id]; name != "" {
		if name != key {
			return fmt.Errorf("%s %d has incompatible witness %s", label("type"), id, key)
		}
		return nil
	}
	if id <= seed || (seen[key] != 0 && seen[key] != id) {
		return fmt.Errorf("%s %d has incompatible witness %s", label("type"), id, key)
	}
	if err := bind.BindKey(ids, bind.EventShapeBindingKey(shape.Kind, shape.Key), id); err != nil {
		return err
	}
	seen[key] = id
	return nil
}

// bindEventTypes names anonymous derived event parameter types by matching
// event declarations in source order. Stock and candidate assign different
// numeric IDs to the same structural type, so parity compares their names.
func bindEventTypes(idx *syntax.ProjectIndex, assemblies map[string]*wire.Msg, ids bind.Bindings, seed uint64) error {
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
				st := syntax.SourceType{Text: p.Type, File: file}
				if p.TypeNode != nil {
					st = syntax.TypeAt(p.TypeNode, file)
				}
				shape, found := bind.TypeShapeOfSourceType(idx, st)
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
