// Package emit encodes bound IR into the Studio-visible wire
// format. Emit is a pure function of its inputs (Generation codec,
// frozen allocator identities already resolved into the IR by
// bind): no disk, no environment, no toolchain knowledge. The same
// IR always encodes to the same bytes, which is what makes
// per-graph parallel emission and content caching sound.
package emit

import (
	"fmt"
	"strings"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/ir"
)

// Assembly encodes one bound assembly file to its Assembly wire
// message. present reports whether stock emits an assembly for the
// file at all: header files (.fcc/.fcgt) always get one (possibly
// just the script path); graph files only when they declare
// assembly-shaped content.
func Assembly(asm *ir.AssemblyFile) (*compwire.Message, bool, error) {
	if asm == nil {
		return nil, false, fmt.Errorf("emit: nil assembly file")
	}
	hasEntries := len(asm.Types) > 0 || len(asm.Props) > 0 || len(asm.Comps) > 0 ||
		len(asm.Enums) > 0 || len(asm.Events) > 0
	isHeader := strings.HasSuffix(asm.Path, ".fcc") || strings.HasSuffix(asm.Path, ".fcgt")
	if !hasEntries && !isHeader {
		return nil, false, nil
	}
	m := compwire.NewMessage("Assembly")
	m.SetStr(compwire.AssemblyFieldScriptPath, DisplayPath(asm.Path))

	if len(asm.Types) > 0 || len(asm.Props) > 0 || len(asm.Comps) > 0 {
		tree := compwire.NewMessage("TypeTree")
		for _, ut := range asm.Types {
			tree.AddMsg(compwire.TypeTreeFieldTypeMap, ugcTypeMsg(ut))
		}
		for _, p := range asm.Props {
			pm, err := typePropMsg(p)
			if err != nil {
				return nil, false, err
			}
			tree.AddMsg(compwire.TypeTreeFieldCmpProps, pm)
		}
		for _, c := range asm.Comps {
			tree.AddMsg(compwire.TypeTreeFieldComponents, typeCompMsg(c))
		}
		m.SetMsg(compwire.AssemblyFieldCustomTypeMap, tree)
	}
	for _, en := range asm.Enums {
		em, err := enumTypeMsg(en)
		if err != nil {
			return nil, false, err
		}
		m.AddMsg(compwire.AssemblyFieldCustomEnumData, em)
	}
	for _, ev := range asm.Events {
		m.AddMsg(compwire.AssemblyFieldCustomEvent, customEventMsg(ev))
	}
	return m, true, nil
}

func ugcTypeMsg(t ir.UgcTypeIR) *compwire.Message {
	m := compwire.NewMessage("UgcType")
	if t.Declare != 0 {
		m.SetVar(compwire.UgcTypeFieldDeclare, t.Declare)
	}
	if len(t.Bases) > 0 {
		m.SetPacked(compwire.UgcTypeFieldBaseTypeIDs, t.Bases)
	}
	if len(t.Accept) > 0 {
		m.SetPacked(compwire.UgcTypeFieldAcceptIDs, t.Accept)
	}
	m.SetVar(compwire.UgcTypeFieldID, t.ID)
	if t.Name != "" {
		m.SetStr(compwire.UgcTypeFieldName, t.Name)
	}
	if t.GenericsID != 0 {
		m.SetVar(compwire.UgcTypeFieldGenericsID, t.GenericsID)
	}
	if t.T0 != 0 {
		m.SetVar(compwire.UgcTypeFieldT0ID, t.T0)
	}
	if t.T1 != 0 {
		m.SetVar(compwire.UgcTypeFieldT1ID, t.T1)
	}
	return m
}

func typePropMsg(p ir.PropIR) (*compwire.Message, error) {
	m := compwire.NewMessage("TypeProp")
	m.SetVar(compwire.TypePropFieldID, p.ID)
	if p.TypeID != 0 {
		m.SetVar(compwire.TypePropFieldType, p.TypeID)
	}
	if p.Default != nil {
		dv, err := varValue(p.Default)
		if err != nil {
			return nil, fmt.Errorf("emit: prop %s default: %w", p.Name, err)
		}
		m.SetMsg(compwire.TypePropFieldDefaultValue, dv)
	}
	m.SetVar(compwire.TypePropFieldAttributes, p.Attributes)
	m.SetStr(compwire.TypePropFieldName, p.Name)
	return m, nil
}

func typeCompMsg(c ir.CompIR) *compwire.Message {
	m := compwire.NewMessage("TypeComp")
	m.SetVar(compwire.TypeCompFieldID, c.ID)
	if len(c.Props) > 0 {
		m.SetPacked(compwire.TypeCompFieldProps, c.Props)
	}
	if len(c.Addables) > 0 {
		m.SetPacked(compwire.TypeCompFieldAddables, c.Addables)
	}
	if len(c.Exclusives) > 0 {
		m.SetPacked(compwire.TypeCompFieldMutuallyExclusive, c.Exclusives)
	}
	return m
}

func enumTypeMsg(en ir.EnumIR) (*compwire.Message, error) {
	m := compwire.NewMessage("EnumType")
	m.SetVar(compwire.EnumTypeFieldTypeID, en.TypeID)
	m.SetVar(compwire.EnumTypeFieldItemTypeID, en.ItemTypeID)
	for _, it := range en.Items {
		v, err := varValue(it.Value)
		if err != nil {
			return nil, fmt.Errorf("emit: enum %s.%s: %w", en.Name, it.Name, err)
		}
		item := compwire.NewMessage("EnumItem")
		item.SetStr(compwire.EnumItemFieldName, it.Name)
		item.SetMsg(compwire.EnumItemFieldValue, v)
		m.AddMsg(compwire.EnumTypeFieldItemData, item)
	}
	m.SetStr(compwire.EnumTypeFieldName, en.Name)
	return m, nil
}

func customEventMsg(ev ir.EventIR) *compwire.Message {
	m := compwire.NewMessage("CustomEvent")
	m.SetVar(compwire.CustomEventFieldID, ev.ID)
	m.SetStr(compwire.CustomEventFieldName, ev.Name)
	if len(ev.ArgTypes) > 0 {
		m.SetPacked(compwire.CustomEventFieldArgsType, ev.ArgTypes)
		for _, name := range ev.ArgNames {
			m.Add(compwire.CustomEventFieldArgsName, compwire.KStr, compwire.Value{Str: name})
		}
	}
	return m
}

// DisplayPath renders a project-relative source path the way stock
// records it in manifests and assembly script paths.
func DisplayPath(file string) string {
	file = strings.ReplaceAll(file, "\\", "/")
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}
