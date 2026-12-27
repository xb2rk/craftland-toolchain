package dialect

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// TestDescriptorInventory locks every schema/field/opcode/carrier name
// referenced as a literal by emit, assembly and sema/carrier against
// the pinned descriptor. A typo or a new call site without descriptor
// data fails here instead of degrading to field number 0 at runtime
// (the EnumType bug class fixed in R1/R5.2).
func TestDescriptorInventory(t *testing.T) {
	desc, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	schemaNames := map[string]bool{}
	fieldNames := map[string]map[string]bool{}
	for _, s := range desc.WireSchemas {
		schemaNames[s.Name] = true
	}
	for _, f := range desc.WireFields {
		if fieldNames[f.Schema] == nil {
			fieldNames[f.Schema] = map[string]bool{}
		}
		fieldNames[f.Schema][f.Name] = true
		if !schemaNames[f.Schema] {
			t.Errorf("descriptor WireField references unknown schema %q", f.Schema)
		}
	}
	opcodeNames := map[string]bool{}
	for _, op := range desc.Opcodes {
		opcodeNames[op.Name] = true
	}
	carrierNames := map[string]bool{}
	for _, c := range desc.Carriers {
		carrierNames[c.Name] = true
	}

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), ".."))
	scanDirs := []string{
		filepath.Join(root, "emit"),
		filepath.Join(root, "assembly"),
	}
	scanFiles := []string{filepath.Join(root, "sema", "carrier.go")}
	for _, dir := range scanDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := e.Name()
			if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				scanFiles = append(scanFiles, filepath.Join(dir, name))
			}
		}
	}

	lit := func(expr ast.Expr) (string, bool) {
		b, ok := expr.(*ast.BasicLit)
		if !ok || b.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(b.Value)
		return s, err == nil
	}
	var problems []string
	for _, path := range scanFiles {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(root, path)
		ast.Inspect(f, func(n ast.Node) bool {
			call, isCall := n.(*ast.CallExpr)
			if !isCall {
				return true
			}
			fun := ""
			if id, ok := call.Fun.(*ast.Ident); ok {
				fun = id.Name
			} else if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				fun = sel.Sel.Name
			}
			strArg := func(i int) (string, bool) {
				if i < 0 || i >= len(call.Args) {
					return "", false
				}
				return lit(call.Args[i])
			}
			checkSchema := func(s string) {
				if !schemaNames[s] {
					problems = append(problems, rel+": unknown schema "+strconv.Quote(s))
				}
			}
			checkField := func(s, fld string) {
				checkSchema(s)
				if !fieldNames[s][fld] {
					problems = append(problems, rel+": unknown field "+s+"."+fld)
				}
			}
			switch fun {
			case "setField": // setField(m, l, schema, field, v)
				if s, ok1 := strArg(2); ok1 {
					if fld, ok2 := strArg(3); ok2 {
						checkField(s, fld)
					}
				}
			case "fieldNoOf": // fieldNoOf(l, schema, field)
				if s, ok1 := strArg(1); ok1 {
					if fld, ok2 := strArg(2); ok2 {
						checkField(s, fld)
					}
				}
			case "set": // e.set(m, schema, field, v)
				if s, ok1 := strArg(1); ok1 {
					if fld, ok2 := strArg(2); ok2 {
						checkField(s, fld)
					}
				}
			case "no": // e.no(schema, field)
				if s, ok1 := strArg(0); ok1 {
					if fld, ok2 := strArg(1); ok2 {
						checkField(s, fld)
					}
				}
			case "schemaOf", "schemaID", "SchemaByName":
				if s, ok := strArg(0); ok {
					if fun == "schemaOf" && len(call.Args) > 1 {
						if s2, ok2 := strArg(1); ok2 {
							s = s2
						}
					}
					checkSchema(s)
				}
			case "OpcodeByName":
				if s, ok := strArg(0); ok && !opcodeNames[s] {
					problems = append(problems, rel+": unknown opcode "+strconv.Quote(s))
				}
			case "CarrierByName":
				if s, ok := strArg(0); ok && !carrierNames[s] {
					problems = append(problems, rel+": unknown carrier "+strconv.Quote(s))
				}
			}
			return true
		})
		// Bare opcode literals outside calls (required-opcode lists,
		// OperatorResult construction) must also exist in the descriptor.
		ast.Inspect(f, func(n ast.Node) bool {
			b, isLit := n.(*ast.BasicLit)
			if !isLit || b.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(b.Value)
			if err != nil {
				return true
			}
			if len(s) > 2 && s[0] == 'O' && s[1] == 'p' && s[2] >= 'A' && s[2] <= 'Z' && !strings.Contains(s, " ") && !opcodeNames[s] {
				problems = append(problems, rel+": opcode literal "+strconv.Quote(s)+" not in descriptor")
			}
			return true
		})
	}
	if len(problems) != 0 {
		t.Fatalf("descriptor inventory drift (%d): %s", len(problems), strings.Join(problems, "; "))
	}
}
