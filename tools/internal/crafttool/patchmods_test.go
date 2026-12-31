package crafttool

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePatchmodSource(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":1,"stockPackage":"1.20.4825069","modules":[{"id":"compile-dedupe","file":"modules/compile-dedupe.js","contexts":["renderer"]}]}`
	if err := os.WriteFile(filepath.Join(src, "manifest.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "modules", "compile-dedupe.js"), []byte("dedupe-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Orphan module: synced but noted (loader ignores it), as in v1.
	if err := os.WriteFile(filepath.Join(src, "modules", "helper.js"), []byte("helper"), 0o644); err != nil {
		t.Fatal(err)
	}
	return src
}

func TestPatchmodsSyncDryRunWritesNothing(t *testing.T) {
	src := writePatchmodSource(t)
	dst := filepath.Join(t.TempDir(), "_patchmods")
	var out, errOut bytes.Buffer
	code := Run([]string{"patchmods", "sync", "--source", src, "--dest", dst}, &out, &errOut)
	if code != 0 {
		t.Fatalf("dry-run code=%d stderr=%s", code, errOut.String())
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create dest dir (stat err=%v)", err)
	}
	if !strings.Contains(out.String(), "DRY-RUN") || !strings.Contains(out.String(), "NOTE: modules/*.js not listed") {
		t.Fatalf("dry-run output missing plan/note:\n%s", out.String())
	}
}

func TestPatchmodsSyncApplyPreservesUnknownAndVerifies(t *testing.T) {
	src := writePatchmodSource(t)
	dst := filepath.Join(t.TempDir(), "_patchmods")
	// Pre-existing unknown + stale files must survive untouched.
	if err := os.MkdirAll(filepath.Join(dst, "snippets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dst, "modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "snippets", "keep.js"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "modules", "stale.js"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dst, "modules", "compile-dedupe.js"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"patchmods", "sync", "--source", src, "--dest", dst, "--apply"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("apply code=%d stderr=%s out=%s", code, errOut.String(), out.String())
	}
	got, err := os.ReadFile(filepath.Join(dst, "modules", "compile-dedupe.js"))
	if err != nil || string(got) != "dedupe-v2" {
		t.Fatalf("compile-dedupe.js = %q, %v", got, err)
	}
	for _, rel := range []string{"snippets/keep.js", "modules/stale.js"} {
		if _, err := os.Stat(filepath.Join(dst, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("preserved file %s missing: %v", rel, err)
		}
	}
	if !strings.Contains(out.String(), "SYNC OK") || !strings.Contains(out.String(), "PRESERVE") {
		t.Fatalf("apply output missing SYNC OK/PRESERVE:\n%s", out.String())
	}
	// Second run: everything unchanged.
	out.Reset()
	code = Run([]string{"patchmods", "sync", "--source", src, "--dest", dst, "--apply"}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "UNCHANGED") {
		t.Fatalf("second apply code=%d out=%s", code, out.String())
	}
}

func TestPatchmodsSyncLiveGuardAndManifestValidation(t *testing.T) {
	src := writePatchmodSource(t)
	root := t.TempDir()
	live := filepath.Join(root, "Craftland Studio")
	dst := filepath.Join(live, "resources", "LocalData", "Utilities", "_patchmods")
	if err := os.MkdirAll(live, 0o755); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	code := Run([]string{"patchmods", "sync", "--source", src, "--dest", dst, "--live-install", live, "--apply"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("live dest without --allow-live: code=%d want 2 (stderr=%s)", code, errOut.String())
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("live guard must not write (stat err=%v)", err)
	}
	code = Run([]string{"patchmods", "sync", "--source", src, "--dest", dst, "--live-install", live, "--allow-live", "--apply"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("live dest with --allow-live: code=%d stderr=%s", code, errOut.String())
	}
	// Invalid manifest (unknown context) fails closed.
	bad := writePatchmodSource(t)
	if err := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"version":1,"modules":[{"file":"modules/compile-dedupe.js","contexts":["bogus"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code = Run([]string{"patchmods", "sync", "--source", bad, "--dest", filepath.Join(t.TempDir(), "x"), "--apply"}, &out, &errOut)
	if code != 2 {
		t.Fatalf("invalid manifest: code=%d want 2", code)
	}
}
