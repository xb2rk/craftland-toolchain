package parser

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/source"
)

// allASTStructs is every exported struct type in frontend/ast.
var allASTStructs = []string{
	"AliasBinaryExpr", "AliasDecl", "AliasParenExpr", "AliasTypeExpr",
	"AnonFuncExpr", "AssignStmt", "BinaryExpr", "BlockStmt", "BreakStmt",
	"CallExpr", "CallStmt", "CastExpr", "ComponentDecl", "ContinueStmt",
	"DeclareFuncDecl", "DeclareGraphDecl", "DeclarePropDecl", "Decorator",
	"DefineFuncPointDecl", "DefineTypeDecl", "DomainType", "EntityRefExpr",
	"EnumDecl", "EnumMember", "EventHeaderDecl", "EventListenerDecl",
	"ExprStmt", "FieldDecl", "File", "ForClause", "ForStmt", "FuncDecl",
	"FuncHeaderDecl", "FuncPointAssignStmt", "FuncTypeRef",
	"GenericPostfixExpr", "GraphDecl", "IdentExpr", "IdentLiteralExpr",
	"IfStmt", "ImportDecl", "IndexExpr", "ListLitExpr", "LiteralExpr",
	"LocStringLitExpr", "MapItem", "MapLitExpr", "MemberExpr", "NamedField",
	"OutVarArgExpr", "Param", "ParamWithOut", "ParenExpr", "RangeClause",
	"ReturnStmt", "SelfModifyStmt", "Signature", "SwitchClause",
	"SwitchStmt", "TupleDecl", "TupleLitExpr", "TypeofExpr", "TypeRef",
	"UnaryExpr", "VarDecl", "VarDeclStmt", "VectorLitExpr", "WhileStmt",
}

var astPkgPath = reflect.TypeOf(ast.File{}).PkgPath()

// collectASTTypes records the concrete ast struct types reachable
// from v, following pointers/interfaces/slices. Non-ast structs
// (e.g. contract.Span) are leaves: not recorded, not descended.
func collectASTTypes(v reflect.Value, seen map[string]bool) {
	if !v.IsValid() {
		return
	}
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		collectASTTypes(v.Elem(), seen)
	case reflect.Struct:
		t := v.Type()
		if t.PkgPath() != astPkgPath {
			return
		}
		seen[t.Name()] = true
		for i := 0; i < v.NumField(); i++ {
			if !t.Field(i).IsExported() {
				continue
			}
			collectASTTypes(v.Field(i), seen)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			collectASTTypes(v.Index(i), seen)
		}
	}
}

// extraCoverageSnippets exercise node kinds no corpus/valid fixture
// reaches (checked against the missing list this test reports).
var extraCoverageSnippets = []string{
	"declare static graph G {\n  Prop int\n  func DoWork(x int) bool\n}\n",
	"alias P = (int | float) & string\n",
	"define Callback: func(player entity<Player>)\n",
	"graph G {\n  func F() {\n    var cb func(x int) bool\n    var y int = (1 + 2) * 3\n    var z int = a.b.c[0]\n    return\n  }\n}\n",
}

// TestASTNodeKindCoverage walks every tree parsed from the corpus,
// the valid fixtures, and the extra snippets, requiring each
// exported ast struct kind to appear at least once. Acceptance
// alone (zero diagnostics) cannot see a dead parser path; this
// can. When a kind goes missing, add a fixture/snippet reaching
// it — do not shrink the expected set without a recorded reason.
func TestASTNodeKindCoverage(t *testing.T) {
	seen := map[string]bool{}
	parse := func(name string, b []byte) {
		bag := &contract.Bag{}
		f := ParseFile(source.File{ID: 1, Path: name, Bytes: b}, bag)
		if f == nil {
			t.Fatalf("%s: nil file", name)
		}
		collectASTTypes(reflect.ValueOf(f), seen)
	}
	roots := []string{
		fixtureDir(t, "valid"),
		fixtureDir(t, "corpus"),
		// Invalid inputs included: some nodes (e.g. ExprStmt, the
		// bare-expression fallback) are only produced on the
		// recovery path. cases.json is skipped by extension.
		fixtureDir(t, "invalid"),
	}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".fcg" && ext != ".fcc" {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			parse(filepath.Base(path), b)
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
	for _, src := range extraCoverageSnippets {
		parse("snippet", []byte(src))
	}
	var missing []string
	for _, name := range allASTStructs {
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("ast kinds never produced by corpus+fixtures+snippets: %s", strings.Join(missing, ", "))
	}
}
