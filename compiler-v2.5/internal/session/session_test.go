package session

import (
	"context"
	"testing"

	"craftland/compiler-v2.5/internal/source"
	"craftland/compiler-v2.5/internal/toolchain"
)

func TestCompileSkeleton_MissingInputs(t *testing.T) {
	res, err := Compile(context.Background(), nil, nil, Options{})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(res.Diagnostics) != 2 {
		t.Fatalf("diagnostics=%d want 2", len(res.Diagnostics))
	}
}

func TestCompileSkeleton_MinimalOK(t *testing.T) {
	res, err := Compile(context.Background(), &toolchain.Generation{ID: "g"}, &source.Snapshot{}, Options{Cache: NoopStore{}})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("diagnostics=%v", res.Diagnostics)
	}
}
