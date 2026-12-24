package blobcodec

// Generic machine-local disk blob store shared by the L1 parse/index,
// toolchain and EditorGen caches. Every cache root lives under the
// single caller-supplied cache dir in a private subdirectory, and every
// entry is content-addressed and checksummed. Corrupt entries are
// removed and the caller rebuilds from source fail-closed.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const maxFileBytes = 512 << 20

// DiskCache is a directory-backed key/value blob store. Keys are hex
// digests produced by DiskCacheKey; entries are sharded by the first
// two key characters. A nil *DiskCache is a valid no-op receiver.
type DiskCache struct {
	Root string
}

// Path returns the on-disk entry path for key.
func (c *DiskCache) Path(key string) string {
	return filepath.Join(c.Root, key[:2], key+".bin")
}

// Get reads the blob for key. A missing entry returns os.ErrNotExist;
// oversized or unreadable entries are removed and reported as errors.
// A key too short to shard is a miss, never a panic: callers may probe
// with an unkeyed entry (e.g. a file excluded from the graph cache).
func (c *DiskCache) Get(key string) ([]byte, error) {
	if c == nil || len(key) < 2 {
		return nil, os.ErrNotExist
	}
	entry := c.Path(key)
	info, err := os.Stat(entry)
	if err != nil {
		if !os.IsNotExist(err) {
			_ = os.Remove(entry)
		}
		return nil, err
	}
	if info.IsDir() || info.Size() > maxFileBytes {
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

// Remove deletes the blob for key, if present.
func (c *DiskCache) Remove(key string) {
	if c == nil || len(key) < 2 {
		return
	}
	_ = os.Remove(c.Path(key))
}

// Put atomically stores data under key (temp file + rename in the same
// directory). It is a no-op when an entry already exists.
func (c *DiskCache) Put(key string, data []byte) bool {
	if c == nil || len(key) < 2 || len(data) > maxFileBytes {
		return false
	}
	entry := c.Path(key)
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

// EncodeDiskEntry frames payload as magic || format || sha256(key ||
// payload) || key || payload, the shared on-disk entry envelope.
func EncodeDiskEntry(magic string, format uint8, key string, payload []byte) []byte {
	var body Writer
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

// DecodeDiskEntry verifies and unwraps an entry produced by
// EncodeDiskEntry for the same magic, format and key.
func DecodeDiskEntry(magic string, format uint8, data []byte, key string) ([]byte, error) {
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
	r := Reader{Data: body}
	gotKey, err := r.ReadString()
	if err != nil {
		return nil, err
	}
	if gotKey != key {
		return nil, errors.New("disk cache key mismatch")
	}
	return r.Data[r.Pos:], nil
}

// DiskCacheKey derives a stable hex key from the version tag and the
// exact content identity fields supplied by the caller.
func DiskCacheKey(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s\x00", len(p), p)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
