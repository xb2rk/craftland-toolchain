package parser

import (
	"testing"

	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/source"
)

func TestParseFile_MinimalGraph(t *testing.T) {
	src := []byte(`graph Main {
  func Add(a int, b int) int {
    return a + b
  }
}`)
	res := ParseFile(source.File{ID: 1, Path: "main.fcg", Bytes: src})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
	if len(res.File.Decls) != 1 {
		t.Fatalf("decls=%d", len(res.File.Decls))
	}
	g, ok := res.File.Decls[0].(*ast.GraphDecl)
	if !ok || g.Name != "Main" {
		t.Fatalf("graph=%T %+v", res.File.Decls[0], res.File.Decls[0])
	}
	if len(g.Body) != 1 {
		t.Fatalf("body=%d", len(g.Body))
	}
	fn, ok := g.Body[0].(*ast.FuncDecl)
	if !ok || fn.Name != "Add" || len(fn.Params) != 2 {
		t.Fatalf("fn=%T %+v", g.Body[0], g.Body[0])
	}
	ret, ok := fn.Body.Stmts[0].(*ast.ReturnStmt)
	if !ok || ret.Value == nil {
		t.Fatalf("ret=%T %+v", fn.Body.Stmts[0], fn.Body.Stmts[0])
	}
	bin, ok := ret.Value.(*ast.BinaryExpr)
	if !ok || bin.Op != ast.OpAdd {
		t.Fatalf("expr=%T %+v", ret.Value, ret.Value)
	}
}

func TestParseFile_VarAndIf(t *testing.T) {
	src := []byte(`graph Main {
  func F() int {
    var x int = 1
    if x < 2 {
      return x
    }
    return 0
  }
}`)
	res := ParseFile(source.File{ID: 1, Path: "main.fcg", Bytes: src})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
}

func TestParseFile_MemberIndexUnaryWhile(t *testing.T) {
	src := []byte(`graph Main {
  func F() int {
    var i int = 0
    while i < 10 {
      i = i + 1
      if i == 5 {
        break
      }
      continue
    }
    return -i
  }
}`)
	res := ParseFile(source.File{ID: 1, Path: "main.fcg", Bytes: src})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
}

func TestParseFile_CallMemberIndex(t *testing.T) {
	src := []byte(`graph Main {
  func F() {
    foo.bar(1, 2)
    arr[0] = 3
  }
}`)
	res := ParseFile(source.File{ID: 1, Path: "main.fcg", Bytes: src})
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diags: %+v", res.Diagnostics)
	}
}
