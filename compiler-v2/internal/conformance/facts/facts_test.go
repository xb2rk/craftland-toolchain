package facts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFactRecord_F_M4A_001_StockIdentity(t *testing.T) {
	// This test is the repro/validation anchor for the recorded REA/Ghidra fact.
	// It proves the fact record exists, is well-formed, and cites REA/Ghidra evidence.
	rec, err := LoadJSON(filepath.Join("records", "F-M4A-001-stock-identity.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}

	if rec.ID != "F-M4A-001-stock-identity" {
		t.Fatalf("id=%q", rec.ID)
	}
	if rec.Method != "rea+ghidra" {
		t.Fatalf("method=%q want rea+ghidra", rec.Method)
	}
	if !strings.Contains(strings.ToLower(rec.Tool), "ghidra") {
		t.Fatalf("tool should cite ghidra: %q", rec.Tool)
	}
	if !strings.Contains(rec.Evidence, "3349e38d80fb38ed15418eaa0f4301e2ccd7f912197b767beca06762e1d1108c") {
		t.Fatalf("evidence missing pinned sha256: %q", rec.Evidence)
	}
	if !strings.Contains(rec.Evidence, "procedure_count=24801") {
		t.Fatalf("evidence missing REA/Ghidra overview fact: %q", rec.Evidence)
	}
	if rec.Conclusion == "" || rec.Question == "" || rec.Input == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}

	// Round-trip through SaveJSON to prove the harness can persist facts.
	out := filepath.Join(t.TempDir(), "copy.json")
	if err := SaveJSON(out, rec); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), rec.ID) {
		t.Fatalf("saved json missing id: %s", string(b))
	}
}
