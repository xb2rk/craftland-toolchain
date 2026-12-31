package backend

import (
	"testing"

	"craftland/compiler/internal/bind"
)

func TestBindingKeyFuncDerivedFormatStable(t *testing.T) {
	class := "runtime:func:{\"Async\":false,\"Params\":[\"int\"],\"Result\":\"int\"}"
	k := FuncDerivedBindingKey(class)
	wantName := "struct:" + class
	if k.Space != bind.TypeSpace || k.Kind != "func" || k.Name != wantName {
		t.Fatalf("unexpected key: %+v", k)
	}
	if got := FuncDerivedAllocatorKey(class); got != class {
		t.Fatalf("allocator key drift: %q", got)
	}
	if got := FuncDerivedBindingName(class); got != wantName {
		t.Fatalf("binding name drift: %q", got)
	}
	if got := k.String(); got != string(bind.TypeSpace)+"\x00func\x00"+wantName {
		t.Fatalf("unexpected string key: %q", got)
	}
}

func TestBindingKeyEntityAndFuncDeclFormatStable(t *testing.T) {
	e := EntityRuntimeBindingKey("A/Player.fcg", "Player")
	if e.Name != "struct:runtime:entity:A/Player.fcg#Player" {
		t.Fatalf("entity key: %+v", e)
	}
	f := FuncDeclBindingKey("A/Types.fcg", "MyFunc")
	if f.Name != "struct:runtime:func-declaration:A/Types.fcg:MyFunc" {
		t.Fatalf("func decl key: %+v", f)
	}
}
