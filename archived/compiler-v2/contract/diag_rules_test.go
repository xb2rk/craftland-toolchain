package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestEmbeddedCatalogMatchesLabCatalog guards regen drift: the embedded
// production table must equal lab/oracle/catalog.json code-for-code.
func TestEmbeddedCatalogMatchesLabCatalog(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	data, err := os.ReadFile(filepath.Join(root, "lab", "oracle", "catalog.json"))
	if err != nil {
		t.Skipf("lab catalog not present: %v", err)
	}
	var lab struct {
		Codes []struct {
			Code     string `json:"code"`
			Template string `json:"template"`
		} `json:"codes"`
	}
	if err := json.Unmarshal(data, &lab); err != nil {
		t.Fatal(err)
	}
	if len(lab.Codes) != RuleCatalogCount {
		t.Fatalf("lab catalog has %d codes, embedded table has %d (regenerate)", len(lab.Codes), RuleCatalogCount)
	}
	for _, c := range lab.Codes {
		id, ok := RuleByCode(c.Code)
		if !ok {
			t.Fatalf("embedded catalog missing %s", c.Code)
		}
		info, _ := id.Info()
		if info.Template != c.Template {
			t.Fatalf("%s template drift: embedded %q lab %q", c.Code, info.Template, c.Template)
		}
	}
	for id := RuleID(1); id <= RuleID(RuleCatalogCount); id++ {
		if !id.IsKnown() {
			t.Fatalf("rule %d not registered", id)
		}
	}
	if RuleInternalWireSchema.IsKnown() != true || RuleInternalProof.IsKnown() != true {
		t.Fatal("internal rules must be registered")
	}
	if RuleInternalWireSchema.StockCode() != "" {
		t.Fatal("internal rule must not impersonate a stock code")
	}
}
