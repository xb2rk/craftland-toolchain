package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fieldRatchet caps field counts for CORE envelope structs
// only: sealed unions (Ref/TypeHandle families), checker
// verdicts, wire/dialect vocabulary rows, and the
// composition-root envelopes. Ordinary data structs (AST
// nodes, IR payloads, toolchain mirrors, options) are not
// ratcheted — their shapes are pinned by corpus/golden
// tests, and a per-struct cap table only forces framework
// churn. Raising a cap needs a reason in the same commit.
var fieldRatchet = map[string]int{
	// contract envelopes.
	"contract.Diagnostic": 6, // +Kind: typed sub-classification replaces message-prefix stock mapping
	"contract.Span":       6,
	"contract.Bag":        2,
	"contract.Rule":       3,
	"contract.Row":        2,
	"contract.KeyedRow":   2, // Key + Row
	"contract.KeyedTable": 2, // rows + order
	// dialect vocabulary rows.
	"dialect.Carrier":       17,
	"dialect.LiteralValue":  2, // sealed envelope Kind+Lit
	"dialect.Decimal":       3,
	"dialect.CollectionABI": 4, // ABI specs are dialect data, not sema state
	"dialect.VectorABI":     4,
	"dialect.AxisABI":       2,
	// wire vocabulary.
	"wire.Msg":       3,
	"wire.RawField":  4,
	"wire.Field":     2,
	"wire.FieldSpec": 4,
	// sema identity + registry root.
	"sema.Module":        2,
	"sema.SymbolID":      5,
	"sema.Symbol":        2,
	"sema.Registry":      18, // +compBases (cross-origin union) +editorGraphs/editorEnums +wireIDs (mirror/editor wire-ID join) +mirror (storage erased-name joins) +declIndex (declOf index) +alloc (identity oracle) +hasEditor (receiver return gate) +memberSymbols/graphFirst (lookup indexes) +implicitEnums (reviewed element-enum table) +declInfos (Build-time normalized decl facts) +shadowDefines (unregistered project plain defines)
	"sema.DeclInfo":      27, // +GraphDecl/DeclareGraphDecl/DeclareFunc concrete-form flags; +define/alias/enum computed facts (target, bare name, notnull, alias expr+leaf, enum carrier/literal/element/member facts); +Deprecated/Preview use-site warning flags
	"sema.DeclFieldFact": 9,  // +Deprecated/Preview field warning flags
	// sema Ref union: envelope is kind+payload only; each
	// family adds its payload cap here, never a field on Ref.
	"sema.Ref":                  2,
	"sema.TypeNameRefPayload":   2,
	"sema.CallRefPayload":       5,
	"sema.TupleFieldRefPayload": 3,
	"sema.GraphRefPayload":      2,
	"sema.GraphFieldRefPayload": 3,
	"sema.EntityRefPayload":     1,
	"sema.EnumValueRefPayload":  5, // +Value typed literal +Qualified (three-part facts gate)
	"sema.LocalRefPayload":      1, // +DeclSpan wire declPos anchor
	"sema.SelfFieldRefPayload":  2,
	"sema.FuncValueRefPayload":  2,
	"sema.EventValueRefPayload": 1,
	"sema.PropertyRefPayload":   3,
	"sema.VectorAxisRefPayload": 2,
	// sema TypeHandle: sealed envelope like Ref; new type
	// shapes add payload caps here.
	"sema.TypeHandle":         2,
	"sema.ScalarTypePayload":  1,
	"sema.NamedTypePayload":   1,
	"sema.ListTypePayload":    1,
	"sema.MapTypePayload":     2,
	"sema.ParamType":          2,
	"sema.FuncTypePayload":    4,
	"sema.GenericTypePayload": 2,
	// sema operand/verdict envelopes.
	"sema.ValueForm":     10, // +Composite gate; +EnumEditor; +CtorTarget/HasCtor; LiteralText -> typed Literal; +BitwiseFailed fold marker
	"sema.CastValue":     2,
	"sema.CastResult":    5,  // +Reject typed failure class riding the verdict
	"sema.Resolved":      10, // +LitCast/HasLitCast stamped verdict; TempCaptureObject/Index per-operand stamps replace the single TempCapture bool
	"sema.ResolvedParam": 8,  // +DeclSpan declPos anchor (out keyword for out params)
	"sema.ResolvedSig":   4,
	"sema.ResolvedField": 2,
	"sema.CheckResult":   7, // +TypesBySpan (lower type positions) +TypeOrder (encounter-order intern walk)
	// sema compound lvalue model.
	"sema.Place":      5, // +Readonly (assign-target classification fact)
	"sema.IndexPlace": 2,
	// ir envelopes (sealed payloads carry the shapes).
	"ir.TypeRef": 6, // sealed Named payload; +ScalarCarrier stamp; Class dropped (payload type discriminates)
	"ir.Expr":    7, // +EventID/HasEventID D3 stamp; Kind dropped (payload type discriminates)
	"ir.Stmt":    2, // Kind dropped (payload type discriminates)
	// session composition envelopes: growing Request means a
	// new compile input source that must argue its
	// single-read provenance here.
	"session.Request": 11, // +Cache L3 store seam +Workers (stage-pool cap; output-invariant tuning knob, not an input source) +Debug (stock -d; keyed in L3) +CacheNamespace (ProducerVersion; busts L3 across bumps) +WantIndex (editor index reporting; output-invariant, bypasses L3 hits)
	"session.Result":  5,  // +ReturnOracle same-compile parity oracle +CacheHit L3 outcome flag (output-invariant reporting, not an input) +Index registry symbol rows (WantIndex only)
	// assembly output envelope.
	"assembly.ScriptManifest": 5,
}

// TestStructFieldRatchet enforces fieldRatchet for the listed
// core structs, located by parsing the owning package with go/ast. A
// listed struct that disappears is a failure, not a skip: silently
// dropping the cap would quietly un-ratchet the struct.
func TestStructFieldRatchet(t *testing.T) {
	root := compilerRoot(t)
	// Package name -> directory under internal/ to scan. A
	// ratcheted struct's package must be listed here when its
	// entry lands.
	packages := map[string]string{
		"contract": "contract",
		"dialect":  "dialect",
		"wire":     "wire",
		"ir":       "ir",
		"sema":     "sema",
		"assembly": "assembly",
		"session":  "session",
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
