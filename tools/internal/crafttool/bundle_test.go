package crafttool

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratorVersionFromContract(t *testing.T) {
	// Version source is the repo VERSION file (the old
	// compiler/contract/contract.go home was V1-era layout).
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte("9.9.9-test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	v, err := generatorVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	if v != "9.9.9-test" {
		t.Fatalf("generatorVersion = %q, want 9.9.9-test", v)
	}
	if _, err := generatorVersion(t.TempDir()); err == nil {
		t.Fatal("missing VERSION should error")
	}
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "VERSION"), []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := generatorVersion(empty); err == nil {
		t.Fatal("empty VERSION should error")
	}
}

func TestInstallSwapAndUninstall(t *testing.T) {
	slot := t.TempDir()
	stock := filepath.Join(slot, "fccompile_external.exe")
	backup := filepath.Join(slot, "fccompile_external.real.exe")
	if err := os.WriteFile(stock, []byte("stock"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"fccompile.exe": "stock2"} {
		if err := os.WriteFile(filepath.Join(slot, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cand := filepath.Join(t.TempDir(), "fccompile_external.exe")
	if err := os.WriteFile(cand, []byte("ours-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := swapInstall(slot, cand); err != nil {
		t.Fatal(err)
	}
	if got := readMust(t, backup); got != "stock" {
		t.Fatalf("backup = %q, want stock", got)
	}
	if got := readMust(t, stock); got != "ours-v1" {
		t.Fatalf("slot = %q, want ours-v1", got)
	}
	for name, wantBackup := range map[string]string{"fccompile.exe": "stock2"} {
		if got := readMust(t, filepath.Join(slot, name)); got != "ours-v1" {
			t.Fatalf("%s after install = %q, want ours-v1", name, got)
		}
		if got := readMust(t, filepath.Join(slot, slotBackupName(name))); got != wantBackup {
			t.Fatalf("backup of %s = %q, want %q", name, got, wantBackup)
		}
	}
	// Second install must not overwrite the stock backup.
	if err := os.WriteFile(cand, []byte("ours-v2"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := swapInstall(slot, cand); err != nil {
		t.Fatal(err)
	}
	if got := readMust(t, backup); got != "stock" {
		t.Fatalf("backup after second install = %q, want stock", got)
	}
	if got := readMust(t, stock); got != "ours-v2" {
		t.Fatalf("slot after second install = %q, want ours-v2", got)
	}
	if err := restoreUninstall(slot); err != nil {
		t.Fatal(err)
	}
	if got := readMust(t, stock); got != "stock" {
		t.Fatalf("slot after uninstall = %q, want stock", got)
	}
	if got := readMust(t, filepath.Join(slot, "fccompile.exe")); got != "stock2" {
		t.Fatalf("fccompile.exe after uninstall = %q, want stock2", got)
	}
	// OB56 is not managed by default install/uninstall anymore.
	if _, err := os.Stat(filepath.Join(slot, "fccompile_external_OB56.real.exe")); !os.IsNotExist(err) {
		t.Fatalf("unexpected OB56 backup, stat err = %v", err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("backup should be gone after uninstall, stat err = %v", err)
	}
	if err := restoreUninstall(slot); err == nil {
		t.Fatal("second uninstall should error (no backup)")
	}
	// Poison guard: reinstalling the SAME binary after the
	// .real backups were deleted must not back up our own
	// wrapper as if it were stock.
	if err := os.WriteFile(cand, []byte("ours-v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := swapInstall(slot, cand); err != nil {
		t.Fatal(err)
	}
	for _, bk := range []string{backup, filepath.Join(slot, slotBackupName("fccompile.exe"))} {
		if err := os.Remove(bk); err != nil {
			t.Fatal(err)
		}
	}
	if err := swapInstall(slot, cand); err != nil {
		t.Fatal(err)
	}
	for _, bk := range []string{backup, filepath.Join(slot, slotBackupName("fccompile.exe"))} {
		if _, err := os.Stat(bk); !os.IsNotExist(err) {
			t.Fatalf("backup %s recreated from our own binary (poisoned), stat err = %v", bk, err)
		}
	}
	if got := readMust(t, stock); got != "ours-v1" {
		t.Fatalf("slot after same-content reinstall = %q, want ours-v1", got)
	}
}

// TestWriteSlotConfigTemplate: install lays down the
// machine-local slot config (consent for dangerous mode
// lives there) exactly once; a user-edited file is never
// overwritten.
func TestWriteSlotConfigTemplate(t *testing.T) {
	slot := t.TempDir()
	created, err := writeSlotConfigTemplate(slot)
	if err != nil || !created {
		t.Fatalf("first write: created=%v err=%v, want true/nil", created, err)
	}
	got := readMust(t, filepath.Join(slot, "fcwrap.json"))
	if !strings.Contains(got, `"dangerousEnabled": false`) {
		t.Fatalf("template = %q, want dangerousEnabled false (consent off by default)", got)
	}
	if !strings.Contains(got, `"mode": "serve"`) {
		t.Fatalf("template = %q, want mode serve default", got)
	}
	if !strings.Contains(got, `"allowlist": []`) {
		t.Fatalf("template = %q, want empty allowlist field visible for the one-file dangerous setup", got)
	}
	if err := os.WriteFile(filepath.Join(slot, "fcwrap.json"), []byte(`{"dangerousEnabled":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err = writeSlotConfigTemplate(slot)
	if err != nil || created {
		t.Fatalf("second write: created=%v err=%v, want false/nil", created, err)
	}
	if got := readMust(t, filepath.Join(slot, "fcwrap.json")); got != `{"dangerousEnabled":true}` {
		t.Fatalf("existing slot config overwritten: %q", got)
	}
}

func readMust(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestVerifyChecksumsInDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.exe"), []byte("payload"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := fileSHA256(filepath.Join(dir, "a.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "checksums.sha256"), []byte(sum+"  a.exe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksumsInDir(dir); err != nil {
		t.Fatalf("verify ok case: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.exe"), []byte("tampered"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := verifyChecksumsInDir(dir); err == nil {
		t.Fatal("tampered file should fail checksum verification")
	}
	if err := verifyChecksumsInDir(t.TempDir()); err != nil {
		t.Fatalf("missing checksums file should be a no-op, got %v", err)
	}
}

func TestCheckPublishLabelSelection(t *testing.T) {
	writeActive := func(t *testing.T, root, body string) {
		t.Helper()
		dir := filepath.Join(root, "asar", "v2", "catalog")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "catalog.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	writeActive(t, root, `{"selection":["editorgen-stable-ids"]}`)
	err := checkPublishLabelSelection(root)
	if err == nil || !strings.Contains(err.Error(), "publish-route") {
		t.Fatalf("selection without publish-route must fail closed naming the spec, got %v", err)
	}
	writeActive(t, root, `{"selection":["editorgen-stable-ids","publish-route"]}`)
	if err := checkPublishLabelSelection(root); err != nil {
		t.Fatalf("selection with publish-route should pass, got %v", err)
	}
	if err := checkPublishLabelSelection(t.TempDir()); err == nil {
		t.Fatal("missing active.json must fail closed")
	}
}

func TestBundleInstallDispatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"bundle", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("bundle --help = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	if code := Run([]string{"install"}, &stdout, &stderr); code != 2 {
		t.Fatalf("install without --from = %d, want 2", code)
	}
	if code := Run([]string{"uninstall", "--slot", filepath.Join(t.TempDir(), "nope")}, &stdout, &stderr); code != 1 {
		t.Fatalf("uninstall without backup = %d, want 1", code)
	}
}
