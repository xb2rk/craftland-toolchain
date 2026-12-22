package compiler

// Generic machine-local disk cache helpers shared by the L1 parse/index,
// toolchain and EditorGen caches. Every cache root lives under the single
// caller-supplied ParseCacheDir, in a private subdirectory, and every entry
// is content-addressed and checksummed. Corrupt entries are removed and the
// caller rebuilds from source fail-closed.

import (
	"bytes"
	"craftland/compiler/internal/blobcodec"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const maxDiskCacheFileBytes = 512 << 20

type l1DiskCache struct {
	root string
}

func (c *l1ParseCache) sub(name string) *l1DiskCache {
	if c == nil || name == "" {
		return nil
	}
	return &l1DiskCache{root: filepath.Join(c.root, name)}
}

func (c *l1DiskCache) path(key string) string {
	return filepath.Join(c.root, key[:2], key+".bin")
}

func (c *l1DiskCache) get(key string) ([]byte, error) {
	if c == nil {
		return nil, os.ErrNotExist
	}
	entry := c.path(key)
	info, err := os.Stat(entry)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = os.Remove(entry)
		}
		return nil, err
	}
	if info.IsDir() || info.Size() > maxDiskCacheFileBytes {
		_ = os.Remove(entry)
		return nil, errors.New("disk cache entry invalid size")
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		_ = os.Remove(entry)
		return nil, err
	}
	return data, nil
}

func (c *l1DiskCache) remove(key string) {
	if c == nil || len(key) < 2 {
		return
	}
	_ = os.Remove(c.path(key))
}

func (c *l1DiskCache) put(key string, data []byte) bool {
	if c == nil || len(key) < 2 || len(data) > maxDiskCacheFileBytes {
		return false
	}
	entry := c.path(key)
	if _, err := os.Stat(entry); err == nil {
		return false
	}
	dir := filepath.Dir(entry)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	tmp, err := os.CreateTemp(dir, ".cache-*.tmp")
	if err != nil {
		return false
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return false
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return false
	}
	if err := tmp.Close(); err != nil {
		return false
	}
	if _, err := os.Stat(entry); err == nil {
		return false
	}
	if err := os.Rename(tmpName, entry); err != nil {
		return false
	}
	cleanup = false
	return true
}

func encodeDiskEntry(magic string, format uint8, key string, payload []byte) []byte {
	var body blobcodec.Writer
	body.PutString(key)
	body.Buf = append(body.Buf, payload...)
	sum := sha256.Sum256(body.Buf)
	out := make([]byte, 0, len(magic)+1+sha256.Size+len(body.Buf))
	out = append(out, magic...)
	out = append(out, format)
	out = append(out, sum[:]...)
	out = append(out, body.Buf...)
	return out
}

func decodeDiskEntry(magic string, format uint8, data []byte, key string) ([]byte, error) {
	header := len(magic) + 1 + sha256.Size
	if len(data) <= header || string(data[:len(magic)]) != magic || data[len(magic)] != format {
		return nil, errors.New("disk cache header mismatch")
	}
	wantSum := data[len(magic)+1 : header]
	body := data[header:]
	gotSum := sha256.Sum256(body)
	if !bytes.Equal(wantSum, gotSum[:]) {
		return nil, errors.New("disk cache digest mismatch")
	}
	r := blobcodec.Reader{Data: body}
	gotKey, err := r.ReadString()
	if err != nil {
		return nil, err
	}
	if gotKey != key {
		return nil, errors.New("disk cache key mismatch")
	}
	return r.Data[r.Pos:], nil
}

// diskCacheKey derives a stable hex key from the version tag and the exact
// content identity fields supplied by the caller.
func diskCacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s\x00", len(p), p)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
