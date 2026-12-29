package session_test

import (
	"bytes"
	"testing"

	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
)

// TestCompileL2CacheStates pins the 9.1c contract on the
// hermetic fixture: cold compile stores per-graph IR entries;
// a manifest-flag change (L3 miss) still hits both L2 entries;
// a body-only edit to Main.fcg keeps the Types.fcg entry
// hitting; a signature edit in Types.fcc busts every entry
// (global declaration digest) while staying correct.
func TestCompileL2CacheStates(t *testing.T) {
	store, err := blobstore.Open(blobstore.DefaultPolicy(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	reqFor := func(files []source.File, manifest bool) session.Request {
		return session.Request{
			Generation: fakeGeneration(), Files: files,
			Mode: session.ModeFull, Manifest: manifest, Cache: store,
		}
	}
	counts := func() (hits, misses, stores int64) {
		return store.Counters()
	}
	compile := func(files []source.File, manifest bool) session.Result {
		res := session.Compile(reqFor(files, manifest))
		if res.Diags.HasErrors() {
			t.Fatalf("compile diags: %v", res.Diags.Items())
		}
		return res
	}
	files := projectFiles()

	res1 := compile(files, true)
	h1, m1, s1 := counts()
	if h1 != 0 || m1 != 3 || s1 != 3 {
		t.Fatalf("cold counters hits=%d misses=%d stores=%d, want 0/3/3 (L3+L2x2)", h1, m1, s1)
	}

	// Manifest flag busts only L3; both L2 entries hit.
	res2 := compile(files, false)
	h2, _, _ := counts()
	if h2-h1 != 2 {
		t.Fatalf("L2 hits on manifest-flag change = %d, want 2", h2-h1)
	}
	for name, data := range res1.Bundle.Files {
		if other, ok := res2.Bundle.Files[name]; ok && !bytes.Equal(data, other) {
			t.Errorf("file %s differs between cold and L2-hit compiles", name)
		}
	}

	// Body-only edit to Main.fcg: Types entry still hits.
	mutated := projectFiles()
	mutated[1].Bytes = append(append([]byte(nil), mutated[1].Bytes...), '\n')
	res3 := compile(mutated, true)
	h3, _, _ := counts()
	if h3-h2 != 1 {
		t.Fatalf("body-edit L2 hits delta = %d, want 1 (Types.fcg only)", h3-h2)
	}
	_ = res3

	// Signature edit in Types.fcc (field type change) busts
	// the global declaration digest: no L2 hits anywhere.
	sigEdit := projectFiles()
	sigEdit[0].Bytes = bytes.Replace(sigEdit[0].Bytes, []byte("Title string"), []byte("Title int"), 1)
	res4 := compile(sigEdit, true)
	h4, _, _ := counts()
	if h4-h3 != 0 {
		t.Fatalf("signature-edit L2 hits delta = %d, want 0", h4-h3)
	}
	_ = res4
}
