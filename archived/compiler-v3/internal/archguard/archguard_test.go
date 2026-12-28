package archguard_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

// allowedEdges locks the internal package DAG (V2 config/archguard
// pattern): every new cross-package dependency must amend this table
// with a reason in the commit message. Leaf packages have no edges.
var allowedEdges = map[string]map[string]bool{
	"contract":       {},
	"dialect":        {"contract": true},
	"source":         {"contract": true},
	"wire":           {},
	"alloc":          {"dialect": true}, // StableMaxID alias (single numeric source)
	"toolchain":      {"contract": true, "dialect": true, "source": true},
	"frontend/ast":   {"contract": true},
	"frontend/lexer": {"contract": true},
	"frontend/parser": {
		"contract": true, "source": true,
		"frontend/ast": true, "frontend/lexer": true,
	},
	// parity is a test-only comparator: production code must never
	// import it (enforced separately below); its own edges are pure.
	"parity":        {"dialect": true, "wire": true}, // OB56Floor magnitude gate for boxed IDs
	"testkit":       {},                             // shared test fixtures; production imports forbidden below
	"archguard":     {},
	"sema":          {"contract": true, "dialect": true, "frontend/ast": true, "frontend/parser": true, "source": true, "toolchain": true, "alloc": true},
	"ir":            {"contract": true, "dialect": true, "frontend/ast": true, "sema": true},                                                             // TypeRef carrier + AST func sig sharing
	"lower":         {"contract": true, "dialect": true, "frontend/ast": true, "ir": true, "sema": true, "source": true},                                 // vector head carrier boundary
	"emit":          {"alloc": true, "contract": true, "dialect": true, "frontend/ast": true, "ir": true, "sema": true, "toolchain": true, "wire": true}, // reads RefKind/TypeClass constants; Resolve* forbidden below
	"assembly":      {"contract": true, "dialect": true, "emit": true, "ir": true, "toolchain": true, "wire": true},
	"validate":      {"assembly": true, "contract": true, "dialect": true, "wire": true},
	"session":       {"alloc": true, "assembly": true, "contract": true, "dialect": true, "emit": true, "frontend/ast": true, "frontend/parser": true, "ir": true, "lower": true, "sema": true, "source": true, "toolchain": true, "validate": true, "wire": true},
	"cmd/fccompile": {"session": true},
}

// corePurePackages must never pull process/network machinery; IO enters
// only through io/fs seams in source/toolchain (and session later).
var corePurePackages = []string{
	"contract", "dialect", "wire", "alloc", "parity",
	"frontend/ast", "frontend/lexer", "frontend/parser",
}

var forbiddenImports = []string{"os/exec", "net", "net/http", "plugin"}

const modulePrefix = "craftland/compiler-v3/internal/"

// fieldRatchet caps struct field counts for named core structs. Raising
// a cap requires updating INVENTORY-V1-V25.md §8 with provenance for the
// new field in the same commit.
var fieldRatchet = map[string]int{
	"wire.Msg":             2,
	"wire.RawField":        4,
	"contract.Span":        6,
	"dialect.Descriptor":   6,
	"dialect.OpcodeSpec":   2,
	"toolchain.Generation": 10,
	"parity.renamer":       2,
	// Core sema/toolchain structs measured by go/ast (audit cleanup):
	// Ref is a flat per-kind union — splitting it into payload
	// structs is an increment-5 decision; until then the cap locks
	// 24. Any growth needs an INVENTORY §8 provenance row first.
	"sema.Ref":                 25,
	"sema.Symbol":              20,
	"sema.Index":               16,
	"sema.checker":             14, // +elementEnumValues (P0 manifest element-enum facts)
	"sema.TypeInfo":            12,
	"toolchain.EditorSnapshot": 14,
	// IR core (increment 5): HeaderDecl unifies header decl kinds —
	// split per kind when emit grows a consumer for each.
	"ir.TypeRef":    13,
	"ir.HeaderDecl": 17,
	"ir.Graph":      10,
	"ir.Expr":       7,
	"ir.Stmt":       3,
	"ir.Func":       7,
	"ir.Param":      7,
}

func internalRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	// internal/archguard/archguard_test.go -> internal/
	return filepath.Dir(filepath.Dir(file))
}

func packageDirs(root string) []string {
	entries, err := os.ReadDir(root)
	if err != nil {
		panic(err)
	}
	var dirs []string
	var walk func(dir, rel string)
	walk = func(dir, rel string) {
		sub, err := os.ReadDir(dir)
		if err != nil {
			panic(err)
		}
		hasGo := false
		for _, e := range sub {
			if e.IsDir() {
				name := e.Name()
				// Package dirs are single-level under internal plus
				// frontend/*; accept any dir containing .go files.
				walk(filepath.Join(dir, name), filepath.ToSlash(filepath.Join(rel, name)))
				continue
			}
			if strings.HasSuffix(e.Name(), ".go") {
				hasGo = true
			}
		}
		if hasGo {
			dirs = append(dirs, rel)
		}
	}
	for _, e := range entries {
		if e.IsDir() {
			walk(filepath.Join(root, e.Name()), e.Name())
		}
	}
	sort.Strings(dirs)
	return dirs
}

func goFiles(dir string, tests bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		isTest := strings.HasSuffix(name, "_test.go")
		if isTest != tests {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out
}

func importsOf(fset *token.FileSet, file string) []string {
	f, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
	if err != nil {
		return nil
	}
	var out []string
	for _, imp := range f.Imports {
		out = append(out, strings.Trim(imp.Path.Value, `"`))
	}
	return out
}

func TestPackageDAG(t *testing.T) {
	root := internalRoot(t)
	fset := token.NewFileSet()
	for _, rel := range packageDirs(root) {
		allowed, registered := allowedEdges[rel]
		if !registered {
			t.Fatalf("package %q not registered in allowedEdges (amend table with reason)", rel)
		}
		dir := filepath.Join(root, filepath.FromSlash(rel))
		for _, file := range goFiles(dir, false) {
			for _, imp := range importsOf(fset, file) {
				if strings.HasPrefix(imp, modulePrefix) {
					dst := strings.TrimPrefix(imp, modulePrefix)
					dst = strings.TrimPrefix(dst, "cmd/")
					if !allowed[dst] {
						t.Fatalf("%s: import %q not in allowedEdges[%q] (amend table with reason)", filepath.Base(file), imp, rel)
					}
				}
				// parity and testkit are test-only: production code
				// never imports them.
				if imp == modulePrefix+"parity" || imp == modulePrefix+"testkit" {
					t.Fatalf("%s: production file imports %s (test-only package)", file, imp)
				}
			}
		}
	}
}

func TestCorePurity(t *testing.T) {
	root := internalRoot(t)
	fset := token.NewFileSet()
	for _, rel := range corePurePackages {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		for _, file := range goFiles(dir, false) {
			for _, imp := range importsOf(fset, file) {
				for _, bad := range forbiddenImports {
					if imp == bad {
						t.Fatalf("%s: core package %q imports forbidden %q", file, rel, imp)
					}
				}
			}
		}
	}
}

func TestStructFieldRatchet(t *testing.T) {
	root := internalRoot(t)
	fset := token.NewFileSet()
	for _, file := range allGoFiles(root) {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			continue
		}
		pkg := f.Name.Name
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
				capN, listed := fieldRatchet[key]
				if !listed {
					continue
				}
				if st.Fields.NumFields() > capN {
					t.Fatalf("%s: %d fields exceeds ratchet %d (update INVENTORY-V1-V25.md §8 with provenance first)", key, st.Fields.NumFields(), capN)
				}
			}
		}
	}
}

// TestLowerDoesNotResolve locks the increment-5/6 gate: lower and
// emit copy sema resolutions and must never re-resolve names.
// Classify (sema type model for declarations) and Lookup (identity
// attach) remain allowed in lower; ResolveType/ResolveCallable are
// sema-body resolution and are forbidden in both packages.
func TestLowerDoesNotResolve(t *testing.T) {
	root := internalRoot(t)
	fset := token.NewFileSet()
	for _, pkg := range []string{"lower", "emit"} {
		dir := filepath.Join(root, pkg)
		for _, file := range goFiles(dir, false) {
			f, err := parser.ParseFile(fset, file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if sel.Sel.Name == "ResolveType" || sel.Sel.Name == "ResolveCallable" {
					t.Fatalf("%s: %s calls %s (copy sema Refs instead of resolving)", file, pkg, sel.Sel.Name)
				}
				return true
			})
		}
	}
}

func allGoFiles(root string) []string {
	var out []string
	for _, rel := range packageDirs(root) {
		out = append(out, goFiles(filepath.Join(root, filepath.FromSlash(rel)), false)...)
		out = append(out, goFiles(filepath.Join(root, filepath.FromSlash(rel)), true)...)
	}
	return out
}
