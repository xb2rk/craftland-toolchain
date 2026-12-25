package driver

import (
	"testing"

	"craftland/compiler-v2/internal/compwire"
)

func TestSmoke_ControlFlowCompareBool(t *testing.T) {
	src := []byte(`static graph Ctl {
  func F() {
    var x int = 0
    if (x == 0) {
      x = x + 1
    } else {
      x = x - 1
    }
    while (x < 10) {
      x = x + 1
    }
    var ok bool = true
    if (!ok) {
      return
    }
    return
  }
}
`)
	s := New(Options{Schema: compwire.StockOB56Schema()})
	s.AddSource("Ctl.fcg", src)
	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
	}
	if len(res.Artifacts) == 0 {
		t.Fatalf("no artifacts")
	}
	found := false
	for _, a := range res.Artifacts {
		if a.Name != "ScriptManifest.json" && len(a.Bytes) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("no graph artifact emitted")
	}
}
