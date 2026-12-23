package compwire

import (
	"testing"
)

// TestWireSchemaSelection pins the descriptor-driven schema switch:
// unknown IDs fail closed, registered schemas become active for
// decode/encode, and the OB56 default round-trips through its ID.
func TestWireSchemaSelection(t *testing.T) {
	if err := UseWireSchema("no-such-schema"); err == nil {
		t.Fatal("unknown wire schema must fail closed")
	}
	custom := map[string]map[int]FSpec{
		"Graph": {1: {"ID", KStr, ""}},
	}
	RegisterWireSchema("test-schema-x", custom)
	if err := UseWireSchema("test-schema-x"); err != nil {
		t.Fatal(err)
	}
	if ActiveWireSchema() != "test-schema-x" {
		t.Fatalf("active = %q", ActiveWireSchema())
	}
	m := &Msg{V: map[int][]any{1: {"hello"}}}
	data := EncodeMsg(m, "Graph")
	got := DecodeMsg(data, "Graph")
	if v := MsgStr(got, 1); v != "hello" {
		t.Fatalf("custom schema roundtrip = %q", v)
	}
	// Restore OB56 default for other tests in this package.
	RegisterWireSchema("ob56-wire-1", Schemas)
	if err := UseWireSchema("ob56-wire-1"); err != nil {
		t.Fatal(err)
	}
}
