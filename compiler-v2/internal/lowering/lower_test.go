package lowering

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/sema"
	"craftland/compiler-v2/internal/source"
	"craftland/compiler-v2/internal/syntax"
)

func loadResolved(t *testing.T, name string) *ir.File {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", name))
	if err != nil {
		t.Fatal(err)
	}
	fs := &source.FileSet{}
	id := fs.Add(name, b)
	f, _ := fs.Get(id)
	file, diags := syntax.Parse(f)
	if diags.HasError() {
		t.Fatalf("parse: %v", diags)
	}
	_, rdiags := sema.Resolve(file)
	if rdiags.HasError() {
		t.Fatalf("resolve: %v", rdiags)
	}
	return file
}

func TestLowerMiniGraphDeterministic(t *testing.T) {
	p1, d1 := Lower(loadResolved(t, "mini_graph.fcg"))
	if d1.HasError() {
		t.Fatalf("lower: %v", d1)
	}
	p2, d2 := Lower(loadResolved(t, "mini_graph.fcg"))
	if d2.HasError() {
		t.Fatalf("lower: %v", d2)
	}

	s1 := dumpProgram(p1)
	s2 := dumpProgram(p2)
	if s1 != s2 {
		t.Fatalf("lower not deterministic:\n%s\n---\n%s", s1, s2)
	}

	if len(p1.Graphs) != 1 {
		t.Fatalf("graphs=%d want 1", len(p1.Graphs))
	}
	g := p1.Graphs[0]
	if g.ID == 0 || g.Name != "Lib" {
		t.Fatalf("graph id=%d name=%q", g.ID, g.Name)
	}
	if len(g.Fields) != 1 || g.Fields[0].Slot == 0 {
		t.Fatalf("fields=%+v", g.Fields)
	}
	if len(g.Funcs) != 2 {
		t.Fatalf("funcs=%d want 2", len(g.Funcs))
	}
}

func dumpProgram(p *ir.Program) string {
	out := ""
	for _, g := range p.Graphs {
		out += fmtGraph(g)
	}
	return out
}

func fmtGraph(g ir.Graph) string {
	s := "graph " + g.Name + " id=" + u32(g.ID) + "\n"
	for _, f := range g.Fields {
		s += "  field " + f.Name + " slot=" + u32(f.Slot) + " type=" + u32(f.Type) + "\n"
	}
	for _, fn := range g.Funcs {
		s += "  func " + fn.Name + " slot=" + u32(fn.Slot) + " ret=" + u32(fn.ReturnType) + "\n"
		for _, p := range fn.Params {
			s += "    param " + p.Name + " slot=" + u32(p.Slot) + " type=" + u32(p.Type) + "\n"
		}
		for _, ins := range fn.Body {
			s += "    instr " + instrName(ins) + "\n"
		}
	}
	return s
}

func instrName(in ir.Instr) string {
	switch in.(type) {
	case *ir.ReturnInstr:
		return "Return"
	case *ir.AssignInstr:
		return "Assign"
	case *ir.ExprInstr:
		return "Expr"
	default:
		return "?"
	}
}

func u32[T ~uint32](v T) string { return fmtUint(uint64(v)) }

func fmtUint(v uint64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
