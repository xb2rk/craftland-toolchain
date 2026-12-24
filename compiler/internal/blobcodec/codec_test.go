package blobcodec_test

import (
	"errors"
	"os"
	"reflect"
	"testing"

	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/syntax"
)

func TestNodeRoundTrip(t *testing.T) {
	tree := &syntax.Node{Kind: syntax.KindSourceFile, Children: []*syntax.Node{
		{Kind: syntax.KindGeneralIdentifierToken, Children: []*syntax.Node{
			{Kind: syntax.KindNone, Tok: "Widget", TokType: syntax.TokIdentifier, Channel: 0, Line: 3, Col: 5},
			{Kind: syntax.KindNone, Tok: " ", TokType: syntax.TokKind(61), Channel: 1, Line: 3, Col: 5},
		}},
		{Kind: syntax.KindError, RawRule: "mystery"},
	}}
	var w blobcodec.Writer
	nodes := 0
	if err := w.PutNode(tree, 0, &nodes); err != nil {
		t.Fatal(err)
	}
	r := &blobcodec.Reader{Data: w.Buf}
	got, err := r.ReadNode(0, &nodes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, tree) {
		t.Fatalf("round trip mismatch: got %+v want %+v", got, tree)
	}
	if r.Pos != len(r.Data) {
		t.Fatalf("trailing bytes: pos=%d len=%d", r.Pos, len(r.Data))
	}
}

func TestFileIndexRoundTrip(t *testing.T) {
	typeNode := &syntax.Node{Kind: syntax.KindDomainType, Children: []*syntax.Node{
		{Kind: syntax.KindNone, Tok: "int", TokType: syntax.TokIdentifier},
	}}
	fi := &syntax.FileIndex{
		Path:         "Assets/A.fcg",
		Imports:      []syntax.Import{{Alias: "B", Target: "B.fcg"}},
		RefNames:     []string{"Widget"},
		ParseErrs:    0,
		SourceDigest: "abc",
		Decls: []syntax.Decl{{
			Name: "Widget", Kind: "component", File: "Assets/A.fcg", NominalBase: "object",
			ComponentBases: []string{"entity"},
			Members: []syntax.Member{{
				Name: "Count", Kind: "field", TypeText: "int", TypeNode: typeNode,
				InitText: "3", ReadOnly: true, Platform: "client",
			}},
			Params: []syntax.Param{{Name: "v", Type: "int", TypeNode: typeNode}},
		}},
	}
	var w blobcodec.Writer
	nodes := 0
	if err := w.PutFileIndex(fi, &nodes); err != nil {
		t.Fatal(err)
	}
	r := &blobcodec.Reader{Data: w.Buf}
	got, err := r.ReadFileIndex(&nodes)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, fi) {
		t.Fatalf("round trip mismatch: got %+v want %+v", got, fi)
	}
}

func TestPrimitiveRoundTrip(t *testing.T) {
	var w blobcodec.Writer
	w.PutString("hello")
	w.PutUvarint(300)
	w.PutBool(true)
	w.PutInt64(-42)
	w.PutStringSlice([]string{"a", "b"})
	w.PutStringMap(map[string]uint64{"x": 7})
	r := &blobcodec.Reader{Data: w.Buf}
	if s, err := r.ReadString(); err != nil || s != "hello" {
		t.Fatalf("string = %q %v", s, err)
	}
	if n, err := r.ReadUvarint(); err != nil || n != 300 {
		t.Fatalf("uvarint = %d %v", n, err)
	}
	if b, err := r.ReadBool(); err != nil || !b {
		t.Fatalf("bool = %v %v", b, err)
	}
	if n, err := r.ReadInt64(); err != nil || n != -42 {
		t.Fatalf("int64 = %d %v", n, err)
	}
	if ss, err := r.ReadStringSlice(); err != nil || !reflect.DeepEqual(ss, []string{"a", "b"}) {
		t.Fatalf("slice = %q %v", ss, err)
	}
	if m, err := r.ReadStringMap(); err != nil || !reflect.DeepEqual(m, map[string]uint64{"x": 7}) {
		t.Fatalf("map = %v %v", m, err)
	}
	if r.Pos != len(r.Data) {
		t.Fatalf("trailing bytes: pos=%d len=%d", r.Pos, len(r.Data))
	}
}

func TestDiskCacheGetTooShortKeyIsMissNotPanic(t *testing.T) {
	c := &blobcodec.DiskCache{Root: t.TempDir()}
	for _, key := range []string{"", "a"} {
		if _, err := c.Get(key); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Get(%q) error = %v, want os.ErrNotExist", key, err)
		}
	}
}

func TestCorruptNodeKindRejected(t *testing.T) {
	var w blobcodec.Writer
	w.PutInt(9999)
	r := &blobcodec.Reader{Data: w.Buf}
	nodes := 0
	if _, err := r.ReadNode(0, &nodes); err == nil {
		t.Fatal("out-of-range kind accepted, want decode error")
	}
}
