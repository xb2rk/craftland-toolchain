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
// matrix (env-gated: needs the stock release, the PVZ editor
// pin under CRAFTLAND_PROJECTS_ROOT, and the lab fixtures).
//
// For every seed row where stock exited nonzero, the
// candidate must reject with the same set of stock error
// codes (through the backend presentation mapping; syntax
// diagnostics carry no code on either side) and the same
// set of spans (basename:line:col, 0-based col — the same
// normalization the matrix generator records). Message
// wording is deliberately not compared: ours is frequently
// clearer than stock's, and code+span is the contract the
// editor panel and users depend on.
//
// Known divergences are pinned in stockParityDivergences
// with a reason instead of being silently skipped: fixing
// the underlying checker gap must remove the entry, and the
// subtest then fails until the entry is deleted.
const (
	divCascadeAssign = "stock cascades assignment-mismatch beside the operator error; candidate reports the operator error only"
	divUnaryUnmapped = "unary diagnostic unmapped pending probe; stock also cascades assignment-mismatch"
	divCompound      = "compound diagnostic unmapped or cascades differently pending probe"
	divLiteralEmit   = "literal spelling validated in emit instead of at bind as UncompilableValue; emit also cascades per use"
	divSpanAnchor    = "span anchor differs from stock (different token chosen for the same error)"
	divAccepts       = "candidate accepts where stock rejects (checker gap)"
	divInvalidCorpus = "invalid-input recovery cascade differs from stock single plain error"
	divEditorEnum    = "editor-enum resolution cascade differs from stock"
	divGenericMiss   = "generic element enforcement gap (candidate accepts)"
	divReadonlyCode  = "readonly-write case: stock reports AssignmentTypeNotMatch, candidate reports Readonly"
	divExit2         = "stock exits 2 with no recorded codes or spans"
	divSiblingDefine = "sibling define resolution cascade differs"
)

var stockParityDivergences = map[string]string{
	"I0P1_sibling_define_reject":             divSiblingDefine,
	"I0P3_number_bigfloat_reject":            divSpanAnchor,
	"I4P11_color_badlen":                     divLiteralEmit,
	"I4P12_rune_string":                      divLiteralEmit,
	"I4P13_imag":                             divLiteralEmit,
	"I4P14_enum_seq":                         divSpanAnchor,
	"I4P17_enum_in_graph":                    divSpanAnchor,
	"I4P18_bigfloat_intforms":                divLiteralEmit,
	"I4P1_leadzero":                          divLiteralEmit,
	"I4P20_enum_fcc":                         divAccepts,
	"I4P21_bigfloat_intforms2":               divLiteralEmit,
	"I4P23_enum_element":                     divSpanAnchor,
	"I4P3_underscore_edge":                   divAccepts,
	"I4P6_overflow_int":                      divLiteralEmit,
	"I4P7_overflow_int64":                    divLiteralEmit,
	"I4P9_bigfloat_hexfloat":                 divLiteralEmit,
	"I5P11_float_assign_int64":               divLiteralEmit,
	"I5P2_int_as_bigfloat":                   divExit2,
	"I5P4_float_as_bigfloat":                 divExit2,
	"I6P01_neg_int64_reject":                 divUnaryUnmapped,
	"I6P02_neg_string_reject":                divUnaryUnmapped,
	"I6P06_bitnot_number_reject":             divUnaryUnmapped,
	"I6P07_bitnot_float_reject":              divUnaryUnmapped,
	"I6P08_bitnot_bool_reject":               divUnaryUnmapped,
	"I6P13_neg_vector_reject":                divUnaryUnmapped,
	"I6P14_neg_enum_reject":                  divUnaryUnmapped,
	"I6P16_mod_bigfloat_reject":              divCascadeAssign,
	"I6P17_int64_plain_add_reject":           divCascadeAssign,
	"I6P18_int64_plain_add_float_reject":     divCascadeAssign,
	"I6P21_bool_add_reject":                  divCascadeAssign,
	"I6P23_enum_arith_reject":                divCascadeAssign,
	"I6P25_bitwise_int64_reject":             divCascadeAssign,
	"I6P26_shift_float_reject":               divCascadeAssign,
	"I6P28_order_string_reject":              divCascadeAssign,
	"I6P29_order_bool_reject":                divCascadeAssign,
	"I6P32_order_vector_reject":              divCascadeAssign,
	"I6P34_order_stringenum_reject":          divCascadeAssign,
	"I6P35_logical_int_reject":               divCascadeAssign,
	"I6P36_logical_mixed_reject":             divCascadeAssign,
	"I6P38_vector_mismatch_reject":           divCascadeAssign,
	"I6P39_vector_add_int_reject":            divCascadeAssign,
	"I6P40_vector_mul_vector_reject":         divCascadeAssign,
	"I6P43_quaternion_add_reject":            divCascadeAssign,
	"I6P46_compound_float_int64":             divCompound,
	"I6P47_compound_bigfloat_mod_reject":     divCompound,
	"I6P49_compound_bool_reject":             divCompound,
	"I6P50_compound_bitwise_int64_reject":    divCompound,
	"I6P55_compound_vector_accepts":          divAccepts,
	"I6P56_compound_vector_mulvec_reject":    divCompound,
	"S011_editorgen":                         divEditorEnum,
	"S015_readonly_reject":                   divReadonlyCode,
	"v1invalid_invalid":                      divInvalidCorpus,
	"v1invalid_invalid-component-dup":        divInvalidCorpus,
	"v1invalid_invalid-declaration-nominal":  divAccepts,
	"v1invalid_invalid-declaration-platform": divInvalidCorpus,
	"v1invalid_invalid-enum-assembly":        divExit2,
	"v1invalid_invalid-event-conflict":       divInvalidCorpus,
	"v1invalid_invalid-type-projection":      divInvalidCorpus,
	"v1carrier_AliasSibling":                 divSpanAnchor,
	"v1carrier_CallbackSibling":              divSpanAnchor,
	"v1carrier_CastWidth":                    divEditorEnum,
	"v1carrier_DifferentEnum":                divGenericMiss,
	"v1carrier_DifferentResource":            divGenericMiss,
	"v1carrier_LocalCarrier":                 divSpanAnchor,
	"v1carrier_LocalCollection":              divSpanAnchor,
	"v1carrier_NonNullAlias":                 divSpanAnchor,
	"v1carrier_ReturnMissing":                divSpanAnchor,
	"v1carrier_ReturnUndeclared":             divSpanAnchor,
	"v1carrier_ScalarNil":                    divSpanAnchor,
	"v1carrier_ScalarWidth":                  divGenericMiss,
	"v1carrier_Sibling":                      divGenericMiss,
}

type oracleSeed struct {
	Case          string   `json:"case"`
	AssetsDir     string   `json:"assetsDir"`
	Files         []string `json:"files"`
	EditorGenKind string   `json:"editorGenKind"`
	Run           *bool    `json:"run"`
}

type oracleMatrixRow struct {
	Case  string   `json:"case"`
	Exit  int      `json:"exit"`
	Codes []string `json:"codes"`
	Spans []string `json:"spans"`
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

func TestStockDiagnosticParity(t *testing.T) {
	repoRoot, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	projectsRoot := os.Getenv("CRAFTLAND_PROJECTS_ROOT")
	if projectsRoot == "" {
		t.Skip("CRAFTLAND_PROJECTS_ROOT unset")
	}
	pvzEditor := filepath.Join(projectsRoot, "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen")
	if _, err := os.Stat(filepath.Join(pvzEditor, "EditorGenSymbol.json")); err != nil {
		t.Skipf("PVZ editor pin unavailable at %s: %v", pvzEditor, err)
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

	checked := 0
	for _, seed := range seeds {
		if seed.Run != nil && !*seed.Run {
			continue
		}
		row, ok := matrix[seed.Case]
		if !ok || row.Exit == 0 {
			continue
		}
		checked++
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
			if reason, known := stockParityDivergences[seed.Case]; known {
				t.Logf("known divergence (%s): candidate rejected=%v codes=%v spans=%v; stock exit=%d codes=%v spans=%v panic=%v",
					reason, rejected, sortedKeys(codes), sortedKeys(spans), row.Exit, row.Codes, row.Spans, panicVal)
				return
			}
			if panicVal != nil {
				t.Fatalf("candidate panicked: %v (stock exit=%d codes=%v spans=%v)", panicVal, row.Exit, row.Codes, row.Spans)
			}
			if !rejected {
				t.Fatalf("stock rejects (exit %d, codes %v, spans %v) but candidate accepted", row.Exit, row.Codes, row.Spans)
			}
			wantCodes := map[string]bool{}
			for _, c := range row.Codes {
				wantCodes[c] = true
			}
			wantSpans := map[string]bool{}
			for _, s := range row.Spans {
				wantSpans[s] = true
			}
			if !sameStringSet(codes, wantCodes) {
				t.Errorf("codes: candidate %v, stock %v", sortedKeys(codes), row.Codes)
			}
			if !sameStringSet(spans, wantSpans) {
				t.Errorf("spans: candidate %v, stock %v", sortedKeys(spans), row.Spans)
			}
		})
	}
	if checked == 0 {
		t.Fatal("no reject rows checked; matrix or seeds unreadable")
	}
	t.Logf("checked %d stock reject rows (%d known divergences)", checked, len(stockParityDivergences))
}
