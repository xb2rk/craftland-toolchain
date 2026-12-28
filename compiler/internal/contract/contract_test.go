package contract_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"craftland/compiler/internal/contract"
)

// fixtureDiag mirrors the JSON shape in
// testdata/core/contract-diag/cases.json. Tests convert it to the
// typed contract types so the fixture exercises the public API
// exactly as a phase producer would use it.
type fixtureSpan struct {
	File      contract.FileID `json:"file"`
	Path      string          `json:"path"`
	StartByte int             `json:"startByte"`
	EndByte   int             `json:"endByte"`
	StartLine int             `json:"startLine"`
	StartCol  int             `json:"startCol"`
}

type fixtureDiag struct {
	Rule     contract.RuleID   `json:"rule"`
	Severity contract.Severity `json:"severity"`
	Phase    contract.Phase    `json:"phase"`
	Message  string            `json:"message"`
	Span     fixtureSpan       `json:"span"`
}

func (d fixtureDiag) diag() contract.Diagnostic {
	return contract.Diagnostic{
		Rule:     d.Rule,
		Severity: d.Severity,
		Phase:    d.Phase,
		Message:  d.Message,
		Span: contract.Span{
			File:      d.Span.File,
			Path:      d.Span.Path,
			StartByte: d.Span.StartByte,
			EndByte:   d.Span.EndByte,
			StartLine: d.Span.StartLine,
			StartCol:  d.Span.StartCol,
		},
	}
}

type fixtureCase struct {
	Name             string        `json:"name"`
	Input            []fixtureDiag `json:"input"`
	ExpectedMessages []string      `json:"expectedMessages"`
}

type fixtureFile struct {
	Cases []fixtureCase `json:"cases"`
}

func loadFixture(t *testing.T) fixtureFile {
	t.Helper()
	// Test cwd is this package dir; the fixture lives at the module
	// testdata root (compiler/testdata/core/contract-diag).
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "contract-diag", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixtureFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	return f
}

func messages(items []contract.Diagnostic) []string {
	out := make([]string, len(items))
	for i, d := range items {
		out[i] = d.Message
	}
	return out
}

// TestBagFixtureCases pins dedupe and insertion order against the
// declarative fixture: exact duplicates collapse, a different
// message at the same rule+span survives, and Items keeps
// first-insertion order (Sorted is the explicit reordering API).
func TestBagFixtureCases(t *testing.T) {
	for _, tc := range loadFixture(t).Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var bag contract.Bag
			for _, in := range tc.Input {
				bag.Add(in.diag())
			}
			if got := messages(bag.Items()); !reflect.DeepEqual(got, tc.ExpectedMessages) {
				t.Fatalf("messages = %v, want %v", got, tc.ExpectedMessages)
			}
		})
	}
}

func TestBagHelpersAndHasErrors(t *testing.T) {
	var bag contract.Bag
	bag.Warningf(contract.RuleSourcePath, contract.PhaseSource, contract.Span{Path: "a.fcg"}, "odd path %q", "a.fcg")
	if bag.HasErrors() {
		t.Fatal("warning-only bag must not HasErrors")
	}
	bag.Errorf(contract.RuleSourceRead, contract.PhaseSource, contract.Span{Path: "a.fcg"}, "read %s: %d", "a.fcg", 42)
	if !bag.HasErrors() {
		t.Fatal("error bag must HasErrors")
	}
	items := bag.Items()
	if len(items) != 2 {
		t.Fatalf("len = %d, want 2", len(items))
	}
	if items[0].Severity != contract.SeverityWarning || items[1].Severity != contract.SeverityError {
		t.Fatalf("severities = %v, %v", items[0].Severity, items[1].Severity)
	}
	if items[1].Message != "read a.fcg: 42" {
		t.Fatalf("formatted message = %q", items[1].Message)
	}
}

func TestBagCopyAndNilSafe(t *testing.T) {
	var nilBag *contract.Bag
	nilBag.Add(contract.Diagnostic{Rule: contract.RuleSourceRead, Severity: contract.SeverityError})
	nilBag.Errorf(contract.RuleSourceRead, contract.PhaseSource, contract.Span{}, "boom")
	if nilBag.HasErrors() {
		t.Fatal("nil bag must not HasErrors")
	}
	if nilBag.Items() != nil || nilBag.Sorted() != nil {
		t.Fatal("nil bag Items/Sorted must be nil")
	}

	var bag contract.Bag
	bag.Error(contract.RuleSourceRead, contract.PhaseSource, contract.Span{Path: "a.fcg"}, "boom")
	items := bag.Items()
	items[0].Message = "mutated"
	if bag.Items()[0].Message != "boom" {
		t.Fatal("Items must return a defensive copy")
	}
}

func TestBagSortedDeterministic(t *testing.T) {
	var bag contract.Bag
	bag.Error(contract.RuleSourceRead, contract.PhaseSource, contract.Span{Path: "b.fcg", StartLine: 1, StartCol: 1}, "b1")
	bag.Error(contract.RuleSourceRead, contract.PhaseSource, contract.Span{Path: "a.fcg", StartLine: 9, StartCol: 1}, "a9")
	bag.Error(contract.RuleSourcePath, contract.PhaseSource, contract.Span{Path: "a.fcg", StartLine: 2, StartCol: 4}, "a2")
	bag.Error(contract.RuleSourceRead, contract.PhaseSource, contract.Span{Path: "a.fcg", StartLine: 2, StartCol: 4}, "a2-read")

	want := []string{"a2", "a2-read", "a9", "b1"}
	if got := messages(bag.Sorted()); !reflect.DeepEqual(got, want) {
		t.Fatalf("Sorted = %v, want %v", got, want)
	}
	// Sorted must not reorder the bag itself.
	if got := messages(bag.Items()); !reflect.DeepEqual(got, []string{"b1", "a9", "a2", "a2-read"}) {
		t.Fatalf("Items after Sorted = %v", got)
	}
}

func TestDigest(t *testing.T) {
	a := contract.SumSHA256([]byte("hello"))
	b := contract.SumSHA256([]byte("hello"))
	c := contract.SumSHA256([]byte("hello2"))
	if a != b {
		t.Fatal("same input must produce same digest")
	}
	if a == c {
		t.Fatal("different input must produce different digest")
	}
	if a.IsZero() || len(a.String()) != 64 {
		t.Fatalf("digest string = %q", a.String())
	}
	// Length-prefixing must prevent part-boundary ambiguity.
	if contract.SumParts([]byte("ab"), []byte("c")) == contract.SumParts([]byte("a"), []byte("bc")) {
		t.Fatal("SumParts must be length-prefixed")
	}
	if contract.SumParts() == (contract.Digest{}) {
		t.Fatal("empty SumParts must still produce a digest")
	}
	neg := contract.IDBytes(-1)
	if len(neg) != 8 {
		t.Fatalf("IDBytes len = %d, want 8", len(neg))
	}
	for _, by := range neg {
		if by != 0xff {
			t.Fatalf("IDBytes(-1) = %v, want two's complement 0xff bytes", neg)
		}
	}
}

func TestSortedKeys(t *testing.T) {
	got := contract.SortedKeys(map[string]int{"b": 1, "a": 2})
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Fatalf("SortedKeys = %v", got)
	}
	if got := contract.SortedKeys(map[string]int(nil)); len(got) != 0 {
		t.Fatalf("SortedKeys(nil) = %v, want empty", got)
	}
}
