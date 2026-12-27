package loader

import (
	"craftland/compiler/internal/syntax"
)

type BuiltinProperty struct {
	Library, Component, Member, Type string
	Owner, ID                        uint64
	ReadOnly                         bool
	Platform                         string
}

// Pair the native property identity with the declaration and the source
// type from the reviewed library. An ID in the mirror alone cannot type an
// expression. Partial/editor declarations use their own generation registry.
func (bs *BuiltinSymbol) readBuiltinProperties(file string, component syntax.Decl) {
	symbol := bs.ComponentMirror[file][component.Name]
	if symbol.ID == 0 {
		return
	}
	byName := map[string]int64{}
	for _, p := range symbol.Props {
		if old, ok := byName[p.Name]; ok && old != p.ID {
			byName[p.Name] = 0
			continue
		}
		byName[p.Name] = p.ID
	}
	for _, decl := range component.Members {
		id := byName[decl.Name]
		if id >= 0 || decl.TypeText == "" {
			continue
		}
		p := BuiltinProperty{Library: file, Component: component.Name, Member: decl.Name,
			Type: decl.TypeText, Owner: symbol.ID, ID: uint64(id), Platform: decl.Platform, ReadOnly: decl.ReadOnly}
		key := component.Name + "." + decl.Name
		bs.Properties[key] = append(bs.Properties[key], p)
	}
}

// Multiple spellings of one stable field may appear in the shipped libraries.
// Require the same owner identity, then choose a deterministic display name.
func (bs *BuiltinSymbol) indexBuiltinPropertyNames() {
	bs.PropertyNames = map[uint64]string{}
	owners := map[uint64]uint64{}
	ambiguous := map[uint64]bool{}
	for key, entries := range bs.Properties {
		for _, p := range entries {
			if old := owners[p.ID]; old != 0 && old != p.Owner {
				ambiguous[p.ID] = true
			}
			owners[p.ID] = p.Owner
			if old := bs.PropertyNames[p.ID]; old == "" || key < old {
				bs.PropertyNames[p.ID] = key
			}
		}
	}
	for id := range ambiguous {
		delete(bs.PropertyNames, id)
	}
}
