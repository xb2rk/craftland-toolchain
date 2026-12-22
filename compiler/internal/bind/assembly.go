package bind

import (
	"fmt"
	"slices"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

// AssemblyTupleDeclare is the UgcType declare tag for tuple types.
const AssemblyTupleDeclare = 64

// Read the emitted ownership edges independently of the allocator. Build the
// maps over all assemblies before canonicalizing any cross-file references.
func AssemblyBindings(assemblies map[string]*wire.Msg) (Bindings, error) {
	b := Bindings{}
	props := map[uint64]string{}
	for _, asm := range assemblies {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		for _, ty := range wire.MsgList(tree, wire.TypeTreeFieldTypeMap) {
			id, _ := wire.MsgVar(ty, wire.UgcTypeFieldID)
			name := wire.MsgStr(ty, wire.UgcTypeFieldName)
			if name != "" {
				if err := b.Bind(TypeSpace, id, name); err != nil {
					return nil, err
				}
				if declare, _ := wire.MsgVar(ty, 1); declare == AssemblyTupleDeclare {
					if err := b.Bind(TupleSpace, id, name); err != nil {
						return nil, err
					}
				}
			}
		}
		for _, p := range wire.MsgList(tree, wire.TypeTreeFieldCmpProps) {
			id, _ := wire.MsgVar(p, wire.TypePropFieldID)
			name := wire.MsgStr(p, wire.TypePropFieldName)
			if old, ok := props[id]; id == 0 || name == "" || (ok && old != name) {
				return nil, fmt.Errorf("invalid property definition %d=%q", id, name)
			}
			props[id] = name
		}
		for _, m := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			id, _ := wire.MsgVar(m, wire.CustomEventFieldID)
			if err := b.Bind(EventSpace, id, wire.MsgStr(m, wire.CustomEventFieldName)); err != nil {
				return nil, err
			}
		}
		for _, m := range wire.MsgList(asm, 4) {
			id, _ := wire.MsgVar(m, 2)
			if err := b.Bind(ApiSpace, id, wire.MsgStr(m, 3)); err != nil {
				return nil, err
			}
		}
	}
	for path, asm := range assemblies {
		tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
		if err := bindAssemblyAliasNodes(b, tree); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		for _, c := range wire.MsgList(tree, wire.TypeTreeFieldComponents) {
			ownerID, _ := wire.MsgVar(c, wire.TypeCompFieldID)
			owner := b[TypeSpace][ownerID]
			for _, propID := range wire.MsgPacked(c, wire.TypeCompFieldProps) {
				if owner == "" || props[propID] == "" {
					return nil, fmt.Errorf("%s: unresolved owner/property edge %d/%d", path, ownerID, propID)
				}
				if err := b.Bind(PropSpace, propID, owner+"."+props[propID]); err != nil {
					return nil, err
				}
			}
		}
	}
	for id := range props {
		if b[PropSpace][id] == "" {
			return nil, fmt.Errorf("property %d has no owner", id)
		}
	}
	for space, ids := range b {
		if space == EventSpace {
			// Identical header event declarations in separate files get
			// distinct stock IDs; canonical identity is the event name.
			continue
		}
		seen := map[string]uint64{}
		for id, name := range ids {
			if old, ok := seen[name]; ok && old != id {
				return nil, fmt.Errorf("ambiguous declaration %q: %d and %d", name, old, id)
			}
			seen[name] = id
		}
	}
	return b, nil
}

func bindAssemblyAliasNodes(ids Bindings, tree *wire.Msg) error {
	types := wire.MsgList(tree, wire.TypeTreeFieldTypeMap)
	unnamed := map[uint64]*wire.Msg{}
	var roots []*wire.Msg
	for _, typ := range types {
		if declare, _ := wire.MsgVar(typ, wire.UgcTypeFieldDeclare); declare != 4 {
			continue
		}
		if wire.MsgStr(typ, wire.UgcTypeFieldName) != "" {
			roots = append(roots, typ)
		} else if id, _ := wire.MsgVar(typ, wire.UgcTypeFieldID); id != 0 {
			unnamed[id] = typ
		}
	}
	slices.SortFunc(roots, func(a, b *wire.Msg) int {
		return strings.Compare(wire.MsgStr(a, wire.UgcTypeFieldName), wire.MsgStr(b, wire.UgcTypeFieldName))
	})
	var visit func(*wire.Msg, string) error
	visit = func(typ *wire.Msg, name string) error {
		for _, field := range []int{wire.UgcTypeFieldBaseTypeIDs, wire.UgcTypeFieldAcceptTypeIDs} {
			for i, id := range wire.MsgPacked(typ, field) {
				child := unnamed[id]
				if child == nil || ids[TypeSpace][id] != "" {
					continue
				}
				childName := fmt.Sprintf("alias:%s/%d/%d", name, field, i)
				if err := ids.Bind(TypeSpace, id, childName); err != nil {
					return err
				}
				if err := visit(child, childName); err != nil {
					return err
				}
			}
		}
		return nil
	}
	for _, root := range roots {
		if err := visit(root, wire.MsgStr(root, wire.UgcTypeFieldName)); err != nil {
			return err
		}
	}
	return nil
}
