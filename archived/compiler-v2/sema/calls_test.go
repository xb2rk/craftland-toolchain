package sema_test

import (
	"testing"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
)

func bindCallSources(t *testing.T, inputs []sema.Input) []contract.Diagnostic {
	t.Helper()
	ix, err := sema.BuildRegistry(nil, nil, nil, nil, inputs, nil)
	if err != nil {
		t.Fatal(err)
	}
	parsed := make([]*ast.File, len(inputs))
	for i, in := range inputs {
		pf, diags := parser.Parse(in.Bytes, contract.FileID(i+1))
		if len(diags) != 0 {
			t.Fatalf("parse %s: %+v", in.Path, diags)
		}
		parsed[i] = pf
	}
	_, diags := sema.BindProject(ix, nil, inputs, parsed, 0, nil)
	return diags
}

func hasRule(diags []contract.Diagnostic, rule contract.RuleID) bool {
	for _, d := range diags {
		if d.Rule == rule {
			return true
		}
	}
	return false
}

func TestCallPlatformRejected(t *testing.T) {
	inputs := []sema.Input{
		{Path: "Api.fcc", Bytes: []byte("[platform_client]\nfunc ClientOnly()\n")},
		{Path: "Graph.fcg", Bytes: []byte("[platform_server]\nstatic graph G {\n  func Run() { ClientOnly() }\n}\n")},
	}
	diags := bindCallSources(t, inputs)
	if !hasRule(diags, contract.RuleCallNonServerMetaWithServer) {
		t.Fatalf("expected platform reject, got %+v", diags)
	}
}

func TestCallAsyncModes(t *testing.T) {
	header := sema.Input{Path: "Api.fcc", Bytes: []byte("async func Work()\nfunc Sync()\n")}
	okGraph := sema.Input{Path: "Graph.fcg", Bytes: []byte(`
static graph G {
  async func Run() {
    wait Work()
    start Work()
  }
}
`)}
	if diags := bindCallSources(t, []sema.Input{header, okGraph}); len(diags) != 0 {
		t.Fatalf("async wait/start rejected: %+v", diags)
	}
	badCallee := sema.Input{Path: "Graph.fcg", Bytes: []byte(`
static graph G {
  async func Run() {
    wait Sync()
  }
}
`)}
	if diags := bindCallSources(t, []sema.Input{header, badCallee}); !hasRule(diags, contract.RuleAsyncCallFuncWithNotAsync) {
		t.Fatalf("wait on sync func accepted: %+v", diags)
	}
	syncCaller := sema.Input{Path: "Graph.fcg", Bytes: []byte(`
static graph G {
  func Run() {
    wait Work()
  }
}
`)}
	if diags := bindCallSources(t, []sema.Input{header, syncCaller}); !hasRule(diags, contract.RuleFuncDefMissAsync) {
		t.Fatalf("wait in sync func accepted: %+v", diags)
	}
}

func TestCallArgShapes(t *testing.T) {
	header := sema.Input{Path: "Api.fcc", Bytes: []byte(`
func WithDefault(a int, b int = 7)
func TakeOut(out var x int)
func Plain(a int)
`)}
	mk := func(body string) []sema.Input {
		return []sema.Input{header, {Path: "Graph.fcg", Bytes: []byte("static graph G {\n  func Run() {\n    " + body + "\n  }\n}\n")}}
	}
	if diags := bindCallSources(t, mk("WithDefault(1)")); len(diags) != 0 {
		t.Fatalf("default-filled call rejected: %+v", diags)
	}
	if diags := bindCallSources(t, mk("WithDefault()")); !hasRule(diags, contract.RuleArgsCountMissMatch) {
		t.Fatalf("missing required arg accepted: %+v", diags)
	}
	if diags := bindCallSources(t, mk("Plain(1, 2)")); !hasRule(diags, contract.RuleArgsCountMissMatch) {
		t.Fatalf("extra arg accepted: %+v", diags)
	}
	if diags := bindCallSources(t, mk("TakeOut(5)")); !hasRule(diags, contract.RuleParamIsOut) {
		t.Fatalf("value into out param accepted: %+v", diags)
	}
	if diags := bindCallSources(t, mk("Plain(out var y)")); !hasRule(diags, contract.RuleParamIsNotOut) {
		t.Fatalf("out var into value param accepted: %+v", diags)
	}
	if diags := bindCallSources(t, mk("TakeOut(out var z)")); len(diags) != 0 {
		t.Fatalf("out var call rejected: %+v", diags)
	}
}

func TestCallAmbiguousBareImport(t *testing.T) {
	inputs := []sema.Input{
		{Path: "A.fcc", Bytes: []byte("func Dup(a int) int\n")},
		{Path: "B.fcc", Bytes: []byte("func Dup(a int) int\n")},
		{Path: "Graph.fcg", Bytes: []byte(`
import "A.fcc" as A
import "B.fcc" as B
static graph G {
  func Run() int {
    return Dup(1)
  }
}
`)},
	}
	diags := bindCallSources(t, inputs)
	if !hasRule(diags, contract.RuleIdentifierAmbiguous) {
		t.Fatalf("ambiguous bare call accepted: %+v", diags)
	}
}
