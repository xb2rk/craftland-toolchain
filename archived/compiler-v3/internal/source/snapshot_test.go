package source

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

type countingFS struct {
	fsys  fs.FS
	count map[string]int
}

func (c *countingFS) Open(name string) (fs.File, error) {
	c.count[name]++
	return c.fsys.Open(name)
}

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"a.fcg", "a.fcg"},
		{`dir\file.fcg`, "dir/file.fcg"},
		{"./a/../b.fcg", "b.fcg"},
		{"", ""},
		{".", ""},
		{"/abs.fcg", "abs.fcg"},
		{"a//b.fcg", "a/b.fcg"},
		{"a/b/../../c.fcg", "c.fcg"},
		{"../x.fcg", "x.fcg"},
		{`a\b\c.fcg`, "a/b/c.fcg"},
	}
	for _, tt := range tests {
		if got := NormalizePath(tt.in); got != tt.want {
			t.Fatalf("NormalizePath(%q)=%q want %q", tt.in, got, tt.want)
		}
	}
}

func TestReadSnapshot_SingleReadDeterministic(t *testing.T) {
	base := fstest.MapFS{
		"b.fcg": &fstest.MapFile{Data: []byte("B")},
		"a.fcg": &fstest.MapFile{Data: []byte("A")},
	}
	cfs := &countingFS{fsys: base, count: map[string]int{}}
	s1, err := ReadSnapshot(cfs, []string{"b.fcg", "a.fcg"})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	s2, err := ReadSnapshot(&countingFS{fsys: base, count: map[string]int{}}, []string{"a.fcg", "b.fcg"})
	if err != nil {
		t.Fatalf("read2: %v", err)
	}
	if cfs.count["a.fcg"] != 1 || cfs.count["b.fcg"] != 1 {
		t.Fatalf("read counts: %#v", cfs.count)
	}
	if s1.Len() != 2 || s1.Files()[0].Path != "a.fcg" || s1.Files()[1].Path != "b.fcg" {
		t.Fatalf("unexpected order: %#v", s1.Files())
	}
	if s1.Digest() != s2.Digest() {
		t.Fatalf("digest must be deterministic regardless of input order")
	}
	f, ok := s1.ByPath(`a.fcg`)
	if !ok || string(f.Bytes) != "A" {
		t.Fatalf("ByPath: %+v %v", f, ok)
	}
	if _, ok := s1.ByPath("missing.fcg"); ok {
		t.Fatalf("missing path should not be found")
	}
}

func TestSnapshot_ImmutableAgainstCallerMutation(t *testing.T) {
	base := fstest.MapFS{"a.fcg": &fstest.MapFile{Data: []byte("AAA")}}
	s, err := ReadSnapshot(base, []string{"a.fcg"})
	if err != nil {
		t.Fatal(err)
	}
	// Mutating a slice returned by Files() must not reach the snapshot.
	files := s.Files()
	files[0].Bytes[0] = 'X'
	if got := string(s.Files()[0].Bytes); got != "AAA" {
		t.Fatalf("Files() shares Bytes with snapshot: got %q", got)
	}
	// Same for File()/ByPath().
	f, ok := s.File(files[0].ID)
	if !ok {
		t.Fatal("File miss")
	}
	f.Bytes[0] = 'Y'
	if got, _ := s.ByPath("a.fcg"); string(got.Bytes) != "AAA" {
		t.Fatalf("File()/ByPath() shares Bytes with snapshot: got %q", got.Bytes)
	}
}

func TestReadSnapshot_RejectsDuplicateNormalizedPath(t *testing.T) {
	base := fstest.MapFS{"a.fcg": &fstest.MapFile{Data: []byte("A")}}
	_, err := ReadSnapshot(&countingFS{fsys: base, count: map[string]int{}}, []string{"a.fcg", `./a.fcg`})
	if err == nil {
		t.Fatalf("expected duplicate path error")
	}
}
