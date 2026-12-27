package dialect

import (
	"sort"
	"strings"
	"testing"
)

// The constant set must exactly cover the descriptor's opcode names:
// a new pinned opcode without a Go constant (or a stale constant)
// fails here instead of drifting silently.
func TestOpcodeConstantsMatchDescriptor(t *testing.T) {
	desc, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, n := range AllOpcodeNames() {
		// Most pinned names carry the Op prefix; the descriptor also
		// pins legacy spellings (ScalarInt, InvokeFunctionValue...).
		// The lock is set equality, not spelling shape.
		if string(n) == "" || strings.Contains(string(n), " ") {
			t.Fatalf("opcode constant %q is empty or spaced", n)
		}
		want = append(want, string(n))
	}
	var got []string
	for _, op := range desc.Opcodes {
		got = append(got, op.Name)
	}
	sort.Strings(want)
	sort.Strings(got)
	if len(want) != len(got) {
		t.Fatalf("opcode constants (%d) != descriptor opcodes (%d): constants=%v descriptor=%v", len(want), len(got), want, got)
	}
	for i := range want {
		if want[i] != got[i] {
			t.Fatalf("opcode mismatch at %d: constants=%v descriptor=%v", i, want, got)
		}
	}
	for _, op := range desc.Opcodes {
		if op.Name == string(IntrinsicConnect) {
			t.Fatal("IntrinsicConnect unexpectedly pinned as descriptor opcode")
		}
	}
}
