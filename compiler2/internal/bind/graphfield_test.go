package bind_test

import (
	"testing"

	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/ir"
)

const graphFieldPeerSrc = `static graph Peer {
  Items int = 0
  func Increase(x int) int { return x + 1 }
}
`

const graphFieldProbeSrc = `import "./Peer.fcg" as Peer

static graph Probe {
  func Run(target entity) int {
    var a int = Peer.Items
    Peer.Items = a
    var b int = target<Peer>.Items
    target<Peer>.Items = b
    return target<Peer>.Increase(b)
  }
}
`

func TestBindGraphFieldTargets(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{
		"Peer.fcg":  graphFieldPeerSrc,
		"Probe.fcg": graphFieldProbeSrc,
	})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range res.Diagnostics {
		t.Logf("diag %s %s: %s", d.Code, d.File, d.Message)
	}
	var probe *ir.GraphIR
	for _, gf := range res.Graphs {
		if gf.Graph.Name == "Probe" {
			probe = gf.Graph
		}
	}
	if probe == nil || len(probe.Functions) != 1 {
		t.Fatalf("probe = %+v", probe)
	}
	run := probe.Functions[0]
	if len(run.Body) != 5 {
		t.Fatalf("run body = %d stmts, want 5", len(run.Body))
	}
	// Static alias read: GraphField with blob ID + declaration pos.
	read := run.Body[0].Expr
	if read == nil || read.GraphField == nil {
		t.Fatalf("alias read = %+v, want GraphField", read)
	}
	gf := read.GraphField
	if gf.GraphID == "" || gf.FieldPos != "./Assets/Peer.fcg:2:2" {
		t.Fatalf("alias read target = %+v, want Peer blob + ./Assets/Peer.fcg:2:2", gf)
	}
	if gf.Receiver != nil || gf.Self {
		t.Fatalf("alias read receiver/self = %+v", gf)
	}
	if gf.NameSpan.Line != 5 || gf.DotSpan.Line != 5 {
		t.Fatalf("alias read spans = name %+v dot %+v, want line 5", gf.NameSpan, gf.DotSpan)
	}
	// Static alias write: same target, not self.
	write := run.Body[1].Target
	if write == nil || write.GraphField == nil || write.GraphField.Self {
		t.Fatalf("alias write = %+v", write)
	}
	// Instance read: receiver preserved.
	instRead := run.Body[2].Expr
	if instRead == nil || instRead.GraphField == nil || instRead.GraphField.Receiver == nil {
		t.Fatalf("instance read = %+v, want GraphField with receiver", instRead)
	}
	// Instance method call resolves to cross-graph CallFunc with receiver.
	ret := run.Body[4].Expr
	if ret == nil || ret.Call == nil || ret.Call.Kind != ir.CallFunc || ret.Call.DeclPos == "" {
		t.Fatalf("instance call = %+v", ret)
	}
	if ret.Call.GraphID == "" || ret.Call.Receiver == nil {
		t.Fatalf("instance call target = %+v, want GraphID + receiver", ret.Call)
	}
}
