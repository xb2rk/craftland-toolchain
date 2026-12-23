package bind_test

import (
	"testing"

	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/ir"
)

const controlBindSrc = `static graph G {
  func Run(items List<int>) int {
    var total int = 0
    for index, item in items {
      total += item
    }
    for i = 1, 10 {
      total += i
    }
    if total > 0 {
      total = 1
    } else {
      total = 2
    }
    return total
  }
  async func Pause(n int) {
    totalHack(n)
  }
  func Call() {
    start Pause(1)
    wait Pause(2)
  }
  func totalHack(n int) {
  }
}`

func TestBindControlPositionsSlotsAndModes(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{"G.fcg": controlBindSrc})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		t.Logf("diag %s %s: %s", d.Code, d.File, d.Message)
	}
	if len(res.Graphs) != 1 {
		t.Fatalf("graphs = %d, want 1", len(res.Graphs))
	}
	g := res.Graphs[0].Graph
	run := findFunc(g, "Run")
	if run == nil || len(run.Body) != 5 {
		t.Fatalf("Run body = %+v", run)
	}
	// total is slot 1 (param items is slot 0).
	foreach := run.Body[1]
	if foreach.Kind != ir.StmtFor || len(foreach.Vars) != 2 {
		t.Fatalf("foreach = %+v", foreach)
	}
	if foreach.Vars[0].Name != "index" || foreach.Vars[0].Slot != 2 || foreach.Vars[0].Span.Line != 4 {
		t.Fatalf("index var = %+v, want slot 2 line 4", foreach.Vars[0])
	}
	if foreach.Vars[1].Name != "item" || foreach.Vars[1].Slot != 3 || foreach.Vars[1].Span.Line != 4 {
		t.Fatalf("item var = %+v, want slot 3 line 4", foreach.Vars[1])
	}
	// Range loop reuses slot 2 (sibling scope frees foreach slots).
	rng := run.Body[2]
	if rng.Kind != ir.StmtFor || len(rng.Vars) != 1 {
		t.Fatalf("range = %+v", rng)
	}
	if rng.Vars[0].Name != "i" || rng.Vars[0].Slot != 2 || rng.Vars[0].Span.Line != 7 {
		t.Fatalf("range var = %+v, want slot 2 line 7 (slot reuse)", rng.Vars[0])
	}
	if rng.Step != nil {
		t.Fatalf("range step = %+v, want nil (emit synthesizes)", rng.Step)
	}
	ifSt := run.Body[3]
	if ifSt.Kind != ir.StmtIf {
		t.Fatalf("if stmt = %+v", ifSt)
	}
	if ifSt.ElseSpan.Line != 12 {
		t.Fatalf("else span = %+v, want line 12", ifSt.ElseSpan)
	}

	call := findFunc(g, "Call")
	if call == nil || len(call.Body) != 2 {
		t.Fatalf("Call body = %+v", call)
	}
	if call.Body[0].Kind != ir.StmtStart || call.Body[0].Expr == nil ||
		call.Body[0].Expr.Mode != ir.CallStart {
		t.Fatalf("start stmt = %+v expr=%+v", call.Body[0].Kind, call.Body[0].Expr)
	}
	if call.Body[1].Kind != ir.StmtWait || call.Body[1].Expr == nil ||
		call.Body[1].Expr.Mode != ir.CallWait {
		t.Fatalf("wait stmt = %+v expr=%+v", call.Body[1].Kind, call.Body[1].Expr)
	}
}
