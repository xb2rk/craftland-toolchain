package sema

import (
	"strings"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/source"
)

// sema-platform tests. Semantics: bind/graph.go
// checkPlatform + syntax declarationPlatform:
// gate applies at call, listener, builtin property, and
// replication points; codes are context-named and shared.

func TestPlatformFromDecorators(t *testing.T) {
	custom := func(name string) ast.Decorator {
		return ast.Decorator{Kind: ast.DecoratorCustom, Name: name}
	}
	cases := []struct {
		desc string
		decs []ast.Decorator
		want Platform
	}{
		{"none", nil, PlatformAny},
		{"client", []ast.Decorator{custom("platform_client")}, PlatformClient},
		{"server", []ast.Decorator{custom("platform_server")}, PlatformServer},
		{"both cancel", []ast.Decorator{custom("platform_client"), custom("platform_server")}, PlatformAny},
		{"other decorators ignored", []ast.Decorator{custom("readonly"), custom("platform_client")}, PlatformClient},
	}
	for _, tc := range cases {
		if got := PlatformFromDecorators(tc.decs); got != tc.want {
			t.Errorf("%s: PlatformFromDecorators = %v, want %v", tc.desc, got, tc.want)
		}
	}
	if PlatformServer.String() != "server" || PlatformClient.String() != "client" ||
		PlatformAny.String() != "" || Platform(99).String() != "" {
		t.Errorf("platform spellings drifted")
	}
}

// TestGraphPlatformDefaults pins stock graph-context
// semantics (probe 2026-12-30): an undecorated graph runs in
// the server context, and a graph carrying both platform
// decorators gets the distinct both context (it cannot call
// client, server, or even both-decorated graphs).
func TestGraphPlatformDefaults(t *testing.T) {
	custom := func(name string) ast.Decorator {
		return ast.Decorator{Kind: ast.DecoratorCustom, Name: name}
	}
	cases := []struct {
		desc string
		decs []ast.Decorator
		want Platform
	}{
		{"none defaults server", nil, PlatformServer},
		{"server", []ast.Decorator{custom("platform_server")}, PlatformServer},
		{"client", []ast.Decorator{custom("platform_client")}, PlatformClient},
		{"both", []ast.Decorator{custom("platform_server"), custom("platform_client")}, PlatformBoth},
	}
	for _, tc := range cases {
		if got := GraphPlatform(tc.decs); got != tc.want {
			t.Errorf("%s: GraphPlatform = %v, want %v", tc.desc, got, tc.want)
		}
	}
	if PlatformBoth.String() != "both" {
		t.Errorf("PlatformBoth spelling = %q, want both", PlatformBoth.String())
	}
	bothGate := PlatformGate{Context: PlatformBoth, Enforce: true}
	for _, target := range []Platform{PlatformClient, PlatformServer, PlatformBoth} {
		if v := bothGate.Check(target, PointCall, "Foo"); v == nil {
			t.Errorf("both context x %v must reject", target)
		}
	}
	for _, ctx := range []Platform{PlatformClient, PlatformServer} {
		g := PlatformGate{Context: ctx, Enforce: true}
		if v := g.Check(PlatformBoth, PointCall, "Foo"); v == nil {
			t.Errorf("%v context x both target must reject", ctx)
		}
	}
}

// TestCheckerGraphPlatformContext pins stock graph-to-graph
// platform enforcement end to end (probe 2026-12-30): the
// enclosing graph's context is its decorator platform with
// the server default, and a qualified graph func carries
// its containing graph's platform when undecorated.
func TestCheckerGraphPlatformContext(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	libs := []*ast.File{
		parse(1, "Assets/ClientLib.fcg", `
[platform_client]
static graph ClientLib {
  func Hello() int { return 1 }
}
`),
		parse(2, "Assets/ServerLib.fcg", `
[platform_server]
static graph ServerLib {
  func Hello() int { return 2 }
}
`),
		parse(3, "Assets/PlainLib.fcg", `
static graph PlainLib {
  func Hello() int { return 3 }
}
`),
		parse(4, "Assets/BothLib.fcg", `
[platform_server]
[platform_client]
static graph BothLib {
  func Hello() int { return 4 }
}
`),
	}
	cases := []struct {
		name       string
		decorators string
		alias      string
		wantReject bool
	}{
		{"undecorated-to-client", "", "ClientLib", true},
		{"undecorated-to-server", "", "ServerLib", false},
		{"undecorated-to-plain", "", "PlainLib", false},
		{"server-to-client", "[platform_server]\n", "ClientLib", true},
		{"client-to-plain", "[platform_client]\n", "PlainLib", true},
		{"client-to-client", "[platform_client]\n", "ClientLib", false},
		{"client-to-both", "[platform_client]\n", "BothLib", true},
		{"both-to-client", "[platform_server]\n[platform_client]\n", "ClientLib", true},
		{"both-to-server", "[platform_server]\n[platform_client]\n", "ServerLib", true},
		{"both-to-both", "[platform_server]\n[platform_client]\n", "BothLib", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			main := parse(10, "Assets/Main.fcg", `
import "./`+tc.alias+`.fcg" as Lib

`+tc.decorators+`graph Main {
  func F() int { return Lib.Hello() }
}
`)
			files := append([]*ast.File{main}, libs...)
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{Enforce: true})
			rejected := false
			for _, d := range res.Diags.Items() {
				// Opposite-platform graph imports reject
				// at the import (ClientAndServerScriptRef,
				// stock cs2 shape); other shapes reject at
				// the call via the platform gate.
				if d.Rule == RuleSemaPlatform || d.Kind == DiagKindClientServerRef {
					rejected = true
				}
			}
			if tc.wantReject && !rejected {
				t.Errorf("diags = %v, want platform rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
	}
}

func TestPlatformGateMatrix(t *testing.T) {
	points := []PlatformPoint{
		PointCall, PointListener, PointPropertyRead,
	}
	for _, point := range points {
		serverGate := PlatformGate{Context: PlatformServer, Enforce: true}
		v := serverGate.Check(PlatformClient, point, "Foo")
		if v == nil || v.Code != "Error_CallNonServerMetaWithServer" ||
			v.Point != point || v.Name != "Foo" {
			t.Errorf("server x client point %v: %+v", point, v)
		}
		clientGate := PlatformGate{Context: PlatformClient, Enforce: true}
		v = clientGate.Check(PlatformServer, point, "Foo")
		if v == nil || v.Code != "Error_CallNonClientMetaWithClient" {
			t.Errorf("client x server point %v: %+v", point, v)
		}
		// Same platform, any-target, any-context, and disabled
		// enforcement all pass at every point.
		if serverGate.Check(PlatformServer, point, "Foo") != nil {
			t.Errorf("server x server point %v must pass", point)
		}
		if serverGate.Check(PlatformAny, point, "Foo") != nil {
			t.Errorf("server x any point %v must pass", point)
		}
		anyGate := PlatformGate{Context: PlatformAny, Enforce: true}
		if anyGate.Check(PlatformClient, point, "Foo") != nil {
			t.Errorf("any x client point %v must pass", point)
		}
		offGate := PlatformGate{Context: PlatformServer, Enforce: false}
		if offGate.Check(PlatformClient, point, "Foo") != nil {
			t.Errorf("unenforced point %v must pass", point)
		}
		if !serverGate.OK(PlatformServer, point, "Foo") {
			t.Errorf("OK() mismatch at point %v", point)
		}
	}
	if PointCall.String() != "call" || PointListener.String() != "listener" ||
		PointPropertyRead.String() != "property_read" ||
		PlatformPoint("replication").String() != "unknown" ||
		PlatformPoint("bogus").String() != "unknown" {
		t.Errorf("point spellings drifted")
	}
}

// TestCheckerPropertyPlatformFieldLevel pins stock
// probes: a [platform_client] FIELD rejects from a server
// graph (Error_CallNonServerMetaWithServer), while a
// [platform_client] COMPONENT decorator alone does not
// restrict its plain fields (probe accepted). Property
// platform comes from the field declaration (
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
	reg := Build(files, nil, nil, nil)
	gate := PlatformGate{Context: PlatformServer, Enforce: true}
	res := CheckProgram(reg, files, gate)
	wantLine := strings.Count(src[:strings.Index(src, "a<CompA>.Hp")], "\n") + 1
	var platformDiags []contract.Diagnostic
	for _, d := range res.Diags.Items() {
		if d.Rule == RuleSemaPlatform {
			platformDiags = append(platformDiags, d)
		}
	}
	if len(platformDiags) != 1 || !strings.Contains(platformDiags[0].Message, "Cannot access a client-only API") ||
		platformDiags[0].Span.StartLine != wantLine {
		t.Fatalf("platform diags = %v, want exactly the client-field rejection at line %d; all=%v", platformDiags, wantLine, res.Diags.Items())
	}
}

// TestCheckerEntityGraphTypeRejected pins stock type
// resolution (probe 2026-12-30): entity<Graph> is NOT a
// usable type (param/local positions reject with
// TypeUndefined) even though postfix selectors
// `e<Graph>.Member` on a bare entity receiver are valid.
func TestCheckerEntityGraphTypeRejected(t *testing.T) {
	parse := func(id int, path, src string) *ast.File {
		bag := &contract.Bag{}
		f := parser.ParseFile(source.File{ID: contract.FileID(id), Path: path, Bytes: []byte(src)}, bag)
		if f == nil || bag.HasErrors() {
			t.Fatalf("parse %s: %v", path, bag.Items())
		}
		return f
	}
	lib := parse(1, "Assets/Lib.fcg", `
static graph Lib {
  S string = "a"
}
`)
	cases := []struct {
		name       string
		body       string
		wantReject bool
	}{
		{"param-entity-graph", `
  func Read(g entity<Lib>) string { return "x" }
`, true},
		{"local-entity-graph", `
  func Read() string {
    var g entity<Lib>
    return "x"
  }
`, true},
		{"postfix-bare-entity", `
  func Read(e entity) string { return e<Lib>.S }
`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			main := parse(2, "Assets/Main.fcg", `
import "./Lib.fcg" as Lib

[platform_server]
graph Main {
`+tc.body+`
}
`)
			files := []*ast.File{main, lib}
			reg := Build(files, nil, nil, nil)
			res := CheckProgram(reg, files, PlatformGate{})
			if tc.wantReject && !res.Diags.HasErrors() {
				t.Errorf("diags = %v, want type rejection", res.Diags.Items())
			}
			if !tc.wantReject && res.Diags.HasErrors() {
				t.Errorf("diags = %v, want clean", res.Diags.Items())
			}
		})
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
	reg := Build(files, nil, nil, nil)
	ents := reg.Entries(KindFunc, "ClientOnly")
	if len(ents) != 1 {
		t.Fatalf("ClientOnly entries = %d", len(ents))
	}
	cand, ok := reg.candidateFromDecl(ents[0].Symbol.ID)
	if !ok || cand.Platform != PlatformClient {
		t.Fatalf("platform candidate = %+v/%v", cand.Platform, ok)
	}
	ents = reg.Entries(KindFunc, "Anywhere")
	cand, ok = reg.candidateFromDecl(ents[0].Symbol.ID)
	if !ok || cand.Platform != PlatformAny {
		t.Fatalf("anywhere candidate platform = %+v/%v", cand.Platform, ok)
	}
}
