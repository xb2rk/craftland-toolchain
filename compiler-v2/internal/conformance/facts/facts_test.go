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

func TestFactRecord_F_M4A_002_StockManifestContract(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4A-002-stock-manifest-contract.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4A-002-stock-manifest-contract" {
		t.Fatalf("id=%q", rec.ID)
	}
	if rec.Method != "rea+ghidra+stock-run" {
		t.Fatalf("method=%q", rec.Method)
	}
	for _, needle := range []string{"ScriptManifest.json", "GraphID2Path", "GenManifestFile", "ModuleDepend"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if rec.Conclusion == "" || rec.SchemaImpact == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}
}

func TestFactRecord_F_M4A_003_StockOutputNaming(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4A-003-stock-output-naming.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4A-003-stock-output-naming" {
		t.Fatalf("id=%q", rec.ID)
	}
	if !strings.Contains(rec.Evidence, "ScriptManifest.json") {
		t.Fatalf("evidence missing manifest: %q", rec.Evidence)
	}
	if !strings.Contains(rec.Evidence, "./Assets/Lib.fcg") {
		t.Fatalf("evidence missing path: %q", rec.Evidence)
	}
	if rec.Conclusion == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}
}

func TestFactRecord_F_M4B_001_CompiledGraphProtobufWire(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-001-compiled-graph-protobuf-wire.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-001-compiled-graph-protobuf-wire" {
		t.Fatalf("id=%q", rec.ID)
	}
	if rec.Method != "rea+ghidra+stock-run-bytes" {
		t.Fatalf("method=%q", rec.Method)
	}
	for _, needle := range []string{"protobuf", "google.golang.org/protobuf", "2529", "2663", "TLV"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if rec.Conclusion == "" || rec.SchemaImpact == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}
}

func TestFactRecord_F_M4B_002_StockGraphProtobufObserved(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-002-stock-graph-protobuf-observed.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-002-stock-graph-protobuf-observed" {
		t.Fatalf("id=%q", rec.ID)
	}
	for _, needle := range []string{"u61z4Fw9Li9Bc3NldHMvTGliLmZjZw==", "Lib", "protobuf"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if rec.Conclusion == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}
}

func TestFactRecord_F_M4B_003_StockGraphNodeHeaderObserved(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-003-stock-graph-node-header-observed.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-003-stock-graph-node-header-observed" {
		t.Fatalf("id=%q", rec.ID)
	}
	for _, needle := range []string{"./Assets/Lib.fcg:4:2", "Count", "GetCount", "SetCount"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if rec.Conclusion == "" {
		t.Fatalf("incomplete fact: %+v", rec)
	}
}

func TestFactRecord_F_M4B_004_StockFCCBObserved(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-004-stock-fccb-observed.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-004-stock-fccb-observed" {
		t.Fatalf("id=%q", rec.ID)
	}
	for _, needle := range []string{".fccb", "./Assets/Comp.fcc", "./Assets/Alias.fcc", "0x9f8a57"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if rec.Method != "rea+ghidra+stock-run-bytes+protobuf-decode" {
		t.Fatalf("method=%q", rec.Method)
	}
}

func TestFactRecord_F_M4B_005_FCCBSuffixXref(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-005-fccb-suffix-xref.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-005-fccb-suffix-xref" {
		t.Fatalf("id=%q", rec.ID)
	}
	if rec.Method != "rea+ghidra" {
		t.Fatalf("method=%q", rec.Method)
	}
	for _, needle := range []string{".fccb", "0x9f8a57", "0x8abb56", "concatstring2"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
}

func TestFactRecord_F_M4B_003_SymbolsFixedIDDebt(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-003-symbols-fixedid-debt.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-003-symbols-fixedid-debt" {
		t.Fatalf("id=%q", rec.ID)
	}
	if rec.Method != "live-stock-oracle+binary-diff+rea-ghidra" {
		t.Fatalf("method=%q", rec.Method)
	}
	for _, needle := range []string{"215/215", "522/522", "GenCustomUID", "DAT_00f384c8", "100026", "100757", "100501", "100018", "100019", "100020", "CompileFunctionReturnTypeID"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if !strings.Contains(strings.ToLower(rec.Conclusion), "bridge") {
		t.Fatalf("conclusion should record bridge resolution: %q", rec.Conclusion)
	}
}

func TestFactRecord_F_M4B_006_FloatWire(t *testing.T) {
	rec, err := LoadJSON(filepath.Join("records", "F-M4B-006-float-wire.json"))
	if err != nil {
		t.Fatalf("load fact: %v", err)
	}
	if rec.ID != "F-M4B-006-float-wire" {
		t.Fatalf("id=%q", rec.ID)
	}
	for _, needle := range []string{"float32", "field 6", "v1 compwire/value.go"} {
		if !strings.Contains(rec.Evidence, needle) {
			t.Fatalf("evidence missing %q: %q", needle, rec.Evidence)
		}
	}
	if !strings.Contains(strings.ToUpper(rec.Conclusion), "RESOLVED") {
		t.Fatalf("conclusion should mark resolved: %q", rec.Conclusion)
	}
}
