package compiler

import "strings"

type builtinProperty struct {
	library, component, member, typ string
	owner, id                       uint64
	readOnly                        bool
	platform                        string
}

// Pair the native property identity with the declaration and the source
// type from the reviewed library. An ID in the mirror alone cannot type an
// expression. Partial/editor declarations use their own generation registry.
func (bs *builtinSymbol) readBuiltinProperties(file, component string, block *gnode) {
	symbol := bs.componentMirror[file][component]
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
	for _, field := range findChildren(block, "componentFieldDecl") {
		decl := memberFromField(findChild(field, "fieldDecl"))
		id := byName[decl.Name]
		if id >= 0 || decl.TypeText == "" {
			continue
		}
		p := builtinProperty{library: file, component: component, member: decl.Name,
			typ: decl.TypeText, owner: symbol.ID, id: uint64(id), platform: declarationPlatform(field)}
		for _, decorator := range findChildren(field, "decoratorForFieldDecl") {
			p.readOnly = p.readOnly || findChild(decorator, "decoratorReadOnlyDecl") != nil
		}
		key := component + "." + decl.Name
		bs.properties[key] = append(bs.properties[key], p)
	}
}

// Multiple spellings of one stable field may appear in the shipped libraries.
// Require the same owner identity, then choose a deterministic display name.
func (bs *builtinSymbol) indexBuiltinPropertyNames() {
	bs.propertyNames = map[uint64]string{}
	owners := map[uint64]uint64{}
	ambiguous := map[uint64]bool{}
	for key, entries := range bs.properties {
		for _, p := range entries {
			if old := owners[p.id]; old != 0 && old != p.owner {
				ambiguous[p.id] = true
			}
			owners[p.id] = p.owner
			if old := bs.propertyNames[p.id]; old == "" || key < old {
				bs.propertyNames[p.id] = key
			}
		}
	}
	for id := range ambiguous {
		delete(bs.propertyNames, id)
	}
}

func (bs *builtinSymbol) bindPropertyNames(ids bindings) error {
	for id, name := range bs.propertyNames {
		if err := ids.bind(propSpace, id, name); err != nil {
			return err
		}
	}
	return nil
}

func (c *graphCtx) bindBuiltinProperty(text, member, pos string, host typedOperand) (propertyIR, bool) {
	qualifier, owner, qualified := strings.Cut(text, ".")
	if !qualified {
		owner, qualifier = qualifier, ""
	}
	if c.alloc.Types[owner] != 0 {
		return propertyIR{}, false
	}
	fi := c.idx.Files[c.file]
	if fi == nil {
		return propertyIR{}, false
	}
	var visible, prelude []builtinProperty
	for _, p := range c.bs.properties[owner+"."+member] {
		if c.bs.propertyNames[p.id] == "" {
			continue
		}
		imported := qualifier == "" && p.library == "StdLibrary.fcc"
		for _, im := range fi.Imports {
			if im.Target == p.library && (qualifier == "" || im.Alias == qualifier) &&
				(im.Ident == "" || im.Ident == owner) && manifestImportTarget(c.file, im.Target, c.idx) == "" {
				imported = true
				break
			}
		}
		if imported {
			visible = append(visible, p)
		} else if qualifier == "" {
			prelude = append(prelude, p)
		}
	}
	if len(visible) == 0 {
		// Some partial builtin components are visible through their base
		// component even when the file declaring the field was not imported.
		visible = prelude
	}
	var selected builtinProperty
	for _, p := range visible {
		if selected.id != 0 && (selected.id != p.id || selected.typ != p.typ || selected.readOnly != p.readOnly || selected.platform != p.platform) {
			return propertyIR{}, false
		}
		selected = p
	}
	if selected.id != 0 {
		c.checkPlatform(selected.platform, owner+"."+member, pos)
	}
	return propertyIR{component: owner, member: member, typ: selected.typ, position: pos,
		id: selected.id, receiver: host, readOnly: selected.readOnly}, selected.id != 0
}
