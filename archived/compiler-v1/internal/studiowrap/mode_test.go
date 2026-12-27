package studiowrap

import (
	"path/filepath"
	"testing"

	"craftland/compiler/internal/parallel"
)

func TestResolveMode(t *testing.T) {
	cases := []struct {
		raw, rollback string
		mode, reason  string
	}{
		{"", "", "serve", ""},
		{"serve", "", "serve", ""},
		{"shadow", "", "shadow", ""},
		{"off", "", "off", "mode-off"},
		{"bogus", "", "", "unsupported-mode:bogus"},
		{"shadow", "1", "off", "rollback"},
		{"serve", "true", "off", "rollback"},
	}
	for _, tc := range cases {
		mode, reason := resolveMode(tc.raw, tc.rollback)
		if mode != tc.mode || reason != tc.reason {
			t.Fatalf("resolveMode(%q,%q) = %q,%q want %q,%q", tc.raw, tc.rollback, mode, reason, tc.mode, tc.reason)
		}
	}
}

func TestProjectAllowed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "PVZ")
	base := filepath.Base(root)
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{"*", true},
		{"Other, " + base, true},
		{root, true},
		{"Other; " + filepath.Join(filepath.Dir(root), "PVZ"), true},
		{"OtherProject", false},
	}
	for _, tc := range cases {
		if got := projectAllowed(tc.raw, root, filepath.Dir(root)); got != tc.want {
			t.Fatalf("projectAllowed(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestResolveWorkersPrecedence(t *testing.T) {
	cfg := Config{Workers: 3, Getenv: func(string) string { return "9" }}
	if got := resolveWorkers(cfg, 0); got != 3 {
		t.Fatalf("explicit workers = %d, want 3", got)
	}
	if got := resolveWorkers(cfg, 5); got != 5 {
		t.Fatalf("dev-flag workers = %d, want 5", got)
	}
	cfg.Workers = 0
	if got := resolveWorkers(cfg, 0); got != 9 {
		t.Fatalf("env workers = %d, want 9", got)
	}
	cfg.Getenv = func(string) string { return "bad" }
	wantDefault := parallel.DefaultWorkers()
	if got := resolveWorkers(cfg, 0); got != wantDefault {
		t.Fatalf("default workers = %d, want %d", got, wantDefault)
	}
}
