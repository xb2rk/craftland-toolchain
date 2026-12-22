package loader

import (
	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/syntax"
	"crypto/sha256"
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
func LoadCallables(dir string, bs *BuiltinSymbol) error {
	bs.Callables = map[string][]Callable{}
	bs.Properties = map[string][]BuiltinProperty{}
	bs.NominalBases = map[string]string{}
	bs.Libraries = map[string]bool{}
	bs.Components = map[string]bool{}
	bs.ComponentBases = map[string][]string{}
	bs.Listeners = map[string][]ListenerSignature{}
	bs.DeclarationFiles = map[string]*syntax.FileIndex{}
	var src parser.Source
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
		if bs.Libraries[file] {
			return fmt.Errorf("ambiguous builtin library %q", file)
		}
		bs.Libraries[file] = true
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree, errs := src.Parse(string(data))
		if errs != 0 {
			return nil
		} // no signature witness from recovered trees
		root := syntax.Build(tree, src.RuleNames())
		fi := syntax.IndexParsedFile(file, fmt.Sprintf("%x", sha256.Sum256(data)), root, errs)
		bs.DeclarationFiles[file] = fi
		for _, d := range fi.Decls {
			switch d.Kind {
			case "type":
				if d.Name != "" && d.NominalBase != "" && bs.TypesByName[d.Name] != 0 {
					bs.NominalBases[d.Name] = d.NominalBase
				}
			case "component":
				if d.Name != "" {
					bs.Components[d.Name] = true
					bs.ComponentBases[d.Name] = append(bs.ComponentBases[d.Name], d.ComponentBases...)
					bs.readBuiltinProperties(file, d)
				}
			case "event":
				if id := bs.EventsByFile[file][d.Name]; id != 0 {
					bs.Listeners[d.Name] = append(bs.Listeners[d.Name], ListenerSignature{
						Module: file, ID: id, Params: d.Params, Platform: d.Platform,
					})
				}
			case "func":
				if id, ok := bs.APIsByFile[file][d.Name]; ok {
					m := d.Members[0]
					bs.Callables[m.Name] = append(bs.Callables[m.Name], Callable{
						File: file, Owner: file, Name: m.Name, Params: m.Params, Result: m.Result, APIID: id, Builtin: true, Async: m.IsAsync, ResultType: m.ResultNode,
						Platform: d.Platform,
					})
				}
			}
		}
		return nil
	})
	bs.indexBuiltinPropertyNames()
	return err
}
