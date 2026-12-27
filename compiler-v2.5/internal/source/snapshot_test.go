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
}

func TestReadSnapshot_RejectsDuplicateNormalizedPath(t *testing.T) {
	base := fstest.MapFS{"a.fcg": &fstest.MapFile{Data: []byte("A")}}
	_, err := ReadSnapshot(&countingFS{fsys: base, count: map[string]int{}}, []string{"a.fcg", `./a.fcg`})
	if err == nil {
		t.Fatalf("expected duplicate path error")
	}
}
