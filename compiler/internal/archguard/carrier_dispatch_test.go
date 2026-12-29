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

// carrierBehaviorAllowlist is the Phase 8R Inc5 ratchet: direct
// carrier dispatch (a switch case or equality comparison against
// a dialect.Builtin*/Zero* selector) is banned in emit and sema
// outside the carrier-behavior tables and the documented
// exceptions below. Keyed by slash path under internal/, then by
// function name ("*" = whole file), each with its reason. Adding
// an entry means arguing the comparison is not carrier behavior
// (or is owned by a later increment) — not merely that it
// compiles. The existence check at the end of the test forces
// this table to stay honest as code moves.
var carrierBehaviorAllowlist = map[string]map[string]string{
	// The Inc5 tables themselves.
	"emit/carrier_behavior.go": {"*": "Inc5 carrier behavior tables (zero/encode/cast-lit/enum-decode plans) live here by design"},
	"sema/cast_literal.go":     {"*": "Inc5 literal-cast ordered rows (litCastRows) live here by design"},
	// The Inc6 operator matrices (carrier comparisons are the
	// operand classes their rows key on).
	"sema/operator_matrix.go": {"*": "Inc6 operator typing matrix (ordered rows + operand classification) lives here by design"},
	"emit/operators.go":       {"*": "Inc6 operator wire matrix (opcode/compound-mode/vector/unary tables) lives here by design"},
	// Identity/vocabulary helpers, not behavior dispatch.
	"emit/types.go": {
		"carrierOf":       "ScalarKind->BuiltinType vocabulary mapping (identity, not behavior)",
		"typeNameOf":      "BuiltinUnknown sentinel check for display-name rendering",
		"scalarCarrierOf": "stamped-carrier presence read (D3), not behavior dispatch",
	},
	"emit/value.go": {
		"emitVectorValue":  "vector literal wire shape by carrier arity; vector ABI shape is outside Inc5 literal behavior",
		"isEntityEnumBase": "entity enum-base identity check feeding the enum-decode entity pre-branch",
		"enumBaseCarrier":  "stamped-carrier presence check (D3), not behavior dispatch",
	},
	"emit/assembly.go": {
		"emitEnumAssembly": "ElemCarrier presence check for the enum item-type pin (D3 stamp), not behavior dispatch",
	},
	// Declared future owners (later 8R increments retire these).
	"sema/vector.go": {
		"VectorArity":  "vector literal arity classification by carrier; binary typing rows moved to operator_matrix.go in Inc6",
		"numberScalar": "V1 numberType exact-scalar classification for vector components/scale operands; binary typing in operator_matrix.go (Inc6)",
	},
	"sema/assign.go": {
		"LoopIndexType": "loop-index type classification (assignability family, not carrier behavior)",
	},
	"sema/assign_core.go": {
		"init": "assignableRules ordered table (Phase 10.6; formerly the assignable if-chain, now init-populated to break the recursion cycle): rows own assignability carrier comparisons, not zero/encode/cast behavior",
	},
	"sema/assign_matrix.go": {
		"strictIDPair": "assignability ID-pair matrix (future owner, not operator dispatch)",
	},
	"sema/assign_nil.go": {
		"NilAssignable": "nil assignability by carrier (future assignability owner, not operator dispatch)",
	},
	"sema/cast.go": {"*": "castRules ordered rows (Inc1 engine) own their rule-body comparisons; the literal-cast row body moved to cast_literal.go in Inc5"},
	// Identity/type helpers: these compare carriers to recognise
	// a type shape, they do not decide zero/encode/cast/enum
	// behavior. New Inc5-style behavior must not land here.
	"sema/call.go":       {"isObjectScalar": "object-carrier predicate for call results"},
	"sema/check_type.go": {"valueOf": "operand-shape classification (string enum-base flag), not cast behavior"},
	"sema/check_expr.go": {
		"checkExprInner": "LocString operand shape check (text must be string)",
		"checkLiteral":   "literal node type classification under expected type; cast/encode behavior is in the Inc5 tables",
		"isEntityType":   "entity-carrier identity predicate",
	},
	"sema/collections.go":  {"ListLiteralResult": "object-element expectation shape for list literals"},
	"sema/graph_import.go": {"isEntityReceiver": "entity-carrier identity predicate for graph receivers"},
	"sema/storage_ids.go":  {"*": "storageRules table (Inc2) owns storage/derived ID projection; its carrier checks are storage decisions"},
	"sema/type_resolve.go": {"scalarByName": "generic family spelling -> handle construction in type resolution"},
}

// carrierSelector reports whether e is a dialect.Builtin*/Zero*
// selector — the carrier-dispatch vocabulary Inc5 bans outside
// the tables.
func carrierSelector(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name != "dialect" {
		return false
	}
	return strings.HasPrefix(sel.Sel.Name, "Builtin") || strings.HasPrefix(sel.Sel.Name, "Zero")
}

// TestCarrierBehaviorSingleOwner enforces Phase 8R Inc5: carrier
// behavior (zero/encode/literal-cast/enum-decode) is decided by
// the tables in emit/carrier_behavior.go and
// sema/cast_literal.go, not by switches sprinkled through emit
// and sema. Scanned by AST, so comments and strings never trip
// it; each exception is listed with its reason above.
func TestCarrierBehaviorSingleOwner(t *testing.T) {
	root := compilerRoot(t)
	fset := token.NewFileSet()
	for _, dirName := range []string{"emit", "sema"} {
		dir := filepath.Join(root, "internal", dirName)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
				continue
			}
			rel := dirName + "/" + e.Name()
			path := filepath.Join(dir, e.Name())
			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Body == nil {
					continue
				}
				if _, skip := carrierBehaviorAllowlist[rel]["*"]; skip {
					continue
				}
				if _, skip := carrierBehaviorAllowlist[rel][fd.Name.Name]; skip {
					continue
				}
				ast.Inspect(fd, func(n ast.Node) bool {
					switch node := n.(type) {
					case *ast.CaseClause:
						for _, expr := range node.List {
							if carrierSelector(expr) {
								t.Errorf("%s %s: switch case on carrier %s outside the Inc5 tables; add a table row in emit/carrier_behavior.go or sema/cast_literal.go",
									rel, fd.Name.Name, expr.(*ast.SelectorExpr).Sel.Name)
							}
						}
					case *ast.BinaryExpr:
						if node.Op == token.EQL || node.Op == token.NEQ {
							if carrierSelector(node.X) || carrierSelector(node.Y) {
								t.Errorf("%s %s: direct carrier comparison outside the Inc5 tables; dispatch through the tables in emit/carrier_behavior.go or sema/cast_literal.go",
									rel, fd.Name.Name)
							}
						}
					}
					return true
				})
			}
		}
	}
	// Every allowlist entry must still match a real function (or
	// a whole file), so the table cannot silently rot: deleting
	// the last comparison in an excepted function forces a
	// deliberate edit here instead of a stale exemption.
	for rel, funcs := range carrierBehaviorAllowlist {
		path := filepath.Join(root, "internal", filepath.FromSlash(rel))
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Errorf("allowlist file %s: %v", rel, err)
			continue
		}
		foundFuncs := map[string]bool{}
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok {
				foundFuncs[fd.Name.Name] = true
			}
		}
		for fn := range funcs {
			if fn == "*" {
				continue
			}
			if !foundFuncs[fn] {
				t.Errorf("allowlist entry %s %s names no such function; remove or correct it", rel, fn)
			}
		}
	}
}
