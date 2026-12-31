package backend_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
)

// Diagnostic parity sweep against the lab stock-oracle
// matrix. The editor pin comes from
// CRAFTLAND_PROJECTS_ROOT's PVZ snapshot when present and
// from the vendored lab/stock-oracle/editor-pin otherwise,
// so the sweep runs hermetically (CI included); it skips
// only when neither pin exists.
//
// For every seed row where stock exited nonzero, the
// candidate must reject with the same set of stock error
// codes (through the backend presentation mapping; syntax
// diagnostics carry no code on either side) and the same
// set of spans (basename:line:col, 0-based col — the same
// normalization the matrix generator records); for every
// seed row stock accepted, the candidate must accept
// without a panic. Message
// wording is deliberately not compared: ours is frequently
// clearer than stock's, and code+span is the contract the
// editor panel and users depend on.
//
// Known divergences are pinned in stockParityDivergences
// with a reason instead of being silently skipped. The
// pin is machine-checked both ways: an entry only passes
// while the candidate still diverges in the declared
// class (assertDivergenceStillPresent), so fixing the
// underlying gap turns the entry stale-red until it is
// deleted, and a trailing sweep proves every entry is
// exercised by a checked row. Two divergence PATTERNS are
// accepted without an entry (documented policy, counted
// in the run log): the assignment cascade (stock adds
// Error_AssignmentTypeNotMatch beside the root operator
// error; the candidate reports the root error only) and
// the superset pattern (candidate codes/spans include
// stock's exactly — the candidate keeps checking past
// stock's first-error abort inside a function). Rows the
// oracle generator itself marked setupOk=false never
// compiled the fixture under stock and are skipped as
// evidence, not compared.
const (
	divSpanAnchor    = "span anchor differs from stock (different token chosen for the same error)"
	divAccepts       = "candidate accepts where stock rejects (checker gap)"
	divInvalidCorpus = "invalid-input recovery cascade differs from stock single plain error"
	divEditorEnum    = "editor-enum resolution cascade differs from stock"
	divReadonlyCode  = "readonly-write case: stock reports AssignmentTypeNotMatch, candidate reports Readonly"
	divExit2         = "stock exits 2 with no recorded codes or spans"
	divSiblingDefine = "sibling define resolution cascade differs"
	divCascadeCode   = "stock cascades assignment-mismatch beside a differently classified operator error; candidate reports its own operator error only"
	divCodeOnly      = "same span as stock, but the stock code differs from the candidate presentation"
	divStockAccepts  = "stock accepts; candidate rejects (accept-side gap)"
)

var stockParityDivergences = map[string]string{
	"I0P1_sibling_define_reject":             divSiblingDefine,
	"I4P14_enum_seq":                         divSpanAnchor,
	"I4P17_enum_in_graph":                    divSpanAnchor,
	"I4P23_enum_element":                     divSpanAnchor,
	"I5P2_int_as_bigfloat":                   divExit2,
	"I5P4_float_as_bigfloat":                 divExit2,
	"I6P43_quaternion_add_reject":            divCascadeCode,
	"S006_alias":                             divStockAccepts,
	"S011_editorgen":                         divEditorEnum,
	"S015_readonly_reject":                   divReadonlyCode,
	"v1invalid_invalid":                      divInvalidCorpus,
	"v1invalid_invalid-component-dup":        divInvalidCorpus,
	"v1invalid_invalid-declaration-nominal":  divAccepts,
	"v1invalid_invalid-declaration-platform": divInvalidCorpus,
	"v1invalid_invalid-enum-assembly":        divExit2,
	"v1invalid_invalid-event-conflict":       divInvalidCorpus,
	"v1invalid_invalid-type-projection":      divInvalidCorpus,
	"v1carrier_AliasSibling":                 divCodeOnly,
	"v1carrier_CastWidth":                    divEditorEnum,
	"v1carrier_ReturnMissing":                divSpanAnchor,
	"v1carrier_ReturnUndeclared":             divSpanAnchor,
	"v1carrier_accept":                       divStockAccepts,
	"v1corpus_bodyir":                        divStockAccepts,
	"v1corpus_duplicateevent":                divStockAccepts,
}

type oracleSeed struct {
	Case          string   `json:"case"`
	AssetsDir     string   `json:"assetsDir"`
	Files         []string `json:"files"`
	EditorGenKind string   `json:"editorGenKind"`
	Run           *bool    `json:"run"`
}

type oracleMatrixRow struct {
	Case    string   `json:"case"`
	Exit    int      `json:"exit"`
	SetupOk bool     `json:"setupOk"`
	Codes   []string `json:"codes"`
	Spans   []string `json:"spans"`
}

func loadOracleSeeds(t *testing.T, repoRoot string) []oracleSeed {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "lab", "stock-oracle", "seeds.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Seeds []oracleSeed `json:"seeds"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Seeds
}

func loadOracleMatrix(t *testing.T, repoRoot string) map[string]oracleMatrixRow {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, "lab", "stock-oracle", "expected", "matrix.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]oracleMatrixRow{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row oracleMatrixRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		rows[row.Case] = row
	}
	return rows
}

// oracleGeneration loads (once per editor directory) the
// generation the sweep compiles with, through the one
// loader owner. A load failure means the environment cannot
// run the sweep, so the whole test skips.
func oracleGeneration(t *testing.T, repoRoot, assetsDir, editorDir string) *backend.PreparedInputs {
	t.Helper()
	in, err := backend.LoadInputs(backend.LoadOptions{
		AssetsDir: filepath.Join(repoRoot, assetsDir),
		EditorDir: editorDir,
	})
	if err != nil {
		t.Skipf("oracle generation unavailable (assets %s, editor %s): %v", assetsDir, editorDir, err)
	}
	return &in
}

func oracleSeedFiles(t *testing.T, repoRoot string, seed oracleSeed) []source.File {
	t.Helper()
	files := make([]source.File, 0, len(seed.Files))
	for _, name := range seed.Files {
		data, err := os.ReadFile(filepath.Join(repoRoot, seed.AssetsDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatalf("seed %s file %s: %v", seed.Case, name, err)
		}
		files = append(files, source.File{Path: "Assets/" + name, Bytes: data})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

func compileOracleSeed(in backend.PreparedInputs) (vb backend.VerifiedBundle, cerr error, panicVal any) {
	defer func() {
		if r := recover(); r != nil {
			panicVal = r
			vb = backend.VerifiedBundle{}
			cerr = fmt.Errorf("panic: %v", r)
		}
	}()
	vb, cerr = backend.New().Compile(in, backend.CompileOptions{Mode: session.ModeFull, Manifest: true})
	return vb, cerr, nil
}

// oracleCandidateSummary folds candidate diagnostics into
// the matrix-normalized (codes, spans, rejected) triple.
func oracleCandidateSummary(diags []contract.Diagnostic, dir string) (codes, spans map[string]bool, rejected bool) {
	codes = map[string]bool{}
	spans = map[string]bool{}
	for _, d := range diags {
		if backend.IsSyntheticAbortDiagnostic(d) {
			continue
		}
		if d.Severity != contract.SeverityError {
			continue
		}
		rejected = true
		if loc, ok := backend.StockLocation(d, dir); ok {
			if idx := strings.LastIndex(loc, "/"); idx >= 0 {
				loc = loc[idx+1:]
			}
			spans[loc] = true
		}
		if backend.IsSyntaxDiagnostic(d) {
			continue
		}
		if code, ok := backend.StockErrorCode(d); ok {
			codes[code] = true
		} else {
			codes["<unmapped:"+string(d.Rule)+">"] = true
		}
	}
	return codes, spans, rejected
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sameStringSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// setSubsetOf reports a ⊆ b.
func setSubsetOf(a, b map[string]bool) bool {
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// cascadePattern is the accepted assignment-cascade
// shape: stock codes are exactly the candidate's plus
// Error_AssignmentTypeNotMatch, and the candidate's spans
// are a subset of stock's (the root operator span is
// shared; only the cascade's target span is absent).
func cascadePattern(candCodes, candSpans, wantCodes, wantSpans map[string]bool) bool {
	if !wantCodes["Error_AssignmentTypeNotMatch"] || candCodes["Error_AssignmentTypeNotMatch"] {
		return false
	}
	for c := range wantCodes {
		if c != "Error_AssignmentTypeNotMatch" && !candCodes[c] {
			return false
		}
	}
	for c := range candCodes {
		if !wantCodes[c] {
			return false
		}
	}
	return setSubsetOf(candSpans, wantSpans)
}

// supersetPattern is the accepted verbosity shape: the
// candidate rejects with codes and spans that include
// stock's exactly (it keeps checking where stock's binder
// aborted the function after its first error).
func supersetPattern(rejected bool, candCodes, candSpans, wantCodes, wantSpans map[string]bool) bool {
	return rejected && setSubsetOf(wantCodes, candCodes) && setSubsetOf(wantSpans, candSpans)
}

// assertDivergenceStillPresent proves a pinned entry is
// not stale: the candidate must still diverge, and for
// the classes with a sharp shape it must diverge in
// exactly that shape. Fixing a gap without deleting the
// entry fails here instead of passing silently.
func assertDivergenceStillPresent(t *testing.T, name, reason string, panicVal any, rejected bool, codes, spans, wantCodes, wantSpans map[string]bool) {
	t.Helper()
	exact := panicVal == nil && rejected && sameStringSet(codes, wantCodes) && sameStringSet(spans, wantSpans)
	if exact {
		t.Fatalf("stale divergence entry %s (%s): candidate now matches stock exactly; delete the entry", name, reason)
	}
	switch reason {
	case divAccepts:
		if rejected || panicVal != nil {
			t.Fatalf("divergence %s reclassified: entry claims the candidate accepts, got rejected=%v panic=%v; update the entry", name, rejected, panicVal)
		}
	case divSpanAnchor:
		// The anchor (span) is the claimed difference;
		// codes may differ alongside it, so the sharp
		// check is: rejected and spans differ.
		if !rejected || sameStringSet(spans, wantSpans) {
			t.Fatalf("divergence %s reclassified: entry claims a span difference, got rejected=%v codes=%v spans=%v; update the entry", name, rejected, sortedKeys(codes), sortedKeys(spans))
		}
	case divCascadeCode:
		if !rejected || !setSubsetOf(spans, wantSpans) || sameStringSet(codes, wantCodes) {
			t.Fatalf("divergence %s reclassified: entry claims a cascade beside a different operator code, got rejected=%v codes=%v spans=%v; update the entry", name, rejected, sortedKeys(codes), sortedKeys(spans))
		}
	case divCodeOnly:
		if !rejected || !sameStringSet(spans, wantSpans) || sameStringSet(codes, wantCodes) {
			t.Fatalf("divergence %s reclassified: entry claims a code-only difference, got rejected=%v codes=%v spans=%v; update the entry", name, rejected, sortedKeys(codes), sortedKeys(spans))
		}
	case divStockAccepts:
		if !rejected || panicVal != nil {
			t.Fatalf("divergence %s reclassified: entry claims the candidate rejects a stock-accepted row, got rejected=%v panic=%v; update the entry", name, rejected, panicVal)
		}
	}
}

func TestStockDiagnosticParity(t *testing.T) {
	repoRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	// Editor pin resolution: the live PVZ snapshot when
	// CRAFTLAND_PROJECTS_ROOT points at one, else the
	// vendored snapshot in lab/stock-oracle/editor-pin
	// (hermetic mode: the sweep runs without any project
	// checkout, CI included).
	pvzEditor := ""
	if projectsRoot := os.Getenv("CRAFTLAND_PROJECTS_ROOT"); projectsRoot != "" {
		cand := filepath.Join(projectsRoot, "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
		if _, err := os.Stat(filepath.Join(cand, "EditorGenSymbol.json")); err == nil {
			pvzEditor = cand
		}
	}
	if pvzEditor == "" {
		cand := filepath.Join(repoRoot, "lab", "stock-oracle", "editor-pin")
		if _, err := os.Stat(filepath.Join(cand, "EditorGenSymbol.json")); err == nil {
			pvzEditor = cand
		}
	}
	if pvzEditor == "" {
		t.Skip("no editor pin: set CRAFTLAND_PROJECTS_ROOT or vendor lab/stock-oracle/editor-pin")
	}
	seeds := loadOracleSeeds(t, repoRoot)
	matrix := loadOracleMatrix(t, repoRoot)

	// One generation per editor-directory kind (the pin, or
	// the fixture editor dir), built lazily on first use.
	generations := map[string]*backend.PreparedInputs{}
	generationFor := func(seed oracleSeed) *backend.PreparedInputs {
		editorDir := pvzEditor
		if strings.HasPrefix(seed.EditorGenKind, "fixture:") {
			editorDir = filepath.Join(repoRoot, filepath.FromSlash(strings.TrimPrefix(seed.EditorGenKind, "fixture:")))
		}
		if gen, ok := generations[editorDir]; ok {
			return gen
		}
		gen := oracleGeneration(t, repoRoot, seed.AssetsDir, editorDir)
		generations[editorDir] = gen
		return gen
	}

	checked, acceptChecked, patternAccepted := 0, 0, 0
	seenDivergence := map[string]bool{}
	for _, seed := range seeds {
		if seed.Run != nil && !*seed.Run {
			continue
		}
		row, ok := matrix[seed.Case]
		if !ok {
			continue
		}
		if !row.SetupOk {
			// The generator itself recorded that stock
			// never compiled this fixture (setup
			// failure), so the row is not evidence.
			t.Logf("skip setup-failed oracle row %s", seed.Case)
			continue
		}
		if row.Exit == 0 {
			acceptChecked++
		} else {
			checked++
		}
		t.Run(seed.Case, func(t *testing.T) {
			gen := generationFor(seed)
			files := oracleSeedFiles(t, repoRoot, seed)
			in := backend.PreparedInputs{
				ProjectID:     "oracle-" + seed.Case,
				Generation:    gen.Generation,
				Files:         files,
				SourcesDigest: source.DigestFiles(files),
				SourceCount:   len(files),
			}
			vb, _, panicVal := compileOracleSeed(in)
			codes, spans, rejected := oracleCandidateSummary(vb.Diagnostics, gen.Root)
			wantCodes := map[string]bool{}
			for _, c := range row.Codes {
				wantCodes[c] = true
			}
			wantSpans := map[string]bool{}
			for _, s := range row.Spans {
				wantSpans[s] = true
			}
			if reason, known := stockParityDivergences[seed.Case]; known {
				seenDivergence[seed.Case] = true
				assertDivergenceStillPresent(t, seed.Case, reason, panicVal, rejected, codes, spans, wantCodes, wantSpans)
				t.Logf("known divergence (%s): candidate rejected=%v codes=%v spans=%v; stock exit=%d codes=%v spans=%v panic=%v",
					reason, rejected, sortedKeys(codes), sortedKeys(spans), row.Exit, row.Codes, row.Spans, panicVal)
				return
			}
			if panicVal != nil {
				t.Fatalf("candidate panicked: %v (stock exit=%d codes=%v spans=%v)", panicVal, row.Exit, row.Codes, row.Spans)
			}
			if row.Exit == 0 {
				if rejected {
					t.Fatalf("stock accepts but candidate rejects: codes=%v spans=%v", sortedKeys(codes), sortedKeys(spans))
				}
				return
			}
			if sameStringSet(codes, wantCodes) && sameStringSet(spans, wantSpans) {
				return // exact reject parity
			}
			if cascadePattern(codes, spans, wantCodes, wantSpans) {
				patternAccepted++
				t.Logf("accepted cascade pattern: candidate %v at %v; stock adds %v at %v",
					sortedKeys(codes), sortedKeys(spans), row.Codes, row.Spans)
				return
			}
			if supersetPattern(rejected, codes, spans, wantCodes, wantSpans) {
				patternAccepted++
				t.Logf("accepted superset pattern: candidate %v at %v; stock %v at %v",
					sortedKeys(codes), sortedKeys(spans), row.Codes, row.Spans)
				return
			}
			if !rejected {
				t.Fatalf("stock rejects (exit %d, codes %v, spans %v) but candidate accepted", row.Exit, row.Codes, row.Spans)
			}
			if !sameStringSet(codes, wantCodes) {
				t.Errorf("codes: candidate %v, stock %v", sortedKeys(codes), row.Codes)
			}
			if !sameStringSet(spans, wantSpans) {
				t.Errorf("spans: candidate %v, stock %v", sortedKeys(spans), row.Spans)
			}
		})
	}
	for name := range stockParityDivergences {
		if !seenDivergence[name] {
			t.Errorf("stale divergence entry %s: no checked reject row exercises it (seed removed, setup-failed, or stock now accepts)", name)
		}
	}
	if checked == 0 {
		t.Fatal("no reject rows checked; matrix or seeds unreadable")
	}
	t.Logf("checked %d stock reject rows (%d known divergences, %d pattern-accepted) and %d stock accept rows", checked, len(stockParityDivergences), patternAccepted, acceptChecked)
}
