package studiowrap

import (
	"testing"

	"craftland/compiler/contract"
)

func TestIdentityDiff(t *testing.T) {
	root := t.TempDir()
	base := contract.BundleIdentity{Key: "k1", SourcesDigest: "s1", EditorGenDigest: "e1", EditorStable: "st1", EditorVolatile: "v1", CompilerHash: "c1", LibrariesHash: "l1", ProfileHash: "p1"}
	got := identityDiff(root, base)
	if len(got) != 1 || got[0] != "first_seen" {
		t.Fatalf("first diff = %v", got)
	}
	same := base
	same.Key = "k1"
	got = identityDiff(root, same)
	if len(got) != 0 {
		t.Fatalf("same diff = %v", got)
	}
	changed := base
	changed.Key = "k2"
	changed.EditorGenDigest = "e2"
	changed.EditorVolatile = "v2"
	got = identityDiff(root, changed)
	want := map[string]bool{"editorGen": true, "editorVolatile": true}
	if len(got) != len(want) {
		t.Fatalf("changed diff = %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Fatalf("unexpected diff field %q in %v", g, got)
		}
	}
}
