package bind_test

import (
	"testing"

	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/ir"
)

const positionsSrc = `static graph G {
  Count int = 0
  func Helper(v int) int { return v }
  func Run() int {
    var x int = Helper(Count)
    return x
  }
}`

func findFunc(g *ir.GraphIR, name string) *ir.FuncIR {
	for _, f := range g.Functions {
		if f.Name == name {
			return f
		}
	}
	return nil
}

func TestBindPropagatesDeclarationPositions(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{"G.fcg": positionsSrc})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("bind diagnostics: %v", res.Diagnostics)
	}
	if len(res.Graphs) != 1 {
		t.Fatalf("graphs = %d, want 1", len(res.Graphs))
	}
	g := res.Graphs[0].Graph

	helper := findFunc(g, "Helper")
	if helper == nil {
		t.Fatal("Helper func missing")
	}
	if helper.Span.Line != 3 {
		t.Fatalf("Helper span line = %d, want 3", helper.Span.Line)
	}
	// ParamIR carries the parameter name token span (line 3, "v").
	if len(helper.Params) != 1 || helper.Params[0].Span.Line != 3 ||
		helper.Params[0].Span.Col != 15 {
		t.Fatalf("Helper param span = %+v, want line 3 col 15", helper.Params)
	}
	// Return operand reads param v: DeclSpan points at the param decl.
	ret := helper.Body[0].Expr
	if ret == nil || ret.DeclSpan.Line != 3 || ret.DeclSpan.Col != 15 {
		t.Fatalf("return operand decl span = %+v", ret)
	}

	run := findFunc(g, "Run")
	if run == nil || len(run.Body) != 2 {
		t.Fatalf("Run body = %+v", run)
	}
	local := run.Body[0]
	if local.Kind != ir.StmtLocal || local.Span.Line != 5 || local.Span.Col != 9 {
		t.Fatalf("local stmt span = %+v, want line 5 col 9 (name token)", local.Span)
	}
	call := local.Expr
	if call == nil || call.Kind != ir.OpCall || call.Call == nil {
		t.Fatalf("local init = %+v", call)
	}
	// Same-graph call target carries the formatted declaration position
	// (wire columns are 0-based: Helper name token is 1-based col 8).
	if call.Call.DeclPos != "./Assets/G.fcg:3:7" {
		t.Fatalf("call DeclPos = %q, want ./Assets/G.fcg:3:7 (Helper name token)", call.Call.DeclPos)
	}
	// Field read operand (Count argument) points at the field decl (line 2).
	if len(call.Args) != 1 {
		t.Fatalf("call args = %+v", call.Args)
	}
	arg := call.Args[0]
	if arg.Kind != ir.OpName || !arg.IsField {
		t.Fatalf("arg = %+v, want field name operand", arg)
	}
	if arg.DeclSpan.Line != 2 || arg.DeclSpan.Col != 3 {
		t.Fatalf("field decl span = %+v, want line 2 col 3", arg.DeclSpan)
	}
	// Local read (return x) points at the local declaration (line 5, col 9).
	retX := run.Body[1].Expr
	if retX == nil || retX.DeclSpan.Line != 5 || retX.DeclSpan.Col != 9 {
		t.Fatalf("return x decl span = %+v, want line 5 col 9", retX)
	}
}
