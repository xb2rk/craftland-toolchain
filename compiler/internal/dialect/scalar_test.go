package dialect_test

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// Audit additions (Step 1): stringer/axis spellings are API
// surface the vector and emit families will key on; pin them
// exactly, including the reject side.

func TestScalarKindStringSpellings(t *testing.T) {
	cases := map[dialect.ScalarKind]string{
		dialect.ScalarInt:      "int",
		dialect.ScalarFloat:    "float",
		dialect.ScalarBool:     "bool",
		dialect.ScalarString:   "string",
		dialect.ScalarEntity:   "entity",
		dialect.ScalarNil:      "nil",
		dialect.ScalarObject:   "object",
		dialect.ScalarList:     "List",
		dialect.ScalarMap:      "Map",
		dialect.ScalarUnknown:  "unknown",
		dialect.ScalarKind(99): "unknown",
	}
	for k, want := range cases {
		if got := k.String(); got != want {
			t.Errorf("ScalarKind(%d).String() = %q, want %q", k, got, want)
		}
	}
}

func TestVectorAxisParseAndString(t *testing.T) {
	for _, tc := range []struct {
		name string
		want dialect.VectorAxis
	}{
		{"X", dialect.VectorAxisX},
		{"Y", dialect.VectorAxisY},
		{"Z", dialect.VectorAxisZ},
	} {
		got, ok := dialect.ParseVectorAxis(tc.name)
		if !ok || got != tc.want {
			t.Errorf("ParseVectorAxis(%q) = %v/%v, want %v/true", tc.name, got, ok, tc.want)
		}
		if got.String() != tc.name {
			t.Errorf("axis %v String() = %q, want roundtrip %q", tc.want, got.String(), tc.name)
		}
	}
	// False positives: only exact X/Y/Z spellings parse.
	for _, bad := range []string{"x", "W", "", "X ", "XX"} {
		if got, ok := dialect.ParseVectorAxis(bad); ok || got != dialect.VectorAxisNone {
			t.Errorf("ParseVectorAxis(%q) = %v/%v, want None/false", bad, got, ok)
		}
	}
	if dialect.VectorAxisNone.String() != "" || dialect.VectorAxis(99).String() != "" {
		t.Errorf("none/unknown axis String() must be empty")
	}
	// Unknown builtin handles have no name (never a guess).
	if got := dialect.BuiltinType(250).Name(); got != "" {
		t.Errorf("unknown BuiltinType Name() = %q, want empty", got)
	}
	if _, ok := dialect.CarrierOf(dialect.BuiltinType(250)); ok {
		t.Errorf("unknown BuiltinType must have no carrier row")
	}
}
