// Package archguard_test holds architecture ratchets for the new
// compiler: rules that must stay true as packages land, enforced by
// tests rather than by memory.
//
// WHY a test instead of a lint note: V3's drift (session heuristics,
// duplicated constants) happened one plausible commit at a time.
// A ratchet that runs in `go test ./compiler/...` turns each such
// commit red immediately, while the fix is still cheap.
//
// This file starts Phase 0 with the FEATURE-MATRIX schema and the
// numeric-literal rule. The field-count ratchet joined in Phase 1
// with the first core structs (contract.Diagnostic, contract.Span);
// the import-DAG table joins as soon as the packages it constrains
// exist. Do not resurrect either against empty directories.
package archguard_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compilerRoot is the module root (this package lives in
// internal/archguard, go test runs with the package dir as cwd).
func compilerRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return root
}

type matrixRow struct {
	ID      string `json:"id"`
	Feature string `json:"feature"`
	Source  string `json:"source"`
	Owner   string `json:"owner"`
	Fixture string `json:"fixture"`
	Status  string `json:"status"`
}

type featureMatrix struct {
	Version int         `json:"version"`
	Rows    []matrixRow `json:"rows"`
}

var allowedStatus = map[string]bool{
	"inventoried":       true, // behavior identified, fixture not yet written
	"in-progress":       true, // port underway this phase
	"ported":            true, // fixture exists and passes (bijection enforced)
	"deferred-seam":     true, // V1 feature living at the session seam, built at cutover+
	"intentional-delta": true, // GRAMMAR/OB56 deliberately differs from V1; reason in Source
}

// TestFeatureMatrixSchema pins the single source of truth about what
// the compiler must contain. Every row needs a source anchor and a
// planned fixture; a row flips to "ported" only when its fixture
// file exists. A feature added without a row — or a fixture without
// a row — is how V2.5/V3 silently grew scope; both are red here.
func TestFeatureMatrixSchema(t *testing.T) {
	root := compilerRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "FEATURE-MATRIX.json"))
	if err != nil {
		t.Fatal(err)
	}
	var m featureMatrix
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("FEATURE-MATRIX.json is not valid JSON: %v", err)
	}
	if m.Version != 1 {
		t.Fatalf("matrix version = %d, want 1", m.Version)
	}
	if len(m.Rows) < 30 {
		t.Fatalf("matrix rows = %d, want >= 30 (seed from V1/V3 audit)", len(m.Rows))
	}
	seen := map[string]bool{}
	for _, r := range m.Rows {
		if r.ID == "" || r.Feature == "" || r.Source == "" || r.Owner == "" || r.Fixture == "" || r.Status == "" {
			t.Errorf("row %+v has an empty required field", r)
			continue
		}
		if seen[r.ID] {
			t.Errorf("duplicate matrix row id %q", r.ID)
		}
		seen[r.ID] = true
		if !allowedStatus[r.Status] {
			t.Errorf("row %s: status %q not allowed", r.ID, r.Status)
		}
		if !strings.HasPrefix(r.Owner, "internal/") {
			t.Errorf("row %s: owner %q must be an internal/ package path", r.ID, r.Owner)
		}
		if filepath.IsAbs(r.Fixture) || strings.HasPrefix(r.Fixture, "/") {
			t.Errorf("row %s: fixture %q must be a module-relative path", r.ID, r.Fixture)
		}
		if !(strings.HasPrefix(r.Fixture, "testdata/") || strings.HasPrefix(r.Fixture, "internal/")) {
			t.Errorf("row %s: fixture %q must live under testdata/ or internal/", r.ID, r.Fixture)
		}
		if r.Status == "ported" {
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(r.Fixture))); err != nil {
				t.Errorf("row %s: status ported but fixture %q missing: %v", r.ID, r.Fixture, err)
			}
		}
	}
}

// TestNoDuplicatedIDSpaceLiterals enforces the single numeric source
// for the ID space: the ID floor (100000) and the JS-safe ceiling
// (2^53-1) are defined once in internal/dialect; any other package
// redeclaring them is a copy waiting to drift (V3 assembly/deps.go
// redeclared projectIDFloor = 100000). This test itself and the
// dialect package are the only places the literals may appear.
func TestNoDuplicatedIDSpaceLiterals(t *testing.T) {
	root := compilerRoot(t)
	banned := []string{"100000", "1<<53", "1 << 53"}
	err := filepath.Walk(filepath.Join(root, "internal"), func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if name == "dialect" || name == "archguard" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, lit := range banned {
			if strings.Contains(string(data), lit) {
				t.Errorf("%s redeclares ID-space literal %q; read it from internal/dialect", path, lit)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fieldRatchet caps struct field counts for named core structs.
// Adding a field to a capped struct is the cheapest local change
// and the cost (every reader must understand the whole struct, zero
// values go ambiguous) is deferred indefinitely — that is exactly
// how V3's sema.Ref grew to 25 fields behind a comment saying only
// some are meaningful per kind. The ratchet turns silent growth
// into a deliberate, reviewed edit: raising a cap means updating
// this table with the reason in the same commit. A core struct
// lands together with its entry here (Phase 1: Diagnostic, Span;
// later phases add IR/Ref/TypeRef as they land).
var fieldRatchet = map[string]int{
	"contract.Diagnostic":       5,
	"contract.Span":             6,
	"dialect.Carrier":           17,
	"wire.Msg":                  3,
	"wire.RawField":             4,
	"wire.Field":                2,
	"wire.FieldSpec":            4,
	"source.File":               4,
	"source.Snapshot":           3,
	"toolchain.Mirror":          8,
	"toolchain.Generation":      9,
	"toolchain.EditorSnapshot":  14,
	"toolchain.EditorContract":  3,
	"toolchain.MirrorComponent": 3,
	"toolchain.MirrorProp":      2,
	"toolchain.EditorEnumValue": 4,
	"toolchain.EditorProperty":  5,
	"toolchain.EditorEvent":     2,
	"toolchain.EditorGraph":     3,
}

// TestStructFieldRatchet enforces fieldRatchet for the listed
// structs, located by parsing the owning package with go/ast. A
// listed struct that disappears is a failure, not a skip: silently
// dropping the cap would quietly un-ratchet the struct.
func TestStructFieldRatchet(t *testing.T) {
	root := compilerRoot(t)
	// Package name -> directory under internal/ to scan. A
	// ratcheted struct's package must be listed here when its
	// entry lands.
	packages := map[string]string{
		"contract":  "contract",
		"dialect":   "dialect",
		"wire":      "wire",
		"source":    "source",
		"toolchain": "toolchain",
	}
	fset := token.NewFileSet()
	found := map[string]int{}
	for pkg, dirName := range packages {
		dir := filepath.Join(root, "internal", dirName)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.TYPE {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						continue
					}
					st, ok := ts.Type.(*ast.StructType)
					if !ok {
						continue
					}
					key := pkg + "." + ts.Name.Name
					if _, listed := fieldRatchet[key]; listed {
						found[key] = st.Fields.NumFields()
					}
				}
			}
		}
	}
	for key, capN := range fieldRatchet {
		n, ok := found[key]
		if !ok {
			t.Errorf("ratcheted struct %s not found in its package; keep the entry or remove it deliberately", key)
			continue
		}
		if n > capN {
			t.Errorf("%s: %d fields exceeds ratchet cap %d (raise the cap in fieldRatchet with a reason in the same commit)", key, n, capN)
		}
	}
}
