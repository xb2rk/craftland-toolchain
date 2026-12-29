package sema_test

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
)

// sema-platform red tests. Semantics: V1 bind/graph.go
// checkPlatform + syntax declarationPlatform (audit 15.34):
// gate applies at call, listener, builtin property, and
// replication points; codes are context-named and shared.

func TestPlatformFromDecorators(t *testing.T) {
	custom := func(name string) ast.Decorator {
		return ast.Decorator{Kind: ast.DecoratorCustom, Name: name}
	}
	cases := []struct {
		desc string
		decs []ast.Decorator
		want sema.Platform
	}{
		{"none", nil, sema.PlatformAny},
		{"client", []ast.Decorator{custom("platform_client")}, sema.PlatformClient},
		{"server", []ast.Decorator{custom("platform_server")}, sema.PlatformServer},
		{"both cancel", []ast.Decorator{custom("platform_client"), custom("platform_server")}, sema.PlatformAny},
		{"other decorators ignored", []ast.Decorator{custom("readonly"), custom("platform_client")}, sema.PlatformClient},
	}
	for _, tc := range cases {
		if got := sema.PlatformFromDecorators(tc.decs); got != tc.want {
			t.Errorf("%s: PlatformFromDecorators = %v, want %v", tc.desc, got, tc.want)
		}
	}
	if sema.PlatformServer.String() != "server" || sema.PlatformClient.String() != "client" ||
		sema.PlatformAny.String() != "" || sema.Platform(99).String() != "" {
		t.Errorf("platform spellings drifted")
	}
}

func TestPlatformGateMatrix(t *testing.T) {
	points := []sema.PlatformPoint{
		sema.PointCall, sema.PointListener, sema.PointPropertyRead,
	}
	for _, point := range points {
		serverGate := sema.PlatformGate{Context: sema.PlatformServer, Enforce: true}
		v := serverGate.Check(sema.PlatformClient, point, "Foo")
		if v == nil || v.Code != "Error_CallNonServerMetaWithServer" ||
			v.Point != point || v.Name != "Foo" {
			t.Errorf("server x client point %v: %+v", point, v)
		}
		clientGate := sema.PlatformGate{Context: sema.PlatformClient, Enforce: true}
		v = clientGate.Check(sema.PlatformServer, point, "Foo")
		if v == nil || v.Code != "Error_CallNonClientMetaWithClient" {
			t.Errorf("client x server point %v: %+v", point, v)
		}
		// Same platform, any-target, any-context, and disabled
		// enforcement all pass at every point.
		if serverGate.Check(sema.PlatformServer, point, "Foo") != nil {
			t.Errorf("server x server point %v must pass", point)
		}
		if serverGate.Check(sema.PlatformAny, point, "Foo") != nil {
			t.Errorf("server x any point %v must pass", point)
		}
		anyGate := sema.PlatformGate{Context: sema.PlatformAny, Enforce: true}
		if anyGate.Check(sema.PlatformClient, point, "Foo") != nil {
			t.Errorf("any x client point %v must pass", point)
		}
		offGate := sema.PlatformGate{Context: sema.PlatformServer, Enforce: false}
		if offGate.Check(sema.PlatformClient, point, "Foo") != nil {
			t.Errorf("unenforced point %v must pass", point)
		}
		if !serverGate.OK(sema.PlatformServer, point, "Foo") {
			t.Errorf("OK() mismatch at point %v", point)
		}
	}
	if sema.PointCall.String() != "call" || sema.PointListener.String() != "listener" ||
		sema.PointPropertyRead.String() != "property_read" ||
		sema.PlatformPoint("replication").String() != "unknown" ||
		sema.PlatformPoint("bogus").String() != "unknown" {
		t.Errorf("point spellings drifted")
	}
}

// TestCheckerPropertyPlatformFieldLevel pins Phase 7 stock
// probes: a [platform_client] FIELD rejects from a server
// graph (Error_CallNonServerMetaWithServer), while a
// [platform_client] COMPONENT decorator alone does not
// restrict its plain fields (probe accepted). Property
// platform comes from the field declaration (V1
// syntax/indexbuild declarationPlatform on the field node),
// never the component decorator.
func TestCheckerPropertyPlatformFieldLevel(t *testing.T) {
	hdr := `
component CompA {
  [platform_client]
  Hp int
  Mp int
}
[platform_client]
component CompB {
  Hp int
}
`
	src := `
import "./Comp.fcc" as Comp

static graph G {
  func Run(a entity<CompA>, b entity<CompB>) int {
    var x int = a<CompA>.Hp
    var y int = a<CompA>.Mp
    var z int = b<CompB>.Hp
    return x + y + z
  }
}
`
	bag := &contract.Bag{}
	hf := parser.ParseFile(source.File{ID: 1, Path: "Assets/Comp.fcc", Bytes: []byte(hdr)}, bag)
	gf := parser.ParseFile(source.File{ID: 2, Path: "Assets/G.fcg", Bytes: []byte(src)}, bag)
	if hf == nil || gf == nil || bag.HasErrors() {
		t.Fatalf("parse: %v", bag.Items())
	}
	files := []*ast.File{hf, gf}
	reg := sema.Build(files, nil, nil, nil)
	gate := sema.PlatformGate{Context: sema.PlatformServer, Enforce: true}
	res := sema.CheckProgram(reg, files, gate)
	wantLine := strings.Count(src[:strings.Index(src, "a<CompA>.Hp")], "\n") + 1
	var platformDiags []contract.Diagnostic
	for _, d := range res.Diags.Items() {
		if d.Rule == sema.RuleSemaPlatform {
			platformDiags = append(platformDiags, d)
		}
	}
	if len(platformDiags) != 1 || !strings.Contains(platformDiags[0].Message, "Error_CallNonServerMetaWithServer") ||
		platformDiags[0].Span.StartLine != wantLine {
		t.Fatalf("platform diags = %v, want exactly the client-field rejection at line %d; all=%v", platformDiags, wantLine, res.Diags.Items())
	}
}

func TestCandidatePlatformFromDecl(t *testing.T) {
	files := []*ast.File{
		{Path: "project/P.fcc", HeaderDecls: []ast.Decl{
			&ast.FuncHeaderDecl{
				Name: "ClientOnly",
				Decorators: []ast.Decorator{
					{Kind: ast.DecoratorCustom, Name: "platform_client"},
				},
				Sig: ast.Signature{Result: ptr(namedType("int"))},
			},
			&ast.FuncHeaderDecl{
				Name: "Anywhere",
				Sig:  ast.Signature{Result: ptr(namedType("int"))},
			},
		}},
	}
	reg := sema.Build(files, nil, nil, nil)
	ents := reg.Entries(sema.KindFunc, "ClientOnly")
	if len(ents) != 1 {
		t.Fatalf("ClientOnly entries = %d", len(ents))
	}
	cand, ok := reg.CandidateFromDecl(ents[0].Symbol.ID)
	if !ok || cand.Platform != sema.PlatformClient {
		t.Fatalf("platform candidate = %+v/%v", cand.Platform, ok)
	}
	ents = reg.Entries(sema.KindFunc, "Anywhere")
	cand, ok = reg.CandidateFromDecl(ents[0].Symbol.ID)
	if !ok || cand.Platform != sema.PlatformAny {
		t.Fatalf("anywhere candidate platform = %+v/%v", cand.Platform, ok)
	}
}
