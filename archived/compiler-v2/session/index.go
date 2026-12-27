package session

import (
	"path/filepath"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/ir"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/source"
)

// BuildCallIndex constructs the cross-graph call surface of one parsed and
// bound project snapshot. Graph identity uses the stock-observed display path
// contract (F-M4A-003); IDs are key-addressed and never depend on file order.
func BuildCallIndex(files []source.File, parsed []*ast.File, bound []*sema.BoundFile, prefixHex string) lower.CallIndex {
	out := lower.CallIndex{}
	for i, f := range files {
		if filepath.Ext(f.Path) != ".fcg" || parsed[i] == nil || bound[i] == nil {
			continue
		}
		spanFn := lower.SpanFunc(f.Path, f.Bytes)
		ig := lower.ImportedGraph{
			GraphID:     emit.GraphIDFromPath("./Assets/"+filepath.Base(f.Path), prefixHex),
			FuncSpans:   map[string]string{},
			ReturnTypes: map[string]ir.TypeID{},
		}
		if ti, ok := bound[i].Types[graphNameOf(parsed[i])]; ok {
			ig.NumericID = ti.ID
		}
		for _, d := range parsed[i].Decls {
			g, ok := d.(*ast.GraphDecl)
			if !ok {
				continue
			}
			for _, m := range g.Decls {
				fn, ok := m.(*ast.FuncDecl)
				if !ok {
					continue
				}
				sp := fn.NameSpan
				if sp.Start == 0 && sp.End == 0 {
					sp = fn.Span
				}
				ig.FuncSpans[fn.Name] = spanFn(sp)
				if fn.Result != nil {
					key := fn.Result.Name
					if len(fn.Result.Args) > 0 {
						key = sema.TypeSpellingOf(*fn.Result)
					}
					if ti, ok := bound[i].Types[key]; ok {
						ig.ReturnTypes[fn.Name] = ir.TypeID(ti.ID)
					}
				}
			}
		}
		out[baseNameNoExt(f.Path)] = ig
	}
	return out
}

func graphNameOf(f *ast.File) string {
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GraphDecl); ok {
			return g.Name
		}
	}
	return ""
}

func baseNameNoExt(p string) string {
	b := filepath.Base(p)
	return b[:len(b)-len(filepath.Ext(b))]
}
