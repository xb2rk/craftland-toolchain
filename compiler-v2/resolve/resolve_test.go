package resolve

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/parser"
)

func parseInput(t *testing.T, path string, origin Origin, src string) FileInput {
	t.Helper()
	f, diags := parser.Parse([]byte(src), 1)
	if len(diags) != 0 {
		t.Fatalf("parse %s: %+v", path, diags)
	}
	return FileInput{Path: path, Origin: origin, File: f}
}

func TestIndexInternAndOrderDeterminism(t *testing.T) {
	lib := parseInput(t, "StdLibrary.fcc", OriginLibrary, "func Abs(v int) int\n")
	main := parseInput(t, "Main.fcg", OriginAsset, "import \"StdLibrary.fcc\" as Std\nstatic graph G { Count int = 0 func Run() {} }")
	a, da := NewIndex([]FileInput{main, lib})
	b, db := NewIndex([]FileInput{lib, main})
	if len(da) != 0 || len(db) != 0 {
		t.Fatalf("diags = %+v / %+v", da, db)
	}
	if a.Checksum() != b.Checksum() {
		t.Fatal("index order depends on input order")
	}
	if a.SymbolCount() != 4 { // Abs, G, Count, Run
		t.Fatalf("symbol count = %d, want 4", a.SymbolCount())
	}
	unit, diags := ResolveUnit(main, a)
	if len(diags) != 0 || len(unit.Imports) != 1 || unit.Imports[0].TargetFile != "StdLibrary.fcc" {
		t.Fatalf("resolve unit = %+v diags=%+v", unit, diags)
	}
}

func TestIndexCaseFoldImportAndAmbiguity(t *testing.T) {
	lib := parseInput(t, "StdLibrary.fcc", OriginLibrary, "func Abs(v int) int\n")
	main := parseInput(t, "Main.fcg", OriginAsset, "import \"STDLIBRARY.fcc\" as Std\n")
	idx, _ := NewIndex([]FileInput{lib, main})
	unit, diags := ResolveUnit(main, idx)
	if len(diags) != 0 || unit.Imports[0].TargetFile != "StdLibrary.fcc" {
		t.Fatalf("case-fold import failed: %+v %+v", unit, diags)
	}
	other := parseInput(t, "Other/StdLibrary.fcc", OriginAsset, "func Abs(v int) int\n")
	ambMain := parseInput(t, "Amb.fcg", OriginAsset, "import \"Shared/StdLibrary.fcc\" as Std\n")
	ambIdx, _ := NewIndex([]FileInput{lib, other, ambMain})
	_, ambDiags := ResolveUnit(ambMain, ambIdx)
	if len(ambDiags) == 0 {
		t.Fatal("ambiguous basename import accepted")
	}
}

func TestIndexReportsDuplicateDeclaration(t *testing.T) {
	main := parseInput(t, "Main.fcg", OriginAsset, "static graph G { func Run() {} func Run() {} }")
	_, diags := NewIndex([]FileInput{main})
	if len(diags) == 0 || diags[0].Code != contract.DiagDuplicateDeclaration {
		t.Fatalf("duplicate declaration not reported: %+v", diags)
	}
}

func TestIndexDuplicateEventAcrossFilesAllowed(t *testing.T) {
	a := parseInput(t, "EventOne.fcc", OriginAsset, "event OnPing(value int)\n")
	b := parseInput(t, "EventTwo.fcc", OriginAsset, "event OnPing(value int)\n")
	_, diags := NewIndex([]FileInput{a, b})
	if len(diags) != 0 {
		t.Fatalf("duplicate event rejected before signature check: %+v", diags)
	}
	_ = ast.DeclEvent
}

func TestCheckImportCyclesDetectsSelfAndMultiNodeCycles(t *testing.T) {
	resolveSet := func(sources map[string]string) []contract.Diagnostic {
		var inputs []FileInput
		for path, src := range sources {
			inputs = append(inputs, parseInput(t, path, OriginAsset, src))
		}
		idx, _ := NewIndex(inputs)
		var units []ResolvedUnit
		var all []contract.Diagnostic
		for _, in := range inputs {
			u, diags := ResolveUnit(in, idx)
			units = append(units, u)
			all = append(all, diags...)
		}
		return append(all, CheckImportCycles(units)...)
	}
	// Acyclic chain must not be flagged (false-positive guard).
	if diags := resolveSet(map[string]string{
		"A.fcg": `import "B.fcc" as B`,
		"B.fcc": `import "C.fcc" as C`,
		"C.fcc": "",
	}); len(diags) != 0 {
		t.Fatalf("acyclic graph flagged: %+v", diags)
	}
	// Two-node cycle and self-import must both be rejected with typed code.
	diags := resolveSet(map[string]string{
		"X.fcg":    `import "Y.fcc" as Y`,
		"Y.fcc":    `import "X.fcg" as X`,
		"Self.fcg": `import "Self.fcg" as S`,
	})
	if len(diags) != 2 {
		t.Fatalf("expected 2 cycle diagnostics, got %+v", diags)
	}
	for _, d := range diags {
		if d.Code != contract.DiagImportCycle || !d.Code.IsKnown() {
			t.Fatalf("unexpected cycle diagnostic: %+v", d)
		}
	}
}
