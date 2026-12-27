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
