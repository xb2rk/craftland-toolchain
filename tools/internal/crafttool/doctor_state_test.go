package crafttool

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Slot classification: missing fccompile_external.exe with a
// verified stock backup must warn (inconsistent install the
// references check cannot see, since the index has no pin for
// the external name) but must not drift-fail doctor.
func TestClassifySlotMissingExternalWarnsNotDrift(t *testing.T) {
	slot := t.TempDir()
	stock := []byte("stock-binary")
	pin := sha256Hex(stock)
	writeFile(t, filepath.Join(slot, "fccompile.exe"), []byte("our-wrapper"))
	writeFile(t, filepath.Join(slot, "fccompile.real.exe"), stock)
	writeFile(t, filepath.Join(slot, "fccompile_external.real.exe"), stock)
	// fccompile_external.exe deliberately absent.
	var out bytes.Buffer
	drift := classifySlot(slot, pin, &out)
	if drift {
		t.Fatalf("missing external with verified backup must not drift: %s", out.String())
	}
	if !strings.Contains(out.String(), "fccompile_external.exe") || !strings.Contains(out.String(), "missing") {
		t.Fatalf("expected missing-external warning, got: %s", out.String())
	}
	if !strings.Contains(out.String(), "fccompile.exe") || !strings.Contains(out.String(), "alternate") {
		t.Fatalf("expected fccompile.exe alternate-occupant line, got: %s", out.String())
	}
}

func TestClassifySlotTamperedBackupDrifts(t *testing.T) {
	slot := t.TempDir()
	pin := sha256Hex([]byte("stock-binary"))
	writeFile(t, filepath.Join(slot, "fccompile.exe"), []byte("our-wrapper"))
	writeFile(t, filepath.Join(slot, "fccompile.real.exe"), []byte("tampered"))
	writeFile(t, filepath.Join(slot, "fccompile_external.exe"), []byte("stock-binary"))
	writeFile(t, filepath.Join(slot, "fccompile_external.real.exe"), []byte("stock-binary"))
	var out bytes.Buffer
	if drift := classifySlot(slot, pin, &out); !drift {
		t.Fatalf("tampered backup must drift, got: %s", out.String())
	}
}

func TestClassifySlotStockOccupant(t *testing.T) {
	slot := t.TempDir()
	stock := []byte("stock-binary")
	pin := sha256Hex(stock)
	writeFile(t, filepath.Join(slot, "fccompile.exe"), stock)
	writeFile(t, filepath.Join(slot, "fccompile_external.exe"), stock)
	var out bytes.Buffer
	if drift := classifySlot(slot, pin, &out); drift {
		t.Fatalf("pure stock slot must not drift: %s", out.String())
	}
	if !strings.Contains(out.String(), "stock") {
		t.Fatalf("expected stock classification, got: %s", out.String())
	}
}

func TestCheckEmbeddedAssetsDrift(t *testing.T) {
	root := t.TempDir()
	assetsDir := filepath.Join(root, "compiler", "internal", "editorgen", "assets")
	payload := []byte("description-bytes")
	writeFile(t, filepath.Join(assetsDir, "description.ecad"), payload)
	good := sha256Hex(payload) + "  description.ecad\n"
	writeFile(t, filepath.Join(assetsDir, "sha256sums.txt"), []byte(good))
	var out bytes.Buffer
	if err := checkEmbeddedAssets(root, &out); err != nil {
		t.Fatalf("matching embedded assets rejected: %v", err)
	}
	writeFile(t, filepath.Join(assetsDir, "sha256sums.txt"), []byte(sha256Hex([]byte("other"))+"  description.ecad\n"))
	if err := checkEmbeddedAssets(root, &out); err == nil || !strings.Contains(err.Error(), "drift") {
		t.Fatalf("embedded drift not detected: %v", err)
	}
}

func TestCheckAppAsarPinDrift(t *testing.T) {
	root := t.TempDir()
	studio := t.TempDir()
	stock := []byte("stock-asar")
	writeFile(t, filepath.Join(root, "tools", "stock-hashes.json"),
		[]byte(`{"schemaVersion":1,"appAsar":{"sha256":"`+sha256Hex(stock)+`"}}`))
	writeFile(t, filepath.Join(studio, "resources", "app.real.asar"), stock)
	var out bytes.Buffer
	if drift := checkAppAsarPin(root, studio, &out); drift {
		t.Fatalf("matching app.real.asar flagged drift: %s", out.String())
	}
	writeFile(t, filepath.Join(studio, "resources", "app.real.asar"), []byte("patched-or-newer"))
	out.Reset()
	if drift := checkAppAsarPin(root, studio, &out); !drift {
		t.Fatalf("app.real.asar drift not detected: %s", out.String())
	}
}

func TestCacheStateWalk(t *testing.T) {
	root := t.TempDir()
	old := time.Now().Add(-20 * 24 * time.Hour)
	writeFile(t, filepath.Join(root, "blobs", "aa", "old.bin"), []byte("12345"))
	writeFile(t, filepath.Join(root, "blobs", "bb", "new.bin"), []byte("123"))
	if err := os.Chtimes(filepath.Join(root, "blobs", "aa", "old.bin"), old, old); err != nil {
		t.Fatal(err)
	}
	st, err := cacheState(root)
	if err != nil {
		t.Fatal(err)
	}
	if !st.exists || st.entries != 2 || st.bytes != 8 {
		t.Fatalf("cacheState = %+v, want exists entries=2 bytes=8", st)
	}
	if st.oldest.IsZero() || time.Since(st.oldest) < 19*24*time.Hour {
		t.Fatalf("oldest = %v, want ~20d ago", st.oldest)
	}
	missing, err := cacheState(filepath.Join(root, "absent"))
	if err != nil || missing.exists {
		t.Fatalf("absent cache = %+v err=%v, want exists=false nil", missing, err)
	}
}

func TestInstallBuildFlagConflict(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := Run([]string{"install", "--build", "--from", "x.zip"}, &out, &errOut); code != 2 {
		t.Fatalf("install --build with --from = %d, want 2 (usage)", code)
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"install", "--help"}, &out, &errOut); code != 0 {
		t.Fatalf("install --help = %d, want 0", code)
	}
	if !strings.Contains(out.String()+errOut.String(), "-build") {
		t.Fatalf("install help must document -build: %s %s", out.String(), errOut.String())
	}
}

func TestBuildSlotCandidateArgs(t *testing.T) {
	args := buildSlotCandidateArgs("/tmp/out.exe", "1.2.3")
	joined := strings.Join(args, " ")
	for _, want := range []string{"build", "-trimpath", "-ldflags", "-X craftland/compiler/internal/studiowrap.Version=1.2.3", "./compiler/cmd/fccompile"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("build args %q missing %q", joined, want)
		}
	}
}
