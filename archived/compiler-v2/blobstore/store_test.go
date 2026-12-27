package blobstore

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBlobStorePutGetQuotaAndLogRotation(t *testing.T) {
	root := t.TempDir()
	p := DefaultPolicy(root)
	p.MaxBytes = 2048
	p.RecentUseGrace = 0
	p.LogMaxBytes = 64
	p.LogMaxFiles = 2
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	key := "contract-test-key-1234567890"
	data := []byte(strings.Repeat("x", 256))
	if _, ok := s.Get(key); ok {
		t.Fatal("unexpected hit on empty store")
	}
	if err := s.Put(key, data); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get(key)
	if !ok || !bytes.Equal(got, data) {
		t.Fatal("blob roundtrip failed")
	}
	// Exceed combined quota -> old blobs pruned.
	for i := 0; i < 20; i++ {
		if err := s.Put(fmt.Sprintf("extra-key-%02d-1234567890", i), data); err != nil {
			t.Fatal(err)
		}
	}
	total, _, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if total > p.MaxBytes {
		t.Fatalf("quota exceeded: %d > %d", total, p.MaxBytes)
	}
	// Log rotation at writer.
	for i := 0; i < 10; i++ {
		if err := s.AppendLog("telemetry.jsonl", []byte(fmt.Sprintf(`{"n":%d,"pad":"%s"}`, i, strings.Repeat("a", 40)))); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(root, "logs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > p.LogMaxFiles+1 {
		t.Fatalf("log rotation failed: %d files", len(entries))
	}
}

// A corrupted entry must fail closed: Get reports a miss and removes
// the entry instead of returning damaged bytes as a hit (G7.1).
func TestBlobStoreGetVerifiesIntegrity(t *testing.T) {
	root := t.TempDir()
	s, err := Open(DefaultPolicy(root))
	if err != nil {
		t.Fatal(err)
	}
	key := "integrity-key-1234567890"
	if err := s.Put(key, []byte("payload-bytes-for-integrity")); err != nil {
		t.Fatal(err)
	}
	p, err := s.blobPath(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xFF
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(key); ok {
		t.Fatal("corrupted blob returned as hit")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("corrupted entry not removed (stat err=%v)", err)
	}
	// Truncated to below the integrity header: also a miss, removed.
	if err := s.Put(key, []byte("payload-bytes-for-integrity")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("short"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(key); ok {
		t.Fatal("truncated blob returned as hit")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("truncated entry not removed (stat err=%v)", err)
	}
}

// Rotation must keep the retired active log as name.1 (and shift older
// retired logs up), not delete the active log content (G7.1).
func TestBlobStoreRotateKeepsPreviousLog(t *testing.T) {
	root := t.TempDir()
	p := DefaultPolicy(root)
	p.LogMaxBytes = 64
	p.LogMaxFiles = 3
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.Repeat([]byte("a"), 40)
	for i := 0; i < 2; i++ {
		if err := s.AppendLog("telemetry.jsonl", line); err != nil {
			t.Fatal(err)
		}
	}
	logsDir := filepath.Join(root, "logs")
	retired, err := os.ReadFile(filepath.Join(logsDir, "telemetry.jsonl.1"))
	if err != nil {
		t.Fatalf("retired log .1 missing after rotation: %v", err)
	}
	want := append([]byte(nil), line...)
	want = append(want, '\n')
	want = append(want, line...)
	want = append(want, '\n')
	if !bytes.Equal(retired, want) {
		t.Fatalf("retired log = %q, want previous active content %q", retired, want)
	}
	// Next append recreates a fresh active log with only the new line.
	if err := s.AppendLog("telemetry.jsonl", []byte("fresh")); err != nil {
		t.Fatal(err)
	}
	active, err := os.ReadFile(filepath.Join(logsDir, "telemetry.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if string(active) != "fresh\n" {
		t.Fatalf("active log after rotation = %q, want only fresh line", active)
	}
	entries, err := os.ReadDir(logsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > p.LogMaxFiles {
		t.Fatalf("log files = %d, want <= %d", len(entries), p.LogMaxFiles)
	}
}

// Removal under lock must refuse to delete an entry that was rewritten
// after the caller's snapshot (modtime differs) — the TOCTOU guard
// (G7.1). With the snapshot modtime it removes.
func TestRemoveIfUnchangedGuardsRewrite(t *testing.T) {
	root := t.TempDir()
	s, err := Open(DefaultPolicy(root))
	if err != nil {
		t.Fatal(err)
	}
	key := "guard-key-1234567890ab"
	if err := s.Put(key, []byte("v1")); err != nil {
		t.Fatal(err)
	}
	p, err := s.blobPath(key)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	stale := st.ModTime().Add(-time.Minute)
	if s.removeIfUnchanged(p, stale) {
		t.Fatal("removed entry whose modtime changed since snapshot")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("entry gone after guarded refusal: %v", err)
	}
	if !s.removeIfUnchanged(p, st.ModTime()) {
		t.Fatal("refused to remove unchanged entry")
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("entry still present (stat err=%v)", err)
	}
}

func TestBlobStoreAgeExpiry(t *testing.T) {
	root := t.TempDir()
	p := DefaultPolicy(root)
	p.MaxAge = time.Millisecond
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("age-key-1234567890", []byte("payload")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := s.Maintain(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("age-key-1234567890"); ok {
		t.Fatal("expired blob not pruned")
	}
}
