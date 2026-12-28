package ir

import "testing"

func TestProgramModuleShape(t *testing.T) {
	p := Program{Modules: []Module{{Kind: ModuleGraph, Path: "main.fcg", Graph: &Graph{Name: "Main"}}}}
	if len(p.Modules) != 1 || p.Modules[0].Graph.Name != "Main" {
		t.Fatalf("unexpected program: %+v", p)
	}
}
