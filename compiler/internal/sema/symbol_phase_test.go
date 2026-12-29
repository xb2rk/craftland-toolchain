package sema_test

import (
	"path/filepath"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
)

// T6 red tests: file topo order (V1 alloc.topoOrder semantics,
// over registry-resolved imports) and decl-level bulk named
// allocation in that order. Derived-type interning from
// signatures lands with the sema-derived-types family.

func modulePaths(mods []sema.Module) []string {
	out := make([]string, len(mods))
	for i, m := range mods {
		out[i] = m.Path
	}
	return out
}

func TestTopoOrderFixture(t *testing.T) {
	reg := buildFixtureRegistry(t)
	got := modulePaths(reg.TopoOrder())
	// DFS post-order: deps before dependents; outer loop and
	// tie-breaks by sorted path; builtin/editor imports are not
	// project files and never enter the order.
	want := []string{
		"project/AmbA.fcc",
		"project/AmbB.fcc",
		"project/DupAlias.fcg",
		"project/Escape.fcg",
		"project/Helper.fcg",
		"project/Types.fcc",
		"project/Main.fcg",
	}
	if len(got) != len(want) {
		t.Fatalf("TopoOrder = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("TopoOrder = %v, want %v", got, want)
		}
	}
	for _, m := range reg.TopoOrder() {
		if m.Origin != sema.OriginProject {
			t.Fatalf("topo order must contain project modules only, got %+v", m)
		}
	}
}

func TestTopoOrderCycleBreaksDeterministically(t *testing.T) {
	mk := func(path, other string) *ast.File {
		return &ast.File{Path: path, Imports: []*ast.ImportDecl{
			{Path: `"./` + other + `"`, Name: "Other"},
		}}
	}
	reg := sema.Build([]*ast.File{
		mk("project/A.fcg", "B.fcg"),
		mk("project/B.fcg", "A.fcg"),
	}, nil, nil, nil)
	got := modulePaths(reg.TopoOrder())
	want := []string{"project/B.fcg", "project/A.fcg"}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("cycle topo = %v, want %v (sorted outer, DFS post-order)", got, want)
	}
}

func findID(t *testing.T, reg *sema.Registry, kind sema.Kind, name string) sema.SymbolID {
	t.Helper()
	ents := reg.Entries(kind, name)
	if len(ents) == 0 {
		t.Fatalf("no entry for %v/%q", kind, name)
	}
	return ents[0].Symbol.ID
}

func TestAllocateNamedSymbols(t *testing.T) {
	reg := buildFixtureRegistry(t)
	al := alloc.New(uint64(dialect.IDFloor), nil)
	reg.AllocateNamedSymbols(al)
	if al.Exceeded() {
		t.Fatalf("allocator exceeded on fixture symbols")
	}

	typeID := findID(t, reg, sema.KindEnum, "ScoreRank")
	if id, ok := al.IDFor(alloc.SpaceType, typeID.String()); !ok || id == 0 {
		t.Errorf("enum ScoreRank must be allocated in SpaceType")
	}
	tupleID := findID(t, reg, sema.KindTuple, "ScorePair")
	if _, ok := al.IDFor(alloc.SpaceType, tupleID.String()); !ok {
		t.Errorf("tuple ScorePair must be allocated in SpaceType")
	}
	eventID := findID(t, reg, sema.KindEvent, "ScoreChanged")
	if _, ok := al.IDFor(alloc.SpaceEvent, eventID.String()); !ok {
		t.Errorf("header event must be allocated in SpaceEvent")
	}
	compID := findID(t, reg, sema.KindComponent, "ScoreView")
	foundProp := false
	for _, m := range reg.MembersOf(compID) {
		if m.ID.Name == "Value" {
			_, foundProp = al.IDFor(alloc.SpaceProp, m.ID.String())
		}
	}
	if !foundProp {
		t.Errorf("component field Value must be allocated in SpaceProp")
	}
	graphID := findID(t, reg, sema.KindGraph, "Helper")
	if _, ok := al.IDFor(alloc.SpaceType, graphID.String()); ok {
		t.Errorf("graph declarations get no Type-space ID (registration space)")
	}

	// Idempotent: a second pass returns the same IDs.
	before, _ := al.IDFor(alloc.SpaceType, typeID.String())
	reg.AllocateNamedSymbols(al)
	after, _ := al.IDFor(alloc.SpaceType, typeID.String())
	if before != after {
		t.Errorf("second symbol pass changed ID: %d -> %d", before, after)
	}
}

// The same file set in a different argument order must produce
// identical IDs: canonical order comes from topo+path sorting,
// never from slice position.
func TestSymbolPhaseOrderIndependentOfFileOrder(t *testing.T) {
	build := func(projectPaths []string) (*sema.Registry, sema.SymbolID) {
		project := parseFixture(t, projectPaths...)
		builtin := parseFixture(t, "builtin/StdLibrary.fcc", "builtin/Shared.fcc")
		editor := parseFixture(t, "editor/Shared.fcc")
		for _, f := range append(builtin, editor...) {
			f.Path = filepath.Base(f.Path)
		}
		reg := sema.Build(project, builtin, editor, nil)
		return reg, findID(t, reg, sema.KindEnum, "ScoreRank")
	}
	names := []string{
		"project/Main.fcg", "project/Helper.fcg", "project/Types.fcc",
		"project/AmbA.fcc", "project/AmbB.fcc", "project/DupAlias.fcg",
		"project/Escape.fcg",
	}
	rev := make([]string, len(names))
	for i, n := range names {
		rev[len(names)-1-i] = n
	}
	regA, idA := build(names)
	regB, idB := build(rev)
	if idA != idB {
		t.Fatalf("identity drift between builds: %v vs %v", idA, idB)
	}
	alA := alloc.New(uint64(dialect.IDFloor), nil)
	regA.AllocateNamedSymbols(alA)
	alB := alloc.New(uint64(dialect.IDFloor), nil)
	regB.AllocateNamedSymbols(alB)
	a, _ := alA.IDFor(alloc.SpaceType, idA.String())
	b, _ := alB.IDFor(alloc.SpaceType, idB.String())
	if a == 0 || a != b {
		t.Fatalf("ScoreRank IDs differ by input order: %d vs %d", a, b)
	}
}
