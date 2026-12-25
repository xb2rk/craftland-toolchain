package driver

import (
	"testing"
	"craftland/compiler-v2/internal/compwire"
)

func TestSmoke_ForCond(t *testing.T) {
	src := []byte(`static graph G {
  func F() {
    var i int = 0
    for (i < 10) {
      i = i + 1
    }
  }
}`)
	s := New(Options{Schema: compwire.StockOB56Schema()})
	s.AddSource("G.fcg", src)
	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
	}
}
