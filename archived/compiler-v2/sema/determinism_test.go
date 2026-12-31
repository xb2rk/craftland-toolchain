package sema_test

import (
	"reflect"
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
)

// Binding the same inputs twice (and with file order permuted) must produce
// identical diagnostic rule/message sequences: no map-iteration leakage.
func TestBindProjectDeterministic(t *testing.T) {
	ix := aliasTestIndex()
	header := sema.Input{Path: "Header.fcc", Bytes: []byte("alias NumberLike = int | float\n")}
	graph := sema.Input{Path: "Graph.fcg", Bytes: []byte(`
static graph G {
  func Run() {
    var x int = true
    var y = Missing
  }
}
`)}
	run := func(inputs []sema.Input) []string {
		parsed := make([]*ast.File, len(inputs))
		for i, in := range inputs {
			pf, diags := parser.Parse(in.Bytes, contract.FileID(1))
			if len(diags) != 0 {
				t.Fatalf("parse %s: %+v", in.Path, diags)
			}
			parsed[i] = pf
		}
		_, diags := sema.BindProject(ix, nil, inputs, parsed, 0, nil)
		out := make([]string, 0, len(diags))
		for _, d := range diags {
			out = append(out, d.Rule.String()+"|"+d.Message)
		}
		return out
	}
	first := run([]sema.Input{header, graph})
	if len(first) == 0 {
		t.Fatal("expected diagnostics from deliberately broken graph")
	}
	second := run([]sema.Input{header, graph})
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeat bind diverged:\nfirst=%v\nsecond=%v", first, second)
	}
	permuted := run([]sema.Input{graph, header})
	if !reflect.DeepEqual(first, permuted) {
		t.Fatalf("permuted input order diverged:\nfirst=%v\npermuted=%v", first, permuted)
	}
}
