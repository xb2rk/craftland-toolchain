package dialect_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/dialect"
)

// fixture mirrors testdata/core/dialect-constants/constants.json:
// the expected ID-space values are pinned as data so the test
// fails if either constant drifts, not just if this file changes.
type fixture struct {
	Provenance  string `json:"provenance"`
	IDFloor     uint64 `json:"idFloor"`
	MaxStableID uint64 `json:"maxStableID"`
}

func loadFixture(t *testing.T) fixture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "dialect-constants", "constants.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f fixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestIDSpaceConstants(t *testing.T) {
	f := loadFixture(t)
	if uint64(dialect.IDFloor) != f.IDFloor {
		t.Fatalf("IDFloor = %d, want %d", dialect.IDFloor, f.IDFloor)
	}
	if dialect.MaxStableID.Uint64() != f.MaxStableID {
		t.Fatalf("MaxStableID = %d, want %d", dialect.MaxStableID, f.MaxStableID)
	}
	// The floor bounds the reserved stock/editor range from
	// below; the ceiling must stay the largest integer that is
	// exact in float64/JS (2^53-1), so the range is non-empty
	// and every allocatable ID survives a JS round-trip.
	if dialect.IDFloor >= dialect.MaxStableID {
		t.Fatalf("IDFloor %d must be < MaxStableID %d", dialect.IDFloor, dialect.MaxStableID)
	}
	if want := (uint64(1) << 53) - 1; dialect.MaxStableID.Uint64() != want {
		t.Fatalf("MaxStableID = %d, want 2^53-1 = %d", dialect.MaxStableID, want)
	}
	// 2^53-1 is exactly representable and its successor is the
	// first integer float64 cannot distinguish.
	if float64(dialect.MaxStableID) != float64(dialect.MaxStableID-1)+1 {
		t.Fatal("MaxStableID must be exact in float64")
	}
	if float64(dialect.MaxStableID)+1 == float64(dialect.MaxStableID) {
		t.Fatal("MaxStableID+1 must round in float64 (it is the 2^53 boundary)")
	}
}
