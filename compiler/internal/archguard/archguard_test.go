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
	"contract.Diagnostic": 5,
	"contract.Span":       6,
	"contract.Bag":        2,
	"contract.Rule":       3,
	"contract.Row":        2,
	"contract.KeyedRow":   2, // Key + Row (8R Inc9)
	"contract.KeyedTable": 2, // rows + order (8R Inc9)
	"dialect.Carrier":     17,
	// literal-once (8R Inc4): the typed literal value and its
	// decimal parts are dialect vocabulary shared by
	// frontend/ast (producer), sema/ir/emit (consumers), and
	// wire (BigFloat encoder). Field sets are fixed by the
	// per-kind payload rule documented on the types.
	"dialect.LiteralValue":      2, // sealed envelope Kind+Lit (8R Inc8; was 12-field kind-selected struct)
	"dialect.Decimal":           3,
	"wire.Msg":                  3,
	"wire.RawField":             4,
	"wire.Field":                2,
	"wire.FieldSpec":            4,
	"source.File":               4,
	"source.Snapshot":           3,
	"toolchain.Mirror":          8,
	"toolchain.Generation":      10, // +EditorVolatile generation token carried for the L3 session bust (2026-12-30 fix)
	"toolchain.EditorSnapshot":  14,
	"toolchain.EditorContract":  3,
	"toolchain.MirrorComponent": 3,
	"toolchain.MirrorProp":      2,
	"toolchain.EditorEnumValue": 5, // +Has, typed decode edge (8R Inc7)
	"toolchain.EditorProperty":  5,
	"toolchain.EditorEvent":     2,
	"toolchain.EditorGraph":     3,
	// frontend (Phase 2): every exported AST node struct capped at
	// its landing size. AST stays one struct per node kind — no
	// god-struct with kind-selected fields (see Decorator, the one
	// struct whose payload is kind-selected; its cap is the ratchet).
	"ast.File":                7,
	"ast.ImportDecl":          6,
	"ast.Decorator":           5,
	"ast.GraphDecl":           5,
	"ast.FieldDecl":           6,
	"ast.FuncDecl":            7,
	"ast.EventListenerDecl":   5,
	"ast.AnonFuncExpr":        4,
	"ast.DefineTypeDecl":      4,
	"ast.DefineFuncPointDecl": 4,
	"ast.AliasDecl":           4,
	"ast.EnumDecl":            5,
	"ast.EnumMember":          4,
	"ast.TupleDecl":           4,
	"ast.ComponentDecl":       5,
	"ast.FuncHeaderDecl":      6,
	"ast.EventHeaderDecl":     4,
	"ast.DeclarePropDecl":     4,
	"ast.DeclareFuncDecl":     5,
	"ast.DeclareGraphDecl":    5,
	"ast.DomainType":          3,
	"ast.TypeRef":             6,
	"ast.FuncTypeRef":         2,
	"ast.ParamWithOut":        6,
	"ast.Param":               4,
	"ast.Signature":           2,
	"ast.AliasTypeExpr":       2,
	"ast.AliasParenExpr":      2,
	"ast.AliasBinaryExpr":     4,
	"ast.IdentExpr":           2,
	"ast.EntityRefExpr":       2,
	"ast.LiteralExpr":         5, // +Value typed literal (8R Inc4, json:"-" so V3 goldens pin shape only)
	"ast.VectorLitExpr":       3,
	"ast.ListLitExpr":         3,
	"ast.MapItem":             3,
	"ast.MapLitExpr":          3,
	"ast.NamedField":          3,
	"ast.TupleLitExpr":        4,
	"ast.LocStringLitExpr":    3,
	"ast.CallExpr":            3,
	"ast.OutVarArgExpr":       3,
	"ast.MemberExpr":          5,
	"ast.IndexExpr":           4,
	"ast.GenericPostfixExpr":  3,
	"ast.ParenExpr":           2,
	"ast.UnaryExpr":           3,
	"ast.BinaryExpr":          5,
	"ast.CastExpr":            3,
	"ast.TypeofExpr":          2,
	"ast.IdentLiteralExpr":    3,
	"ast.BlockStmt":           2,
	"ast.ReturnStmt":          2,
	"ast.BreakStmt":           1,
	"ast.ContinueStmt":        1,
	"ast.VarDecl":             5,
	"ast.VarDeclStmt":         2,
	"ast.AssignStmt":          4,
	"ast.FuncPointAssignStmt": 3,
	"ast.SelfModifyStmt":      3,
	"ast.CallStmt":            4,
	"ast.ExprStmt":            2,
	"ast.IfStmt":              5,
	"ast.WhileStmt":           3,
	"ast.ForClause":           6,
	"ast.RangeClause":         6,
	"ast.ForStmt":             5,
	"ast.SwitchClause":        3,
	"ast.SwitchStmt":          3,
	"lexer.Token":             3,
	// alloc (Phase 2): pure mechanics package — seed/reserved
	// arrive as plain inputs from session, so the struct must not
	// grow a back-pointer to toolchain/frontend.
	"alloc.Allocator":   8, // -byID lazy DerivedByID index removed with its only reader (Phase 10.1 dead sweep)
	"alloc.DerivedType": 4,
	"alloc.BulkItem":    2,
	// ir (Phase 2): every exported IR struct capped at landing
	// size. Envelopes stay small (Stmt 3, TypeRef 8, HeaderDecl
	// 8); shape facts live on sealed payloads, so a new kind
	// adds a payload entry here, not envelope fields. Expr: 5
	// at landing, raised to 6 in Phase 3.1 (T5) when the sealed
	// sema Ref slot landed — the only planned envelope growth.
	"ir.TypeRef":                   7, // sealed Named payload replaces SymbolID/HasSymbol/Name envelope fields (8R Inc8); +ScalarCarrier D3 stamp
	"ir.GenericPayload":            3,
	"ir.FuncPayload":               1,
	"ir.AliasPayload":              4, // +ChildID/HasChildID D3 stamp
	"ir.FuncSig":                   2,
	"ir.FuncTypeRef":               2,
	"ir.Expr":                      8, // +EventID/HasEventID D3 stamp
	"ir.LiteralPayload":            2, // Text + typed Value (8R Inc4; kind+neg folded into Value)
	"ir.IdentPayload":              2,
	"ir.MemberPayload":             7, // stamps grouped by family (tour T6): Prop/Receiver/Editor pointers replace flat fields + Has bits
	"ir.PropStamp":                 2,
	"ir.ReceiverStamp":             1,
	"ir.EditorStamp":               2,
	"ir.CallPayload":               4, // +APIID/HasAPIID D3 stamp
	"ir.UnaryPayload":              2,
	"ir.BinaryPayload":             4,
	"ir.CastPayload":               4, // +LitAction/HasLitAction sema stamp (8R Inc9b)
	"ir.TypeofPayload":             1,
	"ir.IdentLiteralPayload":       2,
	"ir.GenericPostfixPayload":     2,
	"ir.IndexPayload":              3,
	"ir.ListPayload":               2,
	"ir.MapItemIR":                 3,
	"ir.MapPayload":                2,
	"ir.NamedFieldIR":              3,
	"ir.TuplePayload":              3,
	"ir.VectorPayload":             3,
	"ir.LocStringPayload":          2,
	"ir.AnonFuncPayload":           1,
	"ir.OutVarPayload":             3,
	"ir.Block":                     2,
	"ir.Stmt":                      3,
	"ir.BlockPayload":              1,
	"ir.ExprStmtPayload":           1,
	"ir.CallStmtPayload":           1,
	"ir.VarDeclPayload":            5,
	"ir.AssignPayload":             3,
	"ir.FuncPointAssignPayload":    2,
	"ir.SelfModifyPayload":         2,
	"ir.ReturnPayload":             1,
	"ir.IfPayload":                 5,
	"ir.WhilePayload":              2,
	"ir.RangeForIR":                7,
	"ir.ForClauseIR":               6,
	"ir.ForPayload":                3,
	"ir.SwitchClauseIR":            4,
	"ir.SwitchPayload":             3, // +SubjectSlot capture slot (stock switch shape, 2026-12-30)
	"ir.Param":                     7,
	"ir.Func":                      9, // +ParamBase/HasParamBase: lower stamps anon param base (single slot owner)
	"ir.Field":                     8, // +ReadOnly (Phase 4 assembly attrs); +PropID/HasPropID D3 stamp
	"ir.EventListener":             8,
	"ir.Graph":                     11, // +PlatformBoth (both-decorators declare flags, 2026-12-30)
	"ir.HeaderDecl":                9,  // +Symbol sema identity stamped by lower, kills emit reverse-map (8R Inc8)
	"ir.TupleHeaderPayload":        1,
	"ir.ComponentHeaderPayload":    3, // +Bases (Phase 4 [combine] bases)
	"ir.EnumHeaderPayload":         2, // +ElemCarrier D3 stamp
	"ir.EnumMemberIR":              3,
	"ir.DefineHeaderPayload":       1,
	"ir.FuncPointHeaderPayload":    1,
	"ir.FuncHeaderPayload":         1,
	"ir.EventHeaderPayload":        1,
	"ir.DeclareGraphHeaderPayload": 1,
	"ir.AliasHeaderPayload":        1,
	"ir.File":                      6,
	// sema registry (Phase 3.1): identity/envelope structs at
	// landing size. Registry carries only indexes; Symbol is
	// identity + AST node (Ref/Facts join in later families).
	"sema.Module":         2,
	"sema.SymbolID":       5,
	"sema.Symbol":         2,
	"sema.Entry":          2,
	"sema.ResolvedImport": 2,
	"sema.LookupResult":   3,
	"sema.Registry":       16, // +compBases (Pattern A) +editorGraphs/editorEnums (Pattern C) +wireIDs (mirror/editor wire-ID join for DerivedTypeID) +mirror (retained for storage erased-name joins, 8R Inc2) +declIndex (declOf map index, 8R Inc3-perf) +alloc (identity oracle retention, 8R Inc9b) +hasEditor (receiver return stamping gate, Phase 8 C3) +memberSymbols/graphFirst (Build-time lookup indexes, perf audit 2026-12-30) +implicitEnums (reviewed element-enum operand table, AttachImplicitEnums 2026-12-30)
	// sema Ref union (Phase 3.1 T5): envelope is kind+payload
	// only; each family adds its payload cap here, never a
	// field on Ref.
	"sema.Ref":                2,
	"sema.TypeNameRefPayload": 2,
	// sema TypeHandle (Phase 3 type-assign): sealed envelope
	// like Ref; new type shapes add payload caps here.
	"sema.TypeHandle":         2,
	"sema.ScalarTypePayload":  1,
	"sema.NamedTypePayload":   1,
	"sema.ListTypePayload":    1,
	"sema.MapTypePayload":     2,
	"sema.ParamType":          2,
	"sema.FuncTypePayload":    4,
	"sema.GenericTypePayload": 2,
	// sema cast (Phase 3 cast) + call (Phase 3 call-candidates):
	// input descriptors and match results at landing size.
	"sema.ValueForm":          9, // +Composite: composite-literal cast gate moved into cast core; +EnumEditor: editor enum items cast to entity views; +CtorTarget/HasCtor (Pattern F); LiteralText -> typed Literal (8R Inc4, same count)
	"sema.CastValue":          2,
	"sema.CastResult":         4,
	"sema.CallParam":          3,
	"sema.Candidate":          9,
	"sema.CallArg":            2,
	"sema.MatchContext":       1,
	"sema.MatchResult":        3,
	"sema.FuncValueCandidate": 2,
	"sema.CallRefPayload":     5,
	// sema control (Phase 3 control): loop/output plan structs.
	"sema.IndexPlan":            3,
	"sema.LoopState":            1,
	"sema.OutputDecl":           3,
	"sema.OutputBuffer":         2,
	"sema.CollectionABI":        4,
	"sema.VectorABI":            4,
	"sema.AxisABI":              2,
	"sema.NamedValue":           2,
	"sema.TupleFieldValue":      6,
	"sema.defaultGuard":         1,
	"sema.TupleFieldRefPayload": 3,
	"sema.GraphTarget":          4,
	"sema.Selector":             5,
	"sema.EditorGraphField":     4,
	"sema.GraphRefPayload":      2,
	"sema.GraphFieldRefPayload": 3,
	"sema.EntityRefPayload":     1,
	"sema.ResolvedEnumItem":     6, // +Value typed literal (Phase 4 emit member literal; text -> typed in 8R Inc4)
	"sema.ElementEnumRequest":   3,
	"sema.ElementEnumValue":     4,
	"sema.ElementEnumRecorder":  2, // +order (first-encounter manifest order, Phase 8 C7)
	"sema.EnumValueRefPayload":  5, // +Value typed literal (Phase 4 emit member literal; text -> typed in 8R Inc4) +Qualified (three-part facts gate, 2026-12-30)
	"sema.PlatformGate":         2,
	"sema.PlatformViolation":    5,
	// sema checker (Phase 4): walker verdict structs and the
	// new Ref payloads land with their caps.
	"sema.Resolved":             9, // +LitCast/HasLitCast stamped verdict (8R Inc9b)
	"sema.ResolvedParam":        7,
	"sema.ResolvedSig":          4,
	"sema.ResolvedField":        2,
	"sema.CheckResult":          6, // +TypesBySpan (Phase 4 lower type positions)
	"sema.LocalRefPayload":      0,
	"sema.SelfFieldRefPayload":  2,
	"sema.FuncValueRefPayload":  2,
	"sema.EventValueRefPayload": 1,
	"sema.PropertyRefPayload":   3,
	"sema.VectorAxisRefPayload": 2,
	"dialect.opcodeRow":         5,
	"emit.EmittedAssembly":      2,
	"emit.EmittedGraph":         2,
	"emit.Deps":                 7, // Generics pre-pass internalised (8R Inc9a) +Debug (stock -d log-strip gate, V1 Alloc.Debug)
	"emit.assemblyCtx":          4, // decl-kind handler ctx (8R Inc3)
	"emit.assemblyAccum":        5, // per-file assembly sections (8R Inc3)
	// (8R Inc9: headerRow/assemblyHeaderRow/headerCheckRow/
	// genericCollectCtx/genericCollectRow deleted — keyed
	// tables on contract.KeyedRow replace all four wrappers.)
	"lower.headerCtx":     3, // header handler ctx (8R Inc3)
	"sema.headerCheckCtx": 2, // header-check ctx (8R Inc3)
	// carrier behavior (8R Inc5): table keys/ctx at landing size;
	// facts stay on dialect.Carrier (cap 17 unchanged).
	"emit.encodeKey": 2,
	// emit.castLitKey deleted in 8R Inc9b (cast matrix moved to sema stamps).
	"sema.litCastCtx": 3,
	// operator matrices (8R Inc6): operand classes and row
	// ctxs at landing size. (8R Inc9: emit assignBaseRow/
	// assignTokenRow/vectorOpTokenRow/unaryOpRow deleted —
	// arrays indexed by the dense dialect enums replace them.)
	"sema.opndClass":    5,
	"sema.binOpCtx":     8,
	"sema.unOpCtx":      3,
	"sema.arithRankRow": 2,
	// assembly (Phase 5): facts/index/manifest/bundle structs at
	// landing size. GraphFacts mirrors V1 alloc.Facts field-for-
	// field; Index is the immutable dependency tables; raising a
	// cap means a reason here (same rule as every package).
	"assembly.GraphFacts":     5,
	"assembly.BoundProperty":  2,
	"assembly.DependencyRow":  5,
	"assembly.ScriptManifest": 5,
	"assembly.Index":          6,
	"assembly.OperandRole":    2,
	"assembly.Bundle":         1,
	"assembly.BundleInput":    4,
	"assembly.factDeriver":    6, // +suppressEnumComp (field-decl enum registration exception)
	// validate (Phase 6): the independent bundle validator's
	// input envelope; growing it means a new evidence source,
	// which must be argued, not slipped in.
	"validate.Options": 7, // +Mirror (stock declaration tables, V1 Context) +AllocatedEnums (session-allocated editor enum names) +DerivedIDs (allocator derived shapes, V1 Context derived tables) +Workers (configurable fan-out cap, Phase 9.6a; output-invariant tuning knob, not evidence)
	// parity (Phase 6): the comparator verdict shape; a new
	// diff category needs a reason here, not a stray field.
	"parity.Report": 8, // +Conflicts (D7 isomorphism verdict)
	// session (Phase 6): the composition root's envelopes.
	// Growing Request means a new compile input source that
	// must argue its single-read provenance here.
	"session.Request": 10, // +Cache L3 store seam (Phase 9.1b) +Workers (configurable stage-pool cap, Phase 9.6a; output-invariant tuning knob, not an input source) +Debug (stock -d mode; changes emit log stripping, keyed in L3) +CacheNamespace (backend ProducerVersion; busts L3 across producer bumps)
	"session.Result":  4,  // +ReturnOracle same-compile parity oracle (D7) +CacheHit L3 outcome flag for pairing telemetry (11.5; output-invariant reporting, not an input)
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
		"ast":       "frontend/ast",
		"blobstore": "blobstore",
		"lexer":     "frontend/lexer",
		"alloc":     "alloc",
		"ir":        "ir",
		"sema":      "sema",
		"lower":     "lower",
		"emit":      "emit",
		"assembly":  "assembly",
		"validate":  "validate",
		"parity":    "parity",
		"session":   "session",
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

// internalImportAllowlist is the Phase 2 seed of the import DAG:
// each listed package may import only the internal packages named
// (suffixes under craftland/compiler/internal/). Stdlib is always
// allowed. Widening an entry needs the reason recorded here —
// V1's alloc imported the syntax index and V3's session grew
// heuristics partly because nothing stopped the edges. Packages
// join the table as they land (sema/lower/emit tighten it further).
var internalImportAllowlist = map[string][]string{
	// Phase 1 packages (backfilled 2026-12-28 audit): contract
	// and dialect are leaves (stdlib only); source reads
	// contract digests; toolchain assembles contract+dialect+
	// source. Entries are the imports the packages actually have
	// today — a new edge must widen this table first.
	// 8R Inc4 widenings: frontend/ast -> dialect (LiteralValue/
	// Decimal types it produces; ir cannot import ast, so the
	// shared typed value must live in the vocabulary leaf) and
	// wire -> dialect (VarValueBigFloat encodes dialect.Decimal
	// parts; dialect imports nothing internal, so no cycle).
	"contract": {},
	"dialect":  {},
	// blobstore (Phase 9.1a): bounded cache IO boundary,
	// stdlib only — a leaf like source.
	"blobstore": {},
	// parallel (Phase 9.3 seam promoted): deterministic worker
	// pool, stdlib only — a leaf like blobstore; callers own
	// per-index slots and merge in canonical order.
	"parallel":       {},
	"wire":           {"dialect"},
	"source":         {"contract"},
	"toolchain":      {"contract", "dialect", "source"},
	"alloc":          {"dialect"},
	"frontend/ast":   {"contract", "dialect"},
	"frontend/lexer": {"contract"},
	// parser -> dialect (8R Inc4): token kinds map to
	// dialect.LiteralKind at the single literal parse point.
	"frontend/parser": {"contract", "source", "frontend/ast", "frontend/lexer", "dialect"},
	// ir -> sema is the Ref slot edge (Phase 3.1 T5): ir carries
	// sema.Ref verbatim. One-directional by construction —
	// sema payloads never reference ir types.
	"ir": {"contract", "dialect", "sema"},
	// sema reads parsed AST; contract joined at T5 for Span in
	// Ref payloads; alloc joined at T6 for the symbol-phase
	// bulk allocation; dialect joined at type-assign for
	// carrier pins/handles (single source in dialect).
	// toolchain joined at graph-refs for EditorSnapshot graph
	// registration joins (one-directional: toolchain never
	// imports sema).
	"sema": {"frontend/ast", "contract", "alloc", "dialect", "toolchain"},
	// lower (Phase 4): copies checker verdicts into IR. Edges:
	// ast (walk), sema (CheckResult/Registry facts), ir (output),
	// alloc (frozen ID lookups), contract (Bag/spans), dialect
	// (carrier rows). Resolution entry points are banned by
	// TestNoResolveInLowerEmit below.
	// parallel joined when LowerProject went per-file parallel
	// (Phase 9.3): leaf pool edge, no semantics.
	"lower": {"frontend/ast", "sema", "ir", "alloc", "contract", "dialect", "parallel"},
	// emit (Phase 4): encodes IR only. Edges: ir (input), wire
	// (output schemas), dialect (pins/opcodes), sema (Ref
	// payloads + registry identity facts), alloc (frozen ID
	// lookups), contract (Bag/spans), toolchain (mirror/editor
	// ID tables). No frontend/ast edge: emit never sees source.
	// parallel joined at Phase 9.3 wave 2 for EmitGraphs
	// fan-out (per-file builder clones over read-only indexes).
	"emit": {"ir", "wire", "dialect", "sema", "contract", "parallel"}, // identity via Registry oracle only (8R Inc9b; alloc/toolchain edges deleted)
	// assembly (Phase 5): consumes emitted wire (emit/wire),
	// IR facts sources (ir/sema), frozen IDs (alloc), the
	// editor tier (toolchain), dialect constants, and
	// contract diagnostics. It imports emit types only
	// (EmittedGraph/EmittedAssembly) — never the reverse: emit
	// reaches assembly solely through Deps func seams injected
	// by session, keeping the edge one-directional.
	// parallel joined for staged-tree file writes in
	// WriteBundle (Phase 9.3): leaf pool edge.
	"assembly": {"alloc", "contract", "dialect", "emit", "ir", "parallel", "sema", "toolchain", "wire"},
	// parity (Phase 6 comparator): pure canonicalization over
	// decoded wire plus dialect pins and the editor snapshot
	// type. Its _test.go smoke harness files may import widely
	// and are exempt by design (archguard scans non-test only).
	// contract added in 8R Inc7 solely for SortedKeys, the one
	// owned key-sorting helper (leaf package, no back-edge).
	// sema added in D7 solely for the ReturnClassOracle
	// interface type (sema owns the return-class keys; the
	// edge is acyclic — sema never imports parity).
	// assembly joined at Phase 10 tour T11: parity decodes the
	// manifest into assembly.ScriptManifest (single schema
	// owner; assembly does not import parity, acyclic).
	"parity": {"assembly", "contract", "dialect", "sema", "toolchain", "wire"},
	// validate (Phase 6): independent, bytes-only. Edges:
	// wire (schemas), assembly (manifest name/BlobSourcePath/
	// OperandRole types), dialect (pins/opcodes/IDFloor),
	// toolchain (EditorSnapshot), contract (Bag). NEVER emit
	// or sema — the checker must not share code with producers.
	// parallel joined for per-graph checkGraph fan-out
	// (Phase 9.3): leaf pool edge; validate stays bytes-only.
	"validate": {"assembly", "contract", "dialect", "parallel", "toolchain", "wire"},
	// session (Phase 6): composition root only — it wires the
	// pipeline stages and may import every stage package, but
	// decides nothing itself (no heuristics; the V3 P0-A
	// anti-pattern stays forbidden by review of this list).
	// blobstore joined at Phase 9.1b: session's L3 cache seam
	// (Request.Cache) — blobstore is a stdlib-only leaf, so the
	// edge is acyclic and carries no compiler semantics.
	// ir joined at Phase 9.1c: session's L2 cache layer
	// encodes/decodes lowered ir.Files directly (layer later
	// removed as net-negative at 9.2 step-0; edge kept for the
	// ir types session still names).
	// parallel joined for parseAll (Phase 9.3): leaf pool edge.
	"session": {"alloc", "assembly", "blobstore", "contract", "dialect", "emit", "frontend/ast", "frontend/parser", "ir", "lower", "parallel", "sema", "source", "toolchain", "validate", "wire"},
	// backend (Phase 9.4): the wrapper-facing seam — owns input
	// loading, identity/proof, and publish. It may import the
	// stage packages it composes (session/toolchain/assembly/
	// source/blobstore) plus sema only for the PlatformGate
	// value type; nothing may import backend except cmd/tests
	// (it is the outermost internal package).
	"backend": {"assembly", "blobstore", "contract", "sema", "session", "source", "toolchain"},
	// studiowrap (Phase 9.6): the Studio slot adapter, outermost
	// like backend — composes backend (compile/publish), parity
	// (shadow compare) and blobstore (cache). Nothing internal
	// imports it; only cmd/fcwrap does.
	"studiowrap": {"backend", "blobstore", "parity", "session"},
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
// the wrapper layer. Ported from V3's TestCorePurity list.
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

// TestHeaderKindExhaustiveness pins Phase 8R Inc3: every
// ir.HeaderKind has a handler row in lower and in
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
	// sema keys by dialect.HeaderKind via ast.DeclKindOf since
	// Inc9 (the enum lives in dialect, which sema already
	// imports): same set-equality as the other stages. The
	// GraphDecl fallback row has no kind and stays out.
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
