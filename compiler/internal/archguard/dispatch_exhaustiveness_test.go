package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/ir"
)

// Phase 8R Inc9 dispatch exhaustiveness: emit's stmt/expr
// Kind switches and the facts walker's payload switches must
// name every IR kind/payload. The scan reads case labels via
// go/ast (the same source-scan shape as the carrier-dispatch
// ban): adding an IR kind without a dispatch case anywhere
// in emit goes red here. Lower's ast-type switches are not
// scanned — they fail closed with unsupported diagnostics
// and the 6-project census gates them behaviourally.

// caseLabelNames collects names from switch case clauses in
// the given files: selector Sel names and plain identifiers,
// unwrapping *T forms.
func caseLabelNames(t *testing.T, files []string) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	fset := token.NewFileSet()
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			cc, ok := n.(*ast.CaseClause)
			if !ok {
				return true
			}
			for _, e := range cc.List {
				switch x := e.(type) {
				case *ast.SelectorExpr:
					names[x.Sel.Name] = true
				case *ast.Ident:
					names[x.Name] = true
				case *ast.StarExpr:
					if sel, ok := x.X.(*ast.SelectorExpr); ok {
						names[sel.Sel.Name] = true
					}
				}
			}
			return true
		})
	}
	return names
}

// selectorNames collects every selector Sel name referenced
// anywhere in the files (guard-style dispatch included).
func selectorNames(t *testing.T, files []string) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	fset := token.NewFileSet()
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				names[sel.Sel.Name] = true
			}
			return true
		})
	}
	return names
}

func packageFiles(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out
}

func TestEmitKindDispatchExhaustiveness(t *testing.T) {
	root := compilerRoot(t)
	emitDir := filepath.Join(root, "internal", "emit")
	labels := caseLabelNames(t, packageFiles(t, emitDir))
	for _, k := range ir.AllStmtKinds() {
		if !labels[k.String()] {
			t.Errorf("emit has no case for ir.%s", k.String())
		}
	}
	for _, k := range ir.AllExprKinds() {
		if !labels[k.String()] {
			t.Errorf("emit has no case for ir.%s", k.String())
		}
	}
	// Ref kinds: emit dispatches some by case (member/value/
	// assign switches) and some by Validate-guarded ifs
	// (RefCall, RefEntityRef); RefNone is the unresolved zero
	// Ref, handled by those guards' fallthroughs. Presence as
	// a selector anywhere in emit is the coverage bar.
	refs := selectorNames(t, packageFiles(t, emitDir))
	for _, name := range []string{
		"RefTypeName", "RefCall", "RefTupleField", "RefGraphRef",
		"RefGraphField", "RefEntityRef", "RefEnumValue", "RefLocal",
		"RefSelfField", "RefFuncValue", "RefEventValue", "RefProperty",
		"RefVectorAxis",
	} {
		if !refs[name] {
			t.Errorf("emit never references sema.%s", name)
		}
	}
}

// TestEmitIdentityOracleOnly is the Phase 8R Inc9b ratchet:
// emit production code imports neither alloc nor toolchain
// and never touches mirror tables directly. Numeric
// identity arrives through sema.Registry oracle methods
// (APIID, EventIDByName, PropBinding, DerivedByID, IDFor,
// StableID) — the DAG allowlist above pins the import edge,
// this scan pins the selector surface.
func TestEmitIdentityOracleOnly(t *testing.T) {
	root := compilerRoot(t)
	emitDir := filepath.Join(root, "internal", "emit")
	files := packageFiles(t, emitDir)
	banned := map[string]bool{
		"APIsByFile": true, "EventsByFile": true, "TypesByName": true,
		"UniqueAPI": true, "ComponentsByFile": true, "EnumsByName": true,
	}
	refs := selectorNames(t, files)
	for name := range banned {
		if refs[name] {
			t.Errorf("emit references mirror table %s; use the Registry identity oracle (8R Inc9b)", name)
		}
	}
	// Import-surface half: no alloc/toolchain imports.
	fset := token.NewFileSet()
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if path == "craftland/compiler/internal/alloc" || path == "craftland/compiler/internal/toolchain" {
				t.Errorf("%s imports %s; emit identity flows through sema.Registry only (8R Inc9b)", p, path)
			}
		}
	}
}

func TestFactsPayloadDispatchExhaustiveness(t *testing.T) {
	root := compilerRoot(t)
	factsFile := filepath.Join(root, "internal", "assembly", "facts.go")
	labels := caseLabelNames(t, []string{factsFile})
	// Every stmt, expr, and header payload facts must walk.
	// Type payloads (Generic/Func/Named/Alias) are not in this
	// list: recordTypeComponents recurses TypeRefs separately.
	want := []string{
		// stmt payloads
		"BlockPayload", "ExprStmtPayload", "CallStmtPayload",
		"VarDeclPayload", "AssignPayload", "FuncPointAssignPayload",
		"SelfModifyPayload", "ReturnPayload", "IfPayload",
		"WhilePayload", "ForPayload", "SwitchPayload",
		// expr payloads
		"MemberPayload", "CallPayload", "UnaryPayload",
		"BinaryPayload", "CastPayload", "TypeofPayload",
		"GenericPostfixPayload", "IndexPayload", "ListPayload",
		"MapPayload", "TuplePayload", "VectorPayload",
		"LocStringPayload", "AnonFuncPayload", "LiteralPayload",
		"IdentPayload", "IdentLiteralPayload", "OutVarPayload",
		// header payloads
		"TupleHeaderPayload", "ComponentHeaderPayload",
		"EventHeaderPayload", "FuncHeaderPayload",
		"EnumHeaderPayload", "DefineHeaderPayload",
		"FuncPointHeaderPayload", "DeclareGraphHeaderPayload",
		"AliasHeaderPayload",
	}
	for _, name := range want {
		if !labels[name] {
			t.Errorf("assembly/facts.go has no case for *ir.%s", name)
		}
	}
}
