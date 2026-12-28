package sema_test

import (
	"testing"

	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/sema"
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
		sema.PointCall, sema.PointListener,
		sema.PointPropertyRead, sema.PointReplication,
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
		sema.PointReplication.String() != "replication" ||
		sema.PlatformPoint("bogus").String() != "unknown" {
		t.Errorf("point spellings drifted")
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
	reg := sema.Build(files, nil, nil)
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
