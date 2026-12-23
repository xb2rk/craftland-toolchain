package toolchain

import (
	"sort"
	"strings"
	"sync/atomic"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/parser"
)

// LibraryASTs returns the parsed toolchain library files, parsing
// them exactly once per Generation (first call wins; later calls
// return the cache). Files are in sorted-path order regardless of
// worker count. Parse diagnostics are returned alongside and are
// identical on every call.
func (g *Generation) LibraryASTs(workers int) ([]*ast.File, []contract.Diagnostic) {
	if g == nil {
		return nil, nil
	}
	g.libASTOnce.Do(func() {
		items := make([]srcText, len(g.Libraries))
		for i, lib := range g.Libraries {
			items[i] = srcText{path: lib.Path, text: string(lib.Bytes)}
		}
		g.libAST, g.libASTDiags = parseSources(items, workers)
	})
	return g.libAST, append([]contract.Diagnostic(nil), g.libASTDiags...)
}

// EditorASTs returns the parsed EditorGen .fcc files from the
// Manager-backed snapshot, cached the same way as LibraryASTs.
func (g *Generation) EditorASTs(workers int) ([]*ast.File, []contract.Diagnostic) {
	if g == nil || g.Editor == nil {
		return nil, nil
	}
	g.editorOnce.Do(func() {
		var items []srcText
		for path, f := range g.Editor.Sources {
			if strings.EqualFold(pathExtOf(path), ".fcc") {
				items = append(items, srcText{path: path, text: string(f.Bytes)})
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].path < items[j].path })
		g.editorAST, g.editorDiags = parseSources(items, workers)
	})
	return g.editorAST, append([]contract.Diagnostic(nil), g.editorDiags...)
}

type srcText struct {
	path string
	text string
}

func pathExtOf(p string) string {
	if i := strings.LastIndex(p, "."); i >= 0 {
		return p[i:]
	}
	return ""
}

// parseSources parses sources in parallel into indexed slots and
// returns files in input order plus all diagnostics (unsorted;
// callers merge into a diag.Collector which canonicalizes).
func parseSources(items []srcText, workers int) ([]*ast.File, []contract.Diagnostic) {
	files := make([]*ast.File, len(items))
	diags := make([][]contract.Diagnostic, len(items))
	if workers <= 0 {
		workers = 4
	}
	if workers > len(items) {
		workers = len(items)
	}
	run := func(i int) {
		f, ds := parser.Parse(items[i].path, items[i].text)
		files[i] = f
		diags[i] = ds
	}
	if workers <= 1 {
		for i := range items {
			run(i)
		}
	} else {
		var next atomic.Int64
		done := make(chan struct{}, workers)
		for w := 0; w < workers; w++ {
			go func() {
				for {
					i := int(next.Add(1) - 1)
					if i >= len(items) {
						break
					}
					run(i)
				}
				done <- struct{}{}
			}()
		}
		for w := 0; w < workers; w++ {
			<-done
		}
	}
	var all []contract.Diagnostic
	for _, ds := range diags {
		all = append(all, ds...)
	}
	return files, all
}
