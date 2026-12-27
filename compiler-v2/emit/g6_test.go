package emit_test

import (
	"bytes"
	"testing"

	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
)

// G6.1 shape checks on the encoded wire: operator names come from the
// IR-resolved ABI, range loops use the range opcode, locstrings carry the
// @LOC_STRING_V2 marker field.
func TestEmitG6Shapes(t *testing.T) {
	lk, bi := testSetup(t)
	cases := []struct {
		name string
		src  string
		want []byte
	}{
		{"bitwise", "graph G {\n  func Run(a int, b int) int { return a & b }\n}\n", []byte("Invoke BitwiseCommon")},
		{"range", "graph G {\n  func Run(m Map<string, int>) int {\n    var s int = 0\n    for k, v in m { s = v }\n    return s\n  }\n}\n", []byte("ProcessCtlForLoopRange")},
		{"locstring", "graph G {\n  func Run() string { return LocString{\"KEY\", {}} }\n}\n", []byte("@LOC_STRING_V2")},
		{"ifarms", "graph G {\n  func Run(c bool) int {\n    if c { return 1 } else { return 2 }\n  }\n}\n", []byte("CodeBlock")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(tc.src)
			f, diags := parser.Parse(src, 1)
			if len(diags) != 0 {
				t.Fatalf("parse: %+v", diags)
			}
			bf := bindForTest(t, bi, "G.fcg", src, f)
			prog, diags := lower.Lower(f, bf, "G.fcg", src)
			if len(diags) != 0 {
				t.Fatalf("lower: %+v", diags)
			}
			blob, diags := emit.EmitAll(prog, lk)
			if len(diags) != 0 {
				t.Fatalf("emit: %+v", diags)
			}
			if len(blob) != 1 {
				t.Fatalf("blobs = %d, want 1", len(blob))
			}
			if !bytes.Contains(blob[0], tc.want) {
				t.Fatalf("wire missing %q", tc.want)
			}
		})
	}
}
