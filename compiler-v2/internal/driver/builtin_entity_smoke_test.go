package driver

import (
	"testing"
	"craftland/compiler-v2/internal/compwire"
)

func TestSmoke_BuiltinEntities(t *testing.T) {
	src := []byte(`static graph G {
  func F() {
    var a object = thisEntity
    var b object = globalEntity
  }
}`)
	s := New(Options{Schema: compwire.StockOB56Schema()})
	s.AddSource("G.fcg", src)
	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
	}
}
