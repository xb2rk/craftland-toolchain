package backend_test

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/sema"
)

// TestRenderDiagnosticsJSONShape pins the editor-facing
// JSON contract: stock code via the same presentation
// table, rule/kind preserved, stock line/col conventions
// (line as printed, column 0-based), absolute path,
// unmapped errors kept with empty code, syntax flagged.
func TestRenderDiagnosticsJSONShape(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "proj")
	mapped := stockDiagSpan(sema.RuleSemaPlatform,
		"Cannot access a client-only API", "Assets/Graph.fcg", 6, 5, sema.DiagKindPlatformClientOnly)
	unmapped := stockDiagSpan(contract.RuleID("validate.invalid"), "validate: bad", "Assets/Graph.fcg", 3, 2)
	syntax := stockDiagSpan(contract.RuleFrontendParseError, "mismatched input", "Assets/Graph.fcg", 1, 1)
	out := backend.RenderDiagnosticsJSON([]contract.Diagnostic{unmapped, mapped, syntax}, dir, false)
	var doc struct {
		Version  int  `json:"version"`
		OK       bool `json:"ok"`
		Errors   int  `json:"totalErrors"`
		Warnings int  `json:"totalWarnings"`
		Diags    []struct {
			Severity string `json:"severity"`
			Code     string `json:"code"`
			Rule     string `json:"rule"`
			Kind     string `json:"kind"`
			Message  string `json:"message"`
			Path     string `json:"path"`
			Line     int    `json:"line"`
			Column   int    `json:"column"`
			Syntax   bool   `json:"syntax"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, out)
	}
	if doc.Version != 1 || doc.OK || doc.Errors != 3 || doc.Warnings != 0 {
		t.Fatalf("header = %+v", doc)
	}
	if len(doc.Diags) != 3 {
		t.Fatalf("diags = %d, want 3 (sorted by position): %+v", len(doc.Diags), doc.Diags)
	}
	// Sorted by (path, line, col): syntax(1,1), unmapped(3,2), mapped(6,5).
	if doc.Diags[0].Syntax != true || doc.Diags[0].Code != "" {
		t.Errorf("diag0 = %+v, want syntax unflagged-code", doc.Diags[0])
	}
	if doc.Diags[1].Code != "" || doc.Diags[1].Rule != "validate.invalid" {
		t.Errorf("diag1 = %+v, want unmapped with rule preserved", doc.Diags[1])
	}
	m := doc.Diags[2]
	if m.Code != "Error_CallNonServerMetaWithServer" || m.Rule != string(sema.RuleSemaPlatform) ||
		m.Kind != string(sema.DiagKindPlatformClientOnly) || m.Line != 6 || m.Column != 4 {
		t.Errorf("mapped diag = %+v", m)
	}
	if want := filepath.Join(dir, "Assets", "Graph.fcg"); m.Path != filepath.ToSlash(want) {
		t.Errorf("path = %q, want abs %q", m.Path, want)
	}
}

// The JSON surface must not inherit the text 20-error cap:
// editors render their own Problems list and need the
// complete bag.
func TestRenderDiagnosticsJSONNoErrorCap(t *testing.T) {
	dir := t.TempDir()
	var diags []contract.Diagnostic
	for i := 0; i < 25; i++ {
		diags = append(diags, stockDiagSpan(sema.RuleSemaUnresolvedName,
			fmt.Sprintf("unresolved %d", i), "Assets/Graph.fcg", i+1, 1))
	}
	out := backend.RenderDiagnosticsJSON(diags, dir, false)
	var doc struct {
		Errors int `json:"totalErrors"`
		Diags  []struct {
			Code string `json:"code"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Errors != 25 || len(doc.Diags) != 25 {
		t.Fatalf("errors=%d diags=%d, want 25/25 (uncapped)", doc.Errors, len(doc.Diags))
	}
	if doc.Diags[0].Code != "Error_IdentifierUndefined" {
		t.Errorf("code = %q, want rule-default mapping", doc.Diags[0].Code)
	}
}
