package blobstore_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"craftland/compiler/internal/blobstore"
)

func openTemp(t *testing.T, mutate func(*blobstore.Policy)) *blobstore.Store {
	t.Helper()
	p := blobstore.DefaultPolicy(t.TempDir())
	if mutate != nil {
		mutate(&p)
	}
	s, err := blobstore.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func blobFile(root, hexKey string) string {
	return filepath.Join(root, "blobs", hexKey[:2], hexKey[2:]+".bin")
}

func TestPutGetRoundtripAndMiss(t *testing.T) {
	s := openTemp(t, nil)
	key := blobstore.DiskCacheKey("test-v1", "alpha")
	if _, ok := s.Get(key); ok {
		t.Fatal("absent key must miss")
	}
	payload := []byte("hello cache")
	if err := s.Put(key, payload); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get(key)
	if !ok || !bytes.Equal(got, payload) {
		t.Fatalf("Get = %q,%v want %q,true", got, ok, payload)
	}
	hits, misses, stores := s.Counters()
	if hits != 1 || misses != 1 || stores != 1 {
		t.Errorf("counters hits=%d misses=%d stores=%d, want 1/1/1", hits, misses, stores)
	}
	total, count, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 || total != int64(len(payload))+32 {
		t.Errorf("Stats = %d bytes/%d files, want %d/1", total, count, len(payload)+32)
	}
}

func TestGetCorruptFailsClosedAndRemoves(t *testing.T) {
	s := openTemp(t, nil)
	key := blobstore.DiskCacheKey("test-v1", "corrupt")
	if err := s.Put(key, []byte("good payload")); err != nil {
		t.Fatal(err)
	}
	path := blobFile(s.Policy.Root, key)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(key); ok {
		t.Fatal("corrupt entry must miss")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("corrupt entry must be removed, stat err = %v", err)
	}
}

func TestInvalidKeys(t *testing.T) {
	s := openTemp(t, nil)
	if _, ok := s.Get("short"); ok {
		t.Error("short key must miss")
	}
	if err := s.Put("short", []byte("x")); err == nil {
		t.Error("short key Put must error")
	}
}

func TestDiskCacheKeyPartsBoundaries(t *testing.T) {
	a := blobstore.DiskCacheKey("test-v1", "ab", "c")
	b := blobstore.DiskCacheKey("test-v1", "a", "bc")
	if a == b {
		t.Error("length-prefixed parts must distinguish boundaries")
	}
	if len(a) != 64 {
		t.Errorf("DiskCacheKey length = %d, want 64 hex chars", len(a))
	}
	if again := blobstore.DiskCacheKey("test-v1", "ab", "c"); again != a {
		t.Errorf("DiskCacheKey not deterministic: %s vs %s", again, a)
	}
}

func TestMaintainAgeExpiry(t *testing.T) {
	s := openTemp(t, func(p *blobstore.Policy) {
		p.MaxAge = 24 * time.Hour
		p.MaxBytes = 1 << 30
		p.RecentUseGrace = 0
	})
	oldKey := blobstore.DiskCacheKey("test-v1", "old")
	newKey := blobstore.DiskCacheKey("test-v1", "new")
	if err := s.Put(oldKey, []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(newKey, []byte("new")); err != nil {
		t.Fatal(err)
	}
	oldPath := blobFile(s.Policy.Root, oldKey)
	past := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(oldPath, past, past); err != nil {
		t.Fatal(err)
	}
	if err := s.Maintain(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(oldKey); ok {
		t.Error("expired entry must be gone")
	}
	if _, ok := s.Get(newKey); !ok {
		t.Error("fresh entry must survive Maintain")
	}
}

func TestMaintainQuotaEvictsOldest(t *testing.T) {
	s := openTemp(t, func(p *blobstore.Policy) {
		p.MaxAge = 0
		p.MaxBytes = 200 // framed entry is 132 bytes; two entries exceed quota
		p.RecentUseGrace = 0
	})
	payload := bytes.Repeat([]byte("x"), 100)
	keyA := blobstore.DiskCacheKey("test-v1", "a")
	keyB := blobstore.DiskCacheKey("test-v1", "b")
	if err := s.Put(keyA, payload); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(blobFile(s.Policy.Root, keyA), past, past); err != nil {
		t.Fatal(err)
	}
	// Second publish pushes total over quota and triggers
	// opportunistic maintenance inside Put.
	if err := s.Put(keyB, payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get(keyA); ok {
		t.Error("oldest entry must be evicted under quota")
	}
	if _, ok := s.Get(keyB); !ok {
		t.Error("newest entry must survive quota eviction")
	}
}

func TestConcurrentPutSameKey(t *testing.T) {
	s := openTemp(t, nil)
	key := blobstore.DiskCacheKey("test-v1", "race")
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = s.Put(key, []byte(fmt.Sprintf("payload-%02d", i)))
		}(i)
	}
	wg.Wait()
	got, ok := s.Get(key)
	if !ok {
		t.Fatal("concurrent puts must leave a readable entry")
	}
	if !strings.HasPrefix(string(got), "payload-") {
		t.Errorf("torn entry after concurrent puts: %q", got)
	}
}
