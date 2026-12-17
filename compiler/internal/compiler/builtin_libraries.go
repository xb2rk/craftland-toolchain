package compiler

import (
	"os"
	"path/filepath"
	"strings"
)

// Read signatures from the same library files that contributed the API
// mirror. The mirror alone establishes an ID, never an overload signature.
// Parsing is sequential on purpose: reusing one ANTLR parser keeps its
// prediction DFA cache warm, while per-worker parsers multiplied both
// allocations and peak memory in the pinned-toolchain benchmark.
func loadCallables(dir string, bs *builtinSymbol) error {
	bs.callables = map[string][]callable{}
	bs.properties = map[string][]builtinProperty{}
	bs.enumDecls = map[string][]builtinEnum{}
	bs.aliases = map[string][][]string{}
	bs.nominalBases = map[string]string{}
	bs.libraries = map[string]bool{}
	bs.components = map[string]bool{}
	bs.componentBases = map[string][]string{}
	bs.listeners = map[string][]listenerSignature{}
	var parser sourceParser
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		file := filepath.Base(path)
		if strings.EqualFold(filepath.Ext(file), ".fcc") {
			bs.libraries[file] = true
		}
		apis := bs.APIsByFile[file]
		events := bs.EventsByFile[file]
		if (len(apis) == 0 && len(events) == 0 && len(bs.componentMirror[file]) == 0) || !strings.EqualFold(filepath.Ext(file), ".fcc") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		root, errs := parser.parse(string(data))
		if errs != 0 {
			return nil
		} // no signature witness from recovered trees
		h := findChild(findChild(root, "headerFile"), "headerDecl")
		for _, n := range findChildren(h, "defineType") {
			if d := nominalTypeDecl(n); d.Name != "" && d.nominalBase != "" && bs.TypesByName[d.Name] != 0 {
				bs.nominalBases[d.Name] = d.nominalBase
			}
		}
		for _, decl := range findChildren(h, "defineComponent") {
			header := findChild(decl, "defineComponentHeader")
			name := domainTypeName(findChild(findChild(header, "componentDecl"), "domainType"))
			if name != "" {
				bs.components[name] = true
				bs.componentBases[name] = append(bs.componentBases[name], componentBases(decl)...)
				bs.readBuiltinProperties(file, name, findChild(findChild(header, "componentDecl"), "componentBlockDecl"))
			}
		}
		for _, decl := range findChildren(h, "defineEnum") {
			d := enumDecl(decl)
			bs.enumDecls[d.Name] = append(bs.enumDecls[d.Name], builtinEnum{file, d})
		}
		for _, decl := range findChildren(h, "defineAlias") {
			header := findChild(decl, "defineAliasHeader")
			name := identOf(findChild(header, "qualifiedIdent"))
			if name != "" {
				bs.aliases[name] = append(bs.aliases[name], aliasAlternatives(findChild(header, "aliasStmt")))
			}
		}
		for _, decl := range findChildren(h, "defineEvent") {
			m := memberFromEvent(decl)
			if id := events[m.Name]; id != 0 {
				bs.listeners[m.Name] = append(bs.listeners[m.Name], listenerSignature{
					module: file, id: id, params: m.Params, platform: declarationPlatform(decl),
				})
			}
		}
		for _, decl := range findChildren(h, "defineFunc") {
			m := memberFromFunc(decl)
			id, ok := apis[m.Name]
			if !ok {
				continue
			}
			bs.callables[m.Name] = append(bs.callables[m.Name], callable{
				file: file, owner: file, name: m.Name, params: m.Params, result: m.Result, apiID: id, builtin: true, async: m.IsAsync, resultType: m.resultNode,
				platform: declarationPlatform(decl),
			})
		}
		return nil
	})
	bs.indexBuiltinPropertyNames()
	return err
}
