package compiler

import (
	"craftland/compiler/internal/syntax"
	"fmt"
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
	bs.nominalBases = map[string]string{}
	bs.libraries = map[string]bool{}
	bs.components = map[string]bool{}
	bs.componentBases = map[string][]string{}
	bs.listeners = map[string][]listenerSignature{}
	bs.declarationFiles = map[string]*syntax.FileIndex{}
	var parser sourceParser
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		file := filepath.Base(path)
		if !strings.EqualFold(filepath.Ext(file), ".fcc") {
			return nil
		}
		if bs.libraries[file] {
			return fmt.Errorf("ambiguous builtin library %q", file)
		}
		bs.libraries[file] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		root, errs := parser.parse(string(data))
		if errs != 0 {
			return nil
		} // no signature witness from recovered trees
		fi := syntax.IndexParsedFile(file, digestHex(data), root, errs)
		bs.declarationFiles[file] = fi
		for _, d := range fi.Decls {
			switch d.Kind {
			case "type":
				if d.Name != "" && d.NominalBase != "" && bs.TypesByName[d.Name] != 0 {
					bs.nominalBases[d.Name] = d.NominalBase
				}
			case "component":
				if d.Name != "" {
					bs.components[d.Name] = true
					bs.componentBases[d.Name] = append(bs.componentBases[d.Name], d.ComponentBases...)
					bs.readBuiltinProperties(file, d)
				}
			case "event":
				if id := bs.EventsByFile[file][d.Name]; id != 0 {
					bs.listeners[d.Name] = append(bs.listeners[d.Name], listenerSignature{
						module: file, id: id, params: d.Params, platform: d.Platform,
					})
				}
			case "func":
				if id, ok := bs.APIsByFile[file][d.Name]; ok {
					m := d.Members[0]
					bs.callables[m.Name] = append(bs.callables[m.Name], callable{
						file: file, owner: file, name: m.Name, params: m.Params, result: m.Result, apiID: id, builtin: true, async: m.IsAsync, resultType: m.ResultNode,
						platform: d.Platform,
					})
				}
			}
		}
		return nil
	})
	bs.indexBuiltinPropertyNames()
	return err
}
