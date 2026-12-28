package source_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

func inputFS(t *testing.T) (dir string) {
	t.Helper()
	// Test cwd is this package dir; fixtures live at the module
	// testdata root.
	return filepath.Join("..", "..", "testdata", "core", "source-snapshot", "input")
}

func TestReadSnapshotDeterministicOrderAndDigests(t *testing.T) {
	fsys := os.DirFS(inputFS(t))
	// Deliberately unsorted input: IDs must follow sorted paths.
	snap, err := source.ReadSnapshot(fsys, []string{"Assets/Main.fcg", "Assets/Lib.fcc"})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Len() != 2 {
		t.Fatalf("Len = %d, want 2", snap.Len())
	}
	files := snap.Files()
	if files[0].Path != "Assets/Lib.fcc" || files[0].ID != contract.FileID(1) {
		t.Fatalf("files[0] = %+v, want Assets/Lib.fcc ID 1", files[0])
	}
	if files[1].Path != "Assets/Main.fcg" || files[1].ID != contract.FileID(2) {
		t.Fatalf("files[1] = %+v, want Assets/Main.fcg ID 2", files[1])
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join(inputFS(t), filepath.FromSlash(f.Path)))
		if err != nil {
			t.Fatal(err)
		}
		if f.Digest != contract.SumSHA256(raw) {
			t.Fatalf("%s digest mismatch", f.Path)
		}
		if string(f.Bytes) != string(raw) {
			t.Fatalf("%s bytes mismatch", f.Path)
		}
	}
	// ByPath normalizes separators the same way ReadSnapshot does.
	got, ok := snap.ByPath(`Assets\Main.fcg`)
	if !ok || got.ID != contract.FileID(2) {
		t.Fatalf("ByPath backslash = %v,%v", got, ok)
	}
	if _, ok := snap.ByPath("Assets/Missing.fcg"); ok {
		t.Fatal("missing path must not resolve")
	}
	if _, ok := snap.File(contract.NoFileID); ok {
		t.Fatal("NoFileID must not resolve")
	}
	if _, ok := snap.File(contract.FileID(99)); ok {
		t.Fatal("out-of-range ID must not resolve")
	}
	if snap.Digest().IsZero() {
		t.Fatal("snapshot digest must be non-zero")
	}
	// Deterministic: a second read of the same inputs (even in
	// different argument order) yields the same digest.
	snap2, err := source.ReadSnapshot(fsys, []string{"Assets/Lib.fcc", "Assets/Main.fcg"})
	if err != nil {
		t.Fatal(err)
	}
	if snap2.Digest() != snap.Digest() {
		t.Fatal("snapshot digest must not depend on input argument order")
	}
}

func TestSnapshotImmutability(t *testing.T) {
	snap, err := source.ReadSnapshot(os.DirFS(inputFS(t)), []string{"Assets/Main.fcg"})
	if err != nil {
		t.Fatal(err)
	}
	files := snap.Files()
	files[0].Bytes[0] = 'X'
	files[0].Path = "mutated"
	again := snap.Files()
	if again[0].Path != "Assets/Main.fcg" || again[0].Bytes[0] == 'X' {
		t.Fatalf("snapshot mutated through returned File: %+v", again[0])
	}
	one, _ := snap.File(contract.FileID(1))
	one.Bytes[0] = 'Y'
	two, _ := snap.File(contract.FileID(1))
	if two.Bytes[0] == 'Y' {
		t.Fatal("snapshot mutated through File() result")
	}
}

func TestReadSnapshotFailures(t *testing.T) {
	fsys := os.DirFS(inputFS(t))
	cases := []struct {
		name  string
		paths []string
		want  string
	}{
		{"duplicate exact", []string{"Assets/Main.fcg", "Assets/Main.fcg"}, "duplicate"},
		{"duplicate after normalization", []string{"Assets/Main.fcg", "./Assets/Main.fcg"}, "duplicate"},
		{"duplicate backslash variant", []string{"Assets/Main.fcg", `Assets\Main.fcg`}, "duplicate"},
		{"empty path", []string{""}, "empty"},
		{"missing file", []string{"Assets/Nope.fcg"}, "read"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := source.ReadSnapshot(fsys, tc.paths)
			if err == nil || snap != nil {
				t.Fatalf("got snap=%v err=%v, want fail-loud", snap, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
	if _, err := source.ReadSnapshot(nil, []string{"Assets/Main.fcg"}); err == nil {
		t.Fatal("nil fs must fail")
	}
}

func TestNormalizePath(t *testing.T) {
	cases := map[string]string{
		`a\b.fcg`:         "a/b.fcg",
		"./a/../a/b.fcg":  "a/b.fcg",
		"/a.fcg":          "a.fcg",
		".":               "",
		"a//b":            "a/b",
		"Assets/Main.fcg": "Assets/Main.fcg",
		"../escape.fcg":   "escape.fcg",
	}
	for in, want := range cases {
		if got := source.NormalizePath(in); got != want {
			t.Errorf("NormalizePath(%q) = %q, want %q", in, got, want)
		}
	}
}

// Audit additions (Step 1): nil-snapshot and miss-path behavior.
func TestSnapshotNilAndMiss(t *testing.T) {
	var nilSnap *source.Snapshot
	if nilSnap.Len() != 0 {
		t.Errorf("nil Len = %d, want 0", nilSnap.Len())
	}
	if nilSnap.Digest() != (contract.Digest{}) {
		t.Errorf("nil Digest must be zero")
	}
	if _, ok := nilSnap.ByPath("Assets/Main.fcg"); ok {
		t.Errorf("nil ByPath must miss")
	}
	if _, ok := nilSnap.File(1); ok {
		t.Errorf("nil File must miss")
	}
	if files := nilSnap.Files(); len(files) != 0 {
		t.Errorf("nil Files = %v, want empty", files)
	}

	snap, err := source.ReadSnapshot(fstest.MapFS{
		"Assets/Main.fcg": {Data: []byte("graph A {}")},
	}, []string{"Assets/Main.fcg"})
	if err != nil {
		t.Fatal(err)
	}
	if snap.Len() != 1 || snap.Digest() == (contract.Digest{}) {
		t.Errorf("Len/Digest = %d/%v, want 1/nonzero", snap.Len(), snap.Digest())
	}
	if _, ok := snap.ByPath("Assets/Missing.fcg"); ok {
		t.Errorf("ByPath miss must return false")
	}
	if _, ok := snap.ByPath("Assets\\Main.fcg"); !ok {
		t.Errorf("ByPath must normalize backslashes")
	}
	if _, ok := snap.File(contract.FileID(99)); ok {
		t.Errorf("File(99) out of range must miss")
	}
}
