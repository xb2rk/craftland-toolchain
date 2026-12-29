package parity

import (
	"encoding/base64"
	"testing"

	"craftland/compiler/internal/wire"
)

// TestCanonicalPathFoldRules pins the ordered path-fold table
// (Phase 10.4): one case per rule ID plus the no-fold fallback.
// The equivalence definition is the table — if a rule's
// behavior changes, this test names the rule that moved.
func TestCanonicalPathFoldRules(t *testing.T) {
	blob := base64.StdEncoding.EncodeToString([]byte("C:/work/Assets/Main.fcg"))
	cases := []struct {
		name  string
		field wire.Field
		in    string
		want  string
	}{
		// canon.path.position
		{"position originalscriptpath abs", wire.Assembly_OriginalScriptPath, "C:/work/Assets/Main.fcg", "Assets/Main.fcg"},
		{"position funccaller id suffix", wire.FuncCaller_ID, "./Assets/Main.fcg:12:3", "Assets/Main.fcg:12:3"},
		{"position vardef backslash", wire.VarDef_ID, `C:\work\Assets\Main.fcg`, "Assets/Main.fcg"},
		{"position varvalue declpos", wire.VarValue_StringValue, "C:/work/Assets/Main.fcg:1:2", "Assets/Main.fcg:1:2"},
		// canon.path.blob-varvalue
		{"blob varvalue", wire.VarValue_StringValue, blob, "Assets/Main.fcg"},
		// canon.path.blob-graph-id
		{"blob graph id", wire.Graph_ID, blob, "path:Assets/Main.fcg"},
		// fallback: no rule folds
		{"fallback graph id non-path", wire.Graph_ID, "own://x", "own://x"},
		{"fallback path without Assets", wire.Assembly_OriginalScriptPath, "Other/Thing.fcg", "Other/Thing.fcg"},
		{"fallback varvalue plain", wire.VarValue_StringValue, "plain", "plain"},
		{"fallback non-path field", wire.Graph_Name, "C:/work/Assets/Main.fcg", "C:/work/Assets/Main.fcg"},
	}
	for _, tc := range cases {
		if got := canonicalPathString(tc.field, tc.in); got != tc.want {
			t.Errorf("%s: canonicalPathString(%v, %q) = %q, want %q", tc.name, tc.field, tc.in, got, tc.want)
		}
	}
	// The rule IDs themselves are the contract: renaming or
	// dropping a rule must be a deliberate, reviewed change.
	wantIDs := []string{"canon.path.position", "canon.path.blob-varvalue", "canon.path.blob-graph-id"}
	if len(pathFoldRules) != len(wantIDs) {
		t.Fatalf("pathFoldRules = %d rules, want %d", len(pathFoldRules), len(wantIDs))
	}
	for i, want := range wantIDs {
		if pathFoldRules[i].id != want {
			t.Errorf("pathFoldRules[%d].id = %q, want %q", i, pathFoldRules[i].id, want)
		}
		if pathFoldRules[i].why == "" {
			t.Errorf("pathFoldRules[%d] (%s) has empty why", i, want)
		}
	}
}
