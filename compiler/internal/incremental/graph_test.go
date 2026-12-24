package incremental_test

import (
	"testing"

	"craftland/compiler/internal/incremental"
)

func TestLoadGraphEmptyKeyIsMissNotPanic(t *testing.T) {
	gc := incremental.OpenGraphCache(incremental.OpenParseCache(t.TempDir()))
	if gc == nil {
		t.Fatal("OpenGraphCache returned nil for a temp root")
	}
	entry, ok := gc.LoadGraph("", "Assets/A.fcg", "source-digest", "interface-digest")
	if ok || entry != nil {
		t.Fatalf("LoadGraph(empty key) = (%+v, %v), want miss (nil, false)", entry, ok)
	}
}
