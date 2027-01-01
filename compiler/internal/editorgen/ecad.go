package editorgen

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ecadVar is one graph variable from an .eca file's
// top-level "variables" list.
type ecadVar struct {
	id   string
	name string
	typ  string
}

// ecadParam is one function parameter from an 'fna' block's
// extraState.
type ecadParam struct {
	name  string
	typ   string
	isOut bool
}

// ecadFunc is one function definition ('fna' block).
type ecadFunc struct {
	name       string
	params     []ecadParam
	returnType string // ECA type name, "" when void
}

// ecadFile is one logic-graph source (Assets/**/*.eca) with
// its parsed signature: variables, functions, platform and
// static flag from the file's own graphData. This mirrors
// what stock's editor derives during ECA->FC conversion
// (the Is.B() registry generateGraph reads): reading the
// .eca directly yields the same signature and also works
// for never-compiled projects.
type ecadFile struct {
	// DisplayPath is the project-relative path with
	// backslash separators, as editor GFile paths spell it.
	DisplayPath string
	FileID      string
	GraphID     string
	IsStatic    bool
	Platform    string // "server" | "client"
	Vars        []ecadVar
	Funcs       []ecadFunc
}

// enumerateECAD walks Assets/**/*.eca in display-path order,
// reading each sibling .meta for its fileId. GraphID is
// NamespaceId + "." + fileId (stock ScriptIDAdapter form for
// ECAD graphs). Files without a readable .meta are skipped.
func enumerateECAD(projectRoot, nsName string) []ecadFile {
	assetsDir := filepath.Join(projectRoot, "Assets")
	var out []ecadFile
	_ = filepath.WalkDir(assetsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".eca") {
			return err
		}
		meta := readMetaFileID(path + ".meta")
		if meta == "" {
			return nil
		}
		parsed, ok := parseECAFile(path)
		if !ok {
			return nil
		}
		rel, rerr := filepath.Rel(projectRoot, path)
		if rerr != nil {
			return nil
		}
		parsed.DisplayPath = strings.ReplaceAll(filepath.ToSlash(rel), "/", "\\")
		parsed.FileID = meta
		parsed.GraphID = nsName + "." + meta
		out = append(out, *parsed)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].DisplayPath < out[j].DisplayPath })
	return out
}

func readMetaFileID(path string) string {
	doc, err := loadAssetFile(path)
	if err != nil {
		return ""
	}
	return doc.str("fileId")
}

// parseECAFile reads one .eca Blockly document (JSON plus
// the trailing FE provenance line, handled by the asset
// loader) into its signature parts.
func parseECAFile(path string) (*ecadFile, bool) {
	doc, err := loadAssetFile(path)
	if err != nil {
		return nil, false
	}
	return parseECAAsset(doc)
}

// parseECAAsset extracts the signature parts from an
// already-decoded .eca document.
func parseECAAsset(doc *assetObj) (*ecadFile, bool) {
	ef := &ecadFile{Platform: "server"}
	if gd := doc.obj("graphData"); gd != nil {
		if b, ok := gd.get("isStatic"); ok {
			if bv, ok2 := b.(bool); ok2 {
				ef.IsStatic = bv
			}
		}
		if n, ok := gd.num("platform"); ok && n == 1 {
			ef.Platform = "client"
		}
	}
	for _, vv := range doc.arr("variables") {
		vo, ok := vv.(*assetObj)
		if !ok {
			continue
		}
		ef.Vars = append(ef.Vars, ecadVar{id: vo.str("id"), name: vo.str("name"), typ: vo.str("type")})
	}
	var walkFuncs func(v any)
	walkFuncs = func(v any) {
		switch t := v.(type) {
		case *assetObj:
			if t.str("type") == "fna" {
				if fn, ok := parseECAFunction(t); ok {
					ef.Funcs = append(ef.Funcs, fn)
				}
			}
			for _, e := range t.entries() {
				walkFuncs(e[1])
			}
		case []any:
			for _, el := range t {
				walkFuncs(el)
			}
		}
	}
	if blocks := doc.obj("blocks"); blocks != nil {
		if arr, ok := blocks.get("blocks"); ok {
			walkFuncs(arr)
		}
	}
	return ef, true
}

func parseECAFunction(block *assetObj) (ecadFunc, bool) {
	fields := block.obj("fields")
	if fields == nil {
		return ecadFunc{}, false
	}
	fn := ecadFunc{name: fields.str("N")}
	if fn.name == "" {
		return fn, false
	}
	if es, ok := block.get("extraState"); ok {
		if arr, ok2 := es.([]any); ok2 {
			for _, pv := range arr {
				po, ok3 := pv.(*assetObj)
				if !ok3 {
					continue
				}
				p := ecadParam{name: po.str("name"), typ: po.str("type")}
				if bv, ok4 := po.get("isOut"); ok4 {
					if b, ok5 := bv.(bool); ok5 {
						p.isOut = b
					}
				}
				fn.params = append(fn.params, p)
			}
		}
	}
	for _, k := range []string{"R", "returnType", "RT"} {
		if v := fields.str(k); v != "" {
			fn.returnType = v
			break
		}
	}
	return fn, true
}

// generateGraphs renders ECAD declare-graph sections
// (stock generateGraph for the root module; the resource
// graph tail is slice 3).
func (g *generator) generateGraphs(ecads []ecadFile) string {
	var b strings.Builder
	for _, ef := range ecads {
		name := g.scriptName(ef.FileID, "graph", "", ef.DisplayPath)
		if name == "" {
			name = sanitizeECA(ef.DisplayPath)
		}
		b.WriteString("// " + ef.DisplayPath + "\n")
		if ef.Platform == "client" {
			b.WriteString("[platform_client]\n")
		} else {
			b.WriteString("[platform_server]\n")
		}
		decl := "declare "
		if ef.IsStatic {
			decl += "static "
		}
		decl += "graph " + name + " {\n"
		b.WriteString(decl)
		for _, v := range ef.Vars {
			b.WriteString("    // " + v.name + "\n")
			vn := g.scriptName(v.id, "graphVar", ef.FileID, v.name)
			typ := v.typ
			if typ == "" {
				typ = "object"
			}
			b.WriteString("    " + vn + " " + g.translateAlias(typ) + "\n\n")
		}
		for _, f := range ef.Funcs {
			commentParams := make([]string, 0, len(f.params))
			for _, p := range f.params {
				prefix := ""
				if p.isOut {
					prefix = "out var "
				}
				commentParams = append(commentParams, prefix+p.name+" "+p.typ)
			}
			b.WriteString("    // " + f.name + "(" + strings.Join(commentParams, ", ") + ")\n")
			fn := g.scriptName(f.name, "graphFunc", ef.FileID, f.name)
			seen := map[string]bool{}
			params := make([]string, 0, len(f.params))
			for _, p := range f.params {
				pn := sanitize(p.name)
				if isFCKeyword(pn) {
					pn = "__" + pn + "__"
				}
				for seen[pn] {
					pn += "_"
				}
				seen[pn] = true
				prefix := ""
				if p.isOut {
					prefix = "out var "
				}
				typ := p.typ
				if typ == "" {
					typ = "object"
				}
				params = append(params, " "+prefix+pn+" "+g.translateAlias(typ))
			}
			ret := ""
			if f.returnType != "" {
				ret = g.translateAlias(f.returnType)
			}
			b.WriteString("    func " + fn + "(" + strings.Join(params, ", ") + ") " + ret + "\n\n")
		}
		b.WriteString("}\n\n")
		g.stat("graph", true)
	}
	return b.String()
}

// graphSymbols builds symbol Graphs entries for ECAD
// graphs (stock order: enumeration order; the Res tail is
// slice 3).
func (g *generator) graphSymbols(ecads []ecadFile) []map[string]any {
	out := []map[string]any{}
	for _, ef := range ecads {
		name := g.scriptName(ef.FileID, "graph", "", ef.DisplayPath)
		if name == "" {
			name = sanitizeECA(ef.DisplayPath)
		}
		props := []map[string]any{}
		for _, v := range ef.Vars {
			props = append(props, map[string]any{"ID": v.id, "Name": g.scriptName(v.id, "graphVar", ef.FileID, v.name)})
		}
		funcs := []map[string]any{}
		for _, f := range ef.Funcs {
			funcs = append(funcs, map[string]any{"ID": f.name, "Name": g.scriptName(f.name, "graphFunc", ef.FileID, f.name)})
		}
		out = append(out, map[string]any{"ID": ef.GraphID, "Name": name, "Props": props, "Funcs": funcs})
	}
	return out
}
