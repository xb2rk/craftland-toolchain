package editorgen

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Package additional descriptions (stock
// GenerateFromECAD / GenerateSymbolsFromECAD): a library
// package may ship a description.ecad at its zip root;
// loading the package unzips it to Cache/<pkg>/ and the
// editor merges it into the description model
// (LoadAdditional). Generation then emits, for that
// package file only: every package event (both platform
// decorators — stock's void-target branch), and the
// package varTypes whose merged type is a non-generic,
// non-alias, non-formal-logic type owned by the package
// (enums, user tuples, components), plus lonely partial
// components. No sampled project ships such a file (the
// official packages carry no ecad); behavior is ported
// from the stock generator code and pinned by the
// synthetic fixture in generate_test.go.

func (g *generator) loadPkgDesc(projectRoot string) {
	if g.module == "" {
		return
	}
	path := filepath.Join(projectRoot, "Cache", g.module, "description.ecad")
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	desc, err := parseDescription(string(data))
	if err != nil {
		// Stock tolerates a broken additional description
		// (try/catch around Load, continues with the
		// partial model); count it and generate without.
		g.stat("package.ecad", false)
		return
	}
	g.pkgDesc = desc
	g.stat("package.ecad", true)
}

// mergedPkgType resolves a name as stock's merged
// description model would after LoadAdditional: package
// declarations shadow, then the regular model.
func (g *generator) mergedPkgType(name string) *DescType {
	if g.pkgDesc != nil {
		if t, ok := g.pkgDesc.Types[name]; ok {
			return t
		}
	}
	return g.lookupType(name)
}

func (g *generator) pkgTypeEligible(t *DescType) bool {
	if t == nil || g.module == "" {
		return false
	}
	if t.Kind == "alias" || t.GenericBase != "" {
		return false
	}
	if strings.HasPrefix(t.Name, "ListT_") || strings.HasPrefix(t.Name, "MapT_") {
		return false
	}
	if topLevelOp(t.BasesRaw) != 0 {
		return false // formal logic composition
	}
	return t.ModuleLib == g.module
}

func (g *generator) isUserTuplePkg(t *DescType) bool {
	if t == nil || t.Kind != "type" {
		return false
	}
	return g.formalNoBases(t).basesContains("Tuple")
}

func ecadEnumValue(item DescItem, enumType string) string {
	switch enumType {
	case "Color":
		if n, err := strconv.ParseInt(item.Value, 10, 64); err == nil {
			return fmt.Sprintf("#%08X", uint32(n))
		}
		return "#FFFFFFFF"
	case "Vector3":
		parts := strings.Split(item.Value, ",")
		if len(parts) == 3 {
			vals := make([]string, 3)
			ok := true
			for i, p := range parts {
				f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
				if err != nil {
					ok = false
					break
				}
				vals[i] = strconv.FormatFloat(f, 'g', -1, 64)
			}
			if ok {
				return "Vector3{" + vals[0] + ", " + vals[1] + ", " + vals[2] + "}"
			}
		}
		return "Vector3{0, 0, 0}"
	}
	return item.Value
}

// generateFromECAD mirrors stock GenerateFromECAD: events
// append to the event section; the varTypes buffer plus
// lonely partials append to the component section. Stock
// appends the cumulative buffer once per lonely partial
// (so with zero partials the buffer never lands) — ported
// literally; with exactly one partial the result is the
// buffer emitted once, partial included.
func (g *generator) generateFromECAD() (events string, componentsAppend string) {
	if g.module == "" || g.pkgDesc == nil {
		return "", ""
	}
	var evLines []string
	for _, name := range g.pkgDesc.EventsOrder {
		ev := g.pkgDesc.Events[name]
		commentParams := make([]string, 0, len(ev.Items))
		for _, it := range ev.Items {
			st := "undefined"
			if t := g.mergedPkgType(it.Type); t != nil {
				st = t.ScriptName
			}
			commentParams = append(commentParams, it.Label+" "+st)
		}
		evLines = append(evLines,
			"// "+ev.ScriptName+"("+strings.Join(commentParams, ",")+")\n",
			"[platform_server]\n[platform_client]\n",
		)
		params := make([]string, 0, len(ev.Items))
		for _, it := range ev.Items {
			// Stock looks the parameter NAME up as a type
			// for module collection (sic); keep the side
			// effect faithful.
			if t := g.lookupType(it.Name); t != nil {
				g.useModule(t.ModuleLib)
			}
			prefix := ""
			if it.IsOut {
				prefix = "out var "
			}
			params = append(params, " "+prefix+"_"+it.ScriptName+" "+g.translateAlias(it.Type))
		}
		evLines = append(evLines, "event "+ev.ScriptName+"("+strings.Join(params, ",")+")\n\n")
	}
	events = "\n" + strings.Join(evLines, "")

	var h []string
	for _, name := range g.pkgDesc.Order {
		m := g.pkgDesc.Types[name]
		y := g.mergedPkgType(name)
		if !g.pkgTypeEligible(y) {
			continue
		}
		if y.Kind == "enum" {
			h = append(h, "// "+m.Label+", type: "+m.BasesRaw+"\n")
			h = append(h, "enum "+y.ScriptName+" {\n")
			for _, it := range m.Items {
				h = append(h, "    // "+it.Label+"\n")
				h = append(h, "    "+it.ScriptName+" = "+ecadEnumValue(it, m.BasesRaw)+"\n\n")
			}
			h = append(h, "}\n\n")
			continue
		}
		if g.isUserTuplePkg(y) {
			if _, ok := g.editorTuples[y.Name]; ok {
				continue
			}
			if reg := g.module + "00" + y.Name; reg != y.Name {
				if _, ok := g.editorTuples[reg]; ok {
					continue
				}
			}
			h = append(h, "// "+m.Label+"\n")
			h = append(h, "tuple "+m.ScriptName+" {\n")
			seen := map[string]bool{}
			for _, it := range m.Items {
				fn := it.ScriptName
				if fn == "" {
					fn = sanitize(it.Label)
					if fn == "" {
						fn = sanitize(it.Name)
					}
				}
				if isFCKeyword(fn) {
					fn = "__" + fn + "__"
				}
				for seen[fn] {
					fn += "_"
				}
				seen[fn] = true
				h = append(h, "    // "+it.Label+"\n")
				h = append(h, "    "+fn+" "+g.translateAlias(it.Type)+"\n\n")
			}
			h = append(h, "}\n\n")
			continue
		}
		// Component.
		h = append(h, "// "+m.Label+"\n")
		var bases []string
		for _, base := range y.Bases() {
			if base == "Component" {
				continue
			}
			bt := g.mergedPkgType(base)
			if bt != nil && g.isComponentExtension(bt) {
				g.useModule(bt.ModuleLib)
				bn := g.scriptName(bt.Name, "component", "", "")
				if bn == "" {
					bn = bt.ScriptName
				}
				bases = append(bases, bn)
			}
		}
		if len(bases) > 0 {
			h = append(h, "[combine "+strings.Join(bases, ", ")+"]\n")
		}
		h = append(h, "component "+m.ScriptName+" {\n")
		for _, it := range m.Items {
			h = append(h, "    // "+it.Label+"\n")
			h = append(h, "    "+it.ScriptName+" "+g.translateAlias(it.Type)+"\n\n")
		}
		h = append(h, "}\n\n")
	}
	for _, p := range g.pkgDesc.Partials {
		h = append(h, "// "+p.Label+"\n")
		d := g.mergedPkgType(p.Name)
		if d == nil {
			d = p // LoadAdditional defines it in the merged model
		}
		g.useModule(d.ModuleLib)
		h = append(h, "partial component "+d.ScriptName+" {\n")
		for _, it := range p.Items {
			h = append(h, "    // "+it.Label+"\n")
			h = append(h, "    "+it.ScriptName+" "+g.translateAlias(it.Type)+"\n\n")
		}
		h = append(h, "}\n\n")
		componentsAppend += "\n" + strings.Join(h, "")
	}
	if len(g.pkgDesc.Partials) == 0 && len(h) > 0 {
		// Stock never appends the buffer without a lonely
		// partial (see doc comment); keep the sections
		// counted as deferred-to-stock-bug rather than
		// silently dropping them here.
		g.stat("package.ecadSections", false)
	}
	return events, componentsAppend
}

// appendECADSymbols mirrors GenerateSymbolsFromECAD: it
// mutates the already-built per-kind symbol slices.
func (g *generator) appendECADSymbols(events, enums, tuples, comps *[]map[string]any) {
	if g.module == "" || g.pkgDesc == nil {
		return
	}
	for _, name := range g.pkgDesc.EventsOrder {
		ev := g.pkgDesc.Events[name]
		id := int64(0)
		if ev.HasInt {
			id = ev.IntValue
		}
		*events = append(*events, map[string]any{"ID": id, "Name": ev.ScriptName})
	}
	for _, name := range g.pkgDesc.Order {
		m := g.pkgDesc.Types[name]
		y := g.mergedPkgType(name)
		if !g.pkgTypeEligible(y) {
			continue
		}
		id := int64(0)
		if y.HasInt {
			id = y.IntValue
		}
		if y.Kind == "enum" {
			*enums = append(*enums, map[string]any{"Name": y.ScriptName, "ID": id, "Items": []any{}})
			continue
		}
		if g.isUserTuplePkg(y) {
			dup := false
			for _, t := range *tuples {
				if t["ID"] == id || t["Name"] == y.ScriptName {
					dup = true
					break
				}
			}
			if !dup {
				*tuples = append(*tuples, map[string]any{"Name": y.ScriptName, "ID": id})
			}
			continue
		}
		props := []map[string]any{}
		for _, it := range m.Items {
			props = append(props, map[string]any{"ID": ecadItemID(it), "Name": it.ScriptName})
		}
		*comps = append(*comps, map[string]any{"Name": y.ScriptName, "ID": id, "Props": props})
	}
	for _, p := range g.pkgDesc.Partials {
		id := int64(0)
		if p.HasInt {
			id = p.IntValue
		}
		props := []map[string]any{}
		for _, it := range p.Items {
			props = append(props, map[string]any{"ID": ecadItemID(it), "Name": it.ScriptName})
		}
		*comps = append(*comps, map[string]any{"Name": p.ScriptName, "ID": id, "Props": props})
	}
}

func ecadItemID(it DescItem) int64 {
	if !it.HasValue {
		return 0
	}
	if n, err := strconv.ParseInt(it.Value, 10, 64); err == nil {
		return n
	}
	return 0
}
