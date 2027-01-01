package backend_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/source"
)

// Candidate golden bundles: for every oracle seed stock
// accepted, the candidate's bundle files must hash exactly
// to the committed goldens (lab/stock-oracle/
// candidate-goldens.json). The diag sweep only checks
// accept/reject on those rows; this gate pins the emitted
// bytes so bundle regressions fail CI even without a stock
// install (the release pin makes the compile hermetic).
// Regenerate after an intentional output change with
// UPDATE_CANDIDATE_GOLDENS=1 and review the diff.
func TestCandidateGoldenBundles(t *testing.T) {
	env := loadOracleTestEnv(t)
	goldenPath := filepath.Join(env.repoRoot, "lab", "stock-oracle", "candidate-goldens.json")
	update := os.Getenv("UPDATE_CANDIDATE_GOLDENS") != ""
	goldens := map[string]map[string]string{}
	if !update {
		data, err := os.ReadFile(goldenPath)
		if err != nil {
			t.Fatalf("read candidate goldens: %v (regenerate with UPDATE_CANDIDATE_GOLDENS=1)", err)
		}
		if err := json.Unmarshal(data, &goldens); err != nil {
			t.Fatalf("parse candidate goldens: %v", err)
		}
	}
	checked := 0
	for _, seed := range env.seeds {
		if seed.Run != nil && !*seed.Run {
			continue
		}
		row, ok := env.matrix[seed.Case]
		if !ok || !row.SetupOk || row.Exit != 0 {
			continue
		}
		checked++
		t.Run(seed.Case, func(t *testing.T) {
			gen := env.generationFor(seed)
			files := oracleSeedFiles(t, env.repoRoot, seed)
			in := backend.PreparedInputs{
				ProjectID:     "golden-" + seed.Case,
				Generation:    gen.Generation,
				Files:         files,
				SourcesDigest: source.DigestFiles(files),
				SourceCount:   len(files),
			}
			vb, cerr, panicVal := compileOracleSeed(in)
			if panicVal != nil {
				t.Fatalf("panic: %v", panicVal)
			}
			if cerr != nil {
				t.Fatalf("stock-accepted seed must compile clean: %v (diags=%v)", cerr, vb.Diagnostics)
			}
			got := make(map[string]string, len(vb.Files))
			for name, data := range vb.Files {
				sum := sha256.Sum256(data)
				got[name] = hex.EncodeToString(sum[:])
			}
			if update {
				goldens[seed.Case] = got
				return
			}
			want, ok := goldens[seed.Case]
			if !ok {
				t.Fatalf("no golden for accept case %s (regenerate with UPDATE_CANDIDATE_GOLDENS=1)", seed.Case)
			}
			for name, wh := range want {
				if got[name] != wh {
					t.Errorf("file %s hash mismatch: got %q want %q", name, got[name], wh)
				}
			}
			for name := range got {
				if _, ok := want[name]; !ok {
					t.Errorf("unexpected bundle file %s", name)
				}
			}
		})
	}
	if checked == 0 {
		t.Fatal("no accept rows checked")
	}
	if update {
		data, err := json.MarshalIndent(goldens, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(goldenPath, data, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d candidate goldens to %s", len(goldens), goldenPath)
	}
	t.Logf("candidate goldens checked: %d accept rows", checked)
}
