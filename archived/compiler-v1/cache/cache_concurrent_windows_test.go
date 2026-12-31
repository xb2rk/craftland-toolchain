package cache

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSharingViolationPreservesBundle(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "sharing-violation")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(mustEntryDir(t, s, b.Identity), metadataName)
	wpath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(wpath, syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer syscall.CloseHandle(h)
		if _, hit, err := s.Get(b.Identity); err == nil || hit || errors.Is(err, errCorruptEntry) {
			t.Errorf("locked metadata read: hit=%t err=%v", hit, err)
		}
		if err := s.Put(b); err == nil || errors.Is(err, errCorruptEntry) {
			t.Errorf("locked metadata write: err=%v", err)
		}
	}()
	if got, hit, err := s.Get(b.Identity); err != nil || !hit || got.Identity != b.Identity {
		t.Fatalf("valid bundle lost after sharing violation: hit=%t err=%v", hit, err)
	}
}
