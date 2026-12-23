package resolve

import (
	"testing"

	"craftland/compiler2/internal/ast"
	"craftland/compiler2/internal/parser"
)

func mustParse(t *testing.T, path, src string) *ast.File {
	t.Helper()
	f, diags := parser.Parse(path, src)
	if len(diags) != 0 {
		t.Fatalf("parse %s: %v", path, diags)
	}
	return f
}

func TestBuildLookupAndImports(t *testing.T) {
	typesFile := mustParse(t, "Types.fcc", `
enum Mode { Off = 0 On = 1 }
component Widget { Value int }
event Ping(count int)
`)
	peerFile := mustParse(t, "Peer.fcg", `
import "./Types.fcc" as Types
static graph Peer {
  Items int = 0
  func Inc(x int) int { return x + 1 }
}
`)
	mainFile := mustParse(t, "Main.fcg", `
import "./Types.fcc" as Types
import "./Peer.fcg" as Peer
import Res as AssetGraph from "EditorGenLib.fcc"
static graph Main {
  func Run() int { return Peer.Inc(1) }
}
`)
	idx := Build([]*ast.File{mainFile, peerFile, typesFile})

	// Sites in canonical (file-sorted, decl-order) sequence.
	sites := idx.Sites()
	if len(sites) != 5 {
		t.Fatalf("sites = %v, want 5 decls", sites)
	}
	if sites[0] != (Site{File: "Main.fcg", Name: "Main"}) {
		t.Fatalf("first site = %+v, want Main.fcg/Main (sorted files)", sites[0])
	}

	// Same-file lookup finds Main; imported lookup finds Mode via Peer/Main imports.
	if got := idx.Lookup("Main", "Main.fcg"); len(got) != 1 {
		t.Fatalf("same-file lookup = %d decls", len(got))
	}
	if got := idx.Lookup("Mode", "Peer.fcg"); len(got) != 1 || got[0].Kind != ast.DeclEnum {
		t.Fatalf("imported lookup Mode = %+v", got)
	}
	// Not visible from Types.fcc itself (imports are one-way).
	if got := idx.Lookup("Peer", "Types.fcc"); len(got) != 0 {
		t.Fatalf("reverse lookup must be empty, got %d", len(got))
	}

	// Qualified lookup through an alias.
	peer, ok := idx.LookupQualified("Peer", "Peer", "Main.fcg")
	if !ok || peer.Name != "Peer" {
		t.Fatalf("qualified Peer = %+v,%v", peer, ok)
	}
	// Selective import: only Res is exposed as AssetGraph; other
	// EditorGenLib names are not in this index anyway, but the
	// member gate itself must reject non-members.
	if _, ok := idx.LookupQualified("AssetGraph", "EditorGenLib", "Main.fcg"); ok {
		t.Fatal("selective import must reject non-member names")
	}

	// Import resolution: relative joins importer dir (root here),
	// bare targets resolve at root, external stays unresolved.
	if got := idx.ResolveImportPath("Main.fcg", "./Peer.fcg"); got != "Peer.fcg" {
		t.Fatalf("relative resolve = %q", got)
	}
	if got := idx.ResolveImportPath("sub/A.fcg", "./B.fcg"); got != "" {
		t.Fatalf("missing file must resolve empty, got %q", got)
	}
	imps := idx.ImportsOf("Main.fcg")
	if len(imps) != 3 || imps[2].Member != "Res" || imps[2].Resolved != "" {
		t.Fatalf("imports = %+v", imps)
	}
}

func TestResolveImportPathCaseFoldsWindowsStyle(t *testing.T) {
	a := mustParse(t, "Dir/Peer.fcg", "static graph Peer { Count int }")
	b := mustParse(t, "Main.fcg", "import \"./dir/peer.fcg\" as Peer\nstatic graph Main { F int }")
	idx := Build([]*ast.File{a, b})
	if got := idx.ResolveImportPath("Main.fcg", "./dir/peer.fcg"); got != "Dir/Peer.fcg" {
		t.Fatalf("case-folded resolve = %q, want Dir/Peer.fcg", got)
	}
	if d, ok := idx.LookupQualified("Peer", "Peer", "Main.fcg"); !ok || d.Name != "Peer" {
		t.Fatalf("case-folded qualified lookup = %+v,%v", d, ok)
	}
}

func TestInternerStableIDs(t *testing.T) {
	idx := Build([]*ast.File{
		mustParse(t, "A.fcg", "static graph A { X int }"),
		mustParse(t, "B.fcg", "static graph B { Y int }"),
	})
	n := idx.Interner()
	if n.ID("A") != n.ID("A") {
		t.Fatal("interner must be stable per name")
	}
	if n.Name(n.ID("B")) != "B" {
		t.Fatal("interner roundtrip failed")
	}
	if n.Len() < 2 {
		t.Fatalf("interner len = %d", n.Len())
	}
}

func TestDuplicateDeclarationFirstWins(t *testing.T) {
	a := mustParse(t, "A.fcg", "static graph Dup { X int }")
	b := mustParse(t, "A.fcg", "static graph Dup { Y int }")
	idx := Build([]*ast.File{a, b})
	d, ok := idx.Decl(Site{File: "A.fcg", Name: "Dup"})
	if !ok || len(d.Members) != 1 || d.Members[0].Name != "X" {
		t.Fatalf("first declaration must win: %+v,%v", d, ok)
	}
}
