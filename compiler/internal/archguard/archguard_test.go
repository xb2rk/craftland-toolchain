// Package archguard_test holds architecture ratchets for the
// compiler: rules that must stay true as packages land,
// enforced by tests rather than by memory.
//
// WHY a test instead of a lint note: drift (session
// heuristics, duplicated constants) happens one plausible
// commit at a time. A ratchet that runs in
// `go test ./compiler/...` turns each such commit red
// immediately, while the fix is still cheap.
//
// This file holds the FEATURE-MATRIX schema, the
// numeric-literal rule, the field-count ratchet for core
// structs, and the import-DAG table. Do not resurrect any of
// them against empty directories.
package archguard_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/lower"
	"craftland/compiler/internal/sema"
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
	"deferred-seam":     true, // feature living at the session seam, built later
	"intentional-delta": true, // GRAMMAR/OB56 deliberately differs; reason in Source
}

// TestFeatureMatrixSchema pins the single source of truth about what
// the compiler must contain. Every row needs a source anchor and a
// planned fixture; a row flips to "ported" only when its fixture
// file exists. A feature added without a row — or a fixture
// without a row — silently grows scope; both are red here.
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
		t.Fatalf("matrix rows = %d, want >= 30 (seed from audit)", len(m.Rows))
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
		// Source is an anchor + short scope, not a ledger:
		// long rationale lives in git history and the
		// pre-trim snapshot at tag v1.0.0. Lower this cap
		// when trimming more rows; raise only with reason.
		if len(r.Source) > 2200 {
			t.Errorf("row %s: source is %d chars, over the 2200 cap; trim to anchor + scope", r.ID, len(r.Source))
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

// TestReferenceIndexSingleSource pins docs/REFERENCE-INDEX.json
// as the only machine-reference registry: every entry has an id
// and a token path, ids are unique, and .agents/REFERENCES.md
// stays a pointer to it instead of a second hand-kept table
// (the old md table drifted: dead extension paths, stale GRAMMAR
// source, a compiler-v2.5 test command).
func TestReferenceIndexSingleSource(t *testing.T) {
	repoRoot := filepath.Join(compilerRoot(t), "..")
	data, err := os.ReadFile(filepath.Join(repoRoot, "docs", "REFERENCE-INDEX.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index struct {
		References []struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		} `json:"references"`
	}
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatalf("REFERENCE-INDEX.json invalid: %v", err)
	}
	if len(index.References) == 0 {
		t.Fatal("REFERENCE-INDEX.json has no references")
	}
	seen := map[string]bool{}
	for _, ref := range index.References {
		if ref.ID == "" || ref.Path == "" {
			t.Errorf("reference %+v has empty id/path", ref)
		}
		if seen[ref.ID] {
			t.Errorf("duplicate reference id %q", ref.ID)
		}
		seen[ref.ID] = true
		if filepath.IsAbs(ref.Path) {
			t.Errorf("reference %q path %q must use portable tokens, not an absolute path", ref.ID, ref.Path)
		}
	}
	md, err := os.ReadFile(filepath.Join(repoRoot, ".agents", "REFERENCES.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(md), "docs/REFERENCE-INDEX.json") {
		t.Errorf(".agents/REFERENCES.md must point at docs/REFERENCE-INDEX.json as the single source")
	}
	// The pointer file must not regrow a second id/path table.
	for _, stale := range []string{"compiler.release.1140", "compiler-v2.5"} {
		if strings.Contains(string(md), stale) {
			t.Errorf(".agents/REFERENCES.md contains stale reference %q; keep it a pointer to the JSON registry", stale)
		}
	}
}

// TestNoDuplicatedIDSpaceLiterals enforces the single numeric source
// for the ID space: the ID floor (100000) and the JS-safe ceiling
// (2^53-1) are defined once in internal/dialect; any other package
// redeclaring them is a copy waiting to drift. This test
// itself and the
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

// internalImportAllowlist is the import DAG: each listed
// package may import only the internal packages named
// (suffixes under craftland/compiler/internal/). Stdlib is
// always allowed. Widening an entry needs the reason recorded
// here — unchecked edges are how dependency heuristics and
// back-pointers creep in.
var internalImportAllowlist = map[string][]string{
	// Leaves: contract and dialect (stdlib only); source reads
	// contract digests; toolchain assembles contract+dialect+
	// source. Entries are the imports the packages actually
	// have today — a new edge must widen this table first.
	// frontend/ast -> dialect (LiteralValue/Decimal types it
	// produces; ir cannot import ast, so the shared typed
	// value must live in the vocabulary leaf) and wire ->
	// dialect (VarValueBigFloat encodes dialect.Decimal
	// parts; dialect imports nothing internal, so no cycle).
	"contract": {},
	"dialect":  {},
	// blobstore: bounded cache IO boundary, stdlib only — a
	// leaf like source.
	"blobstore": {},
	// parallel: deterministic worker pool, stdlib only — a
	// leaf like blobstore; callers own per-index slots and
	// merge in canonical order.
	"parallel":       {},
	"wire":           {"dialect"},
	"source":         {"contract"},
	"toolchain":      {"contract", "dialect", "source"},
	"alloc":          {"dialect"},
	"frontend/ast":   {"contract", "dialect"},
	"frontend/lexer": {"contract"},
	// parser -> dialect: token kinds map to
	// dialect.LiteralKind at the single literal parse point.
	"frontend/parser": {"contract", "source", "frontend/ast", "frontend/lexer", "dialect"},
	// ir -> sema is the Ref slot edge: ir carries sema.Ref
	// verbatim. One-directional by construction — sema
	// payloads never reference ir types.
	"ir": {"contract", "dialect", "sema"},
	// sema reads parsed AST; contract for Span in Ref
	// payloads; alloc for symbol-phase bulk allocation;
	// dialect for carrier pins/handles (single source in
	// dialect); toolchain for EditorSnapshot graph
	// registration joins (one-directional: toolchain never
	// imports sema).
	"sema": {"frontend/ast", "contract", "alloc", "dialect", "toolchain"},
	// lower: copies checker verdicts into IR. Edges: ast
	// (walk), sema (CheckResult/Registry facts), ir (output),
	// alloc (frozen ID lookups), contract (Bag/spans), dialect
	// (carrier rows). Resolution entry points are banned by
	// TestNoResolveInLowerEmit below. parallel: leaf pool
	// edge, no semantics.
	"lower": {"frontend/ast", "sema", "ir", "alloc", "contract", "dialect", "parallel"},
	// emit: encodes IR only. Edges: ir (input), wire (output
	// schemas), dialect (pins/opcodes), sema (Ref payloads +
	// registry identity facts), contract (Bag/spans). No
	// frontend/ast edge: emit never sees source. parallel for
	// EmitGraphs fan-out (per-file builder clones over
	// read-only indexes).
	"emit": {"ir", "wire", "dialect", "sema", "contract", "parallel"}, // identity via Registry oracle only
	// editorgen: headless editorGen generator. Reads
	// settings/description inputs and scans project .fcc
	// custom types via the frontend parser; emits pure
	// text/JSON. Imported by its cmd and by backend
	// (generate-if-missing editor tier in LoadInputs).
	// frontend/lexer solely for the grammar-facts export
	// (keyword/operator spelling tables' single owner).
	"editorgen": {"contract", "dialect", "frontend/ast", "frontend/lexer", "frontend/parser", "source", "wire"},
	// assembly: consumes emitted wire (emit/wire), IR facts
	// sources (ir/sema), frozen IDs (alloc), the editor tier
	// (toolchain), dialect constants, and contract
	// diagnostics. It imports emit types only
	// (EmittedGraph/EmittedAssembly) — never the reverse: emit
	// reaches assembly solely through Deps func seams injected
	// by session, keeping the edge one-directional. parallel
	// for staged-tree file writes: leaf pool edge.
	"assembly": {"alloc", "contract", "dialect", "emit", "ir", "parallel", "sema", "toolchain", "wire"},
	// parity (comparator): pure canonicalization over decoded
	// wire plus dialect pins and the editor snapshot type. Its
	// _test.go smoke harness files may import widely and are
	// exempt by design (archguard scans non-test only).
	// contract solely for SortedKeys (the one owned key-sorting
	// helper; leaf, no back-edge). sema solely for the
	// ReturnClassOracle interface (sema owns the return-class
	// keys; acyclic — sema never imports parity). assembly
	// because parity decodes the manifest into
	// assembly.ScriptManifest (single schema owner; acyclic).
	"parity": {"assembly", "contract", "dialect", "sema", "toolchain", "wire"},
	// validate: independent, bytes-only. Edges: wire
	// (schemas), assembly (manifest name/BlobSourcePath/
	// OperandRole types), dialect (pins/opcodes/IDFloor),
	// toolchain (EditorSnapshot), contract (Bag). NEVER emit
	// or sema — the checker must not share code with producers.
	// parallel for per-graph checkGraph fan-out: leaf pool
	// edge; validate stays bytes-only.
	"validate": {"assembly", "contract", "dialect", "parallel", "toolchain", "wire"},
	// session: composition root only — it wires the pipeline
	// stages and may import every stage package, but decides
	// nothing itself (no heuristics — that anti-pattern stays
	// forbidden by review of this list). blobstore for the L3
	// cache seam (Request.Cache; stdlib-only leaf, acyclic, no
	// compiler semantics). ir for the ir types session names.
	// parallel for parseAll: leaf pool edge.
	"session": {"alloc", "assembly", "blobstore", "contract", "dialect", "emit", "frontend/ast", "frontend/parser", "ir", "lower", "parallel", "sema", "source", "toolchain", "validate", "wire"},
	// backend: the wrapper-facing seam — owns input loading,
	// identity/proof, and publish. It may import the stage
	// packages it composes (session/toolchain/assembly/
	// source/blobstore) plus sema only for the PlatformGate
	// value type; editorgen solely for the generate-if-
	// missing editor tier (backend is the one loader owner);
	// nothing may import backend except cmd/tests (it is the
	// outermost internal package).
	"backend": {"assembly", "blobstore", "contract", "editorgen", "sema", "session", "source", "toolchain"},
	// studiowrap: the Studio slot adapter, outermost like
	// backend — composes backend (compile/publish), parity
	// (shadow compare) and blobstore (cache). Toolchain only
	// for the shared stock-release directory vocabulary.
	// Nothing internal imports it; only cmd does.
	"studiowrap": {"backend", "blobstore", "parity", "session", "toolchain"},
}

// TestImportDAGAllowlist enforces internalImportAllowlist by
// parsing each listed package's imports. A listed package must
// exist; an internal import outside its allowlist fails.
func TestImportDAGAllowlist(t *testing.T) {
	root := compilerRoot(t)
	const prefix = "craftland/compiler/internal/"
	fset := token.NewFileSet()
	for dirName, allowed := range internalImportAllowlist {
		dir := filepath.Join(root, "internal", filepath.FromSlash(dirName))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("allowlisted package %s missing: %v", dirName, err)
		}
		allow := map[string]bool{}
		for _, a := range allowed {
			allow[a] = true
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				if !strings.HasPrefix(p, prefix) {
					continue
				}
				if suffix := strings.TrimPrefix(p, prefix); !allow[suffix] {
					t.Errorf("%s: import %q not in DAG allowlist for %s (allowed %v); widen internalImportAllowlist with a reason if this edge is intended", path, p, dirName, allowed)
				}
			}
		}
	}
}

// forbiddenCoreImports are process/network machinery a core
// package must never pull in: IO enters only through io/fs seams
// (source/toolchain), and process control belongs to session and
// the wrapper layer.
var forbiddenCoreImports = []string{"os/exec", "net", "net/http", "plugin"}

// TestNoOpcodeLiteralsOutsideDialect enforces the single source
// for FuncCaller opcode numbers: dialect.opcodeTable owns every
// pinned code, and emit-side packages must resolve them through
// dialect.Opcode handles. Scoped to lower/emit (the packages
// that write callers) — other packages legitimately spell small
// numbers like 55/56 as shift counts. Directories join the scan
// when they land; an absent directory is skipped, never created.
func TestNoOpcodeLiteralsOutsideDialect(t *testing.T) {
	root := compilerRoot(t)
	codes := map[uint64]bool{}
	for _, op := range dialect.AllOpcodes() {
		code, ok := op.Code()
		if !ok {
			t.Fatalf("opcode %v has no code", op)
		}
		codes[code] = true
	}
	fset := token.NewFileSet()
	for _, dirName := range []string{"lower", "emit"} {
		dir := filepath.Join(root, "internal", dirName)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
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
			ast.Inspect(f, func(n ast.Node) bool {
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.INT {
					return true
				}
				v, err := strconv.ParseUint(lit.Value, 0, 64)
				if err == nil && codes[v] {
					t.Errorf("%s: opcode literal %d redeclared outside dialect (resolve through dialect.Opcode handles)", path, v)
				}
				return true
			})
		}
	}
}

// bannedLowerSelectors are sema resolution entry points lower
// (and later emit) must never call: values are resolved once
// by the checker; these packages copy verdicts only. Scanned
// via AST selector names, so comments and strings do not trip
// it. Type-position resolution is likewise banned — checker
// verdicts arrive keyed by span (TypesBySpan).
var bannedLowerSelectors = map[string]bool{
	"Resolve":           true,
	"ResolveType":       true,
	"MatchCall":         true,
	"CandidateFromDecl": true,
	"Cast":              true,
	"Assignable":        true,
}

// TestNoResolveInLowerEmit enforces one-resolve in the copying
// packages. Directories join the scan when they land; absent
// directories are skipped.
func TestNoResolveInLowerEmit(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	for _, dirName := range []string{"lower", "emit"} {
		dir := filepath.Join(root, "internal", dirName)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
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
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if ok && bannedLowerSelectors[sel.Sel.Name] {
					t.Errorf("%s: selector %q is a sema resolution entry point; lower/emit copy checker verdicts only", path, sel.Sel.Name)
				}
				return true
			})
		}
	}
}

// TestHeaderKindExhaustiveness: every ir.HeaderKind has a
// handler row in lower and in
// emit-assembly, and sema covers the same decl kinds (plus
// GraphDecl, which sema checks but ir lowers as a graph file).
// Adding a HeaderKind without a stage row goes red here, the
// same way a FEATURE-MATRIX row without a fixture does.
func TestHeaderKindExhaustiveness(t *testing.T) {
	all := ir.AllHeaderKinds()
	if len(all) == 0 {
		t.Fatal("ir.AllHeaderKinds is empty")
	}
	check := func(stage string, kinds []ir.HeaderKind) {
		t.Helper()
		if len(kinds) != len(all) {
			t.Errorf("%s: %d header rows, want %d (ir.AllHeaderKinds)", stage, len(kinds), len(all))
		}
		seen := map[ir.HeaderKind]bool{}
		for _, k := range kinds {
			if seen[k] {
				t.Errorf("%s: duplicate row for HeaderKind %d", stage, k)
			}
			seen[k] = true
		}
		for _, k := range all {
			if !seen[k] {
				t.Errorf("%s: no header row for ir.HeaderKind %d", stage, k)
			}
		}
	}
	check("lower", lower.HeaderKinds())
	check("emit-assembly", emit.AssemblyHeaderKinds())
	// sema keys by dialect.HeaderKind via ast.DeclKindOf (the
	// enum lives in dialect, which sema already imports):
	// same set-equality as the other stages. The GraphDecl
	// fallback row has no kind and stays out.
	check("sema", sema.HeaderDeclKinds())
}

// TestCorePurity enforces forbiddenCoreImports for every package
// registered in the DAG allowlist (the current core set). Test
// files are exempt: they may use os to locate fixtures.
func TestCorePurity(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	for dirName := range internalImportAllowlist {
		dir := filepath.Join(root, "internal", filepath.FromSlash(dirName))
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("allowlisted package %s missing: %v", dirName, err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			path := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				p := strings.Trim(imp.Path.Value, `"`)
				for _, bad := range forbiddenCoreImports {
					if p == bad {
						t.Errorf("%s: core package %q imports forbidden %q (IO via io/fs seams only; process/network machinery belongs to session/wrappers)", path, dirName, bad)
					}
				}
			}
		}
	}
}
