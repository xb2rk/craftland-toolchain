package incremental

// L1 parse/declaration cache. Entries are keyed by source bytes, parser
// grammar version and dialect ID, and contain only the reconstructed parse
// tree (pre-ID data). They are written atomically and verified on restore;
// corrupt entries are removed and the file is reparsed fail-closed.

import (
	"bytes"
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/syntax"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

const (
	parseCacheMagic        = "FCL2IDX"
	parseCacheFormat       = uint8(5)
	parseCacheParserVer    = "fcg-antlr4.9.3-index-v6"
	parseCacheHeaderBytes  = len(parseCacheMagic) + 1 + sha256.Size
	maxParseCacheFileBytes = 256 << 20
)

type ParseCache struct {
	root   string
	hits   atomic.Int64
	misses atomic.Int64
	stores atomic.Int64
}

type ParseStats struct {
	Hits   int64
	Misses int64
	Stores int64
}

// openParseCache returns a disk-backed L1 cache rooted at root. An empty root
// disables the cache; callers treat a nil cache as a no-op.
func OpenParseCache(root string) *ParseCache {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	return &ParseCache{root: filepath.Clean(abs)}
}

func (c *ParseCache) Stats() ParseStats {
	if c == nil {
		return ParseStats{}
	}
	return ParseStats{Hits: c.hits.Load(), Misses: c.misses.Load(), Stores: c.stores.Load()}
}

// sub returns the named sub-cache rooted below this cache root, or nil
// when caching is disabled. The blob store itself lives in blobcodec
// (V2-3c-1a); this keeps the parse-cache-relative layout in one place.
func (c *ParseCache) Sub(name string) *blobcodec.DiskCache {
	if c == nil || name == "" {
		return nil
	}
	return &blobcodec.DiskCache{Root: filepath.Join(c.root, name)}
}

func ParseCacheKey(scope, contentDigest string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", parseCacheParserVer, scope, contentDigest)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *ParseCache) Path(key string) string {
	return filepath.Join(c.root, key[:2], key+".bin")
}

func (c *ParseCache) Load(key, contentDigest, scope string) (*syntax.FileIndex, bool) {
	if c == nil {
		return nil, false
	}
	entry := c.Path(key)
	info, err := os.Stat(entry)
	if err != nil || info.IsDir() || info.Size() > maxParseCacheFileBytes {
		c.misses.Add(1)
		if err == nil || !os.IsNotExist(err) {
			_ = os.Remove(entry)
		}
		return nil, false
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		c.misses.Add(1)
		_ = os.Remove(entry)
		return nil, false
	}
	fi, err := DecodeParseEntry(data, contentDigest, scope)
	if err != nil {
		c.misses.Add(1)
		_ = os.Remove(entry)
		return nil, false
	}
	c.hits.Add(1)
	return fi, true
}

func (c *ParseCache) Remove(key string) {
	if c == nil {
		return
	}
	_ = os.Remove(c.Path(key))
}

func (c *ParseCache) Store(key, contentDigest, scope string, fi *syntax.FileIndex, tree *syntax.Node) {
	if c == nil || fi == nil {
		return
	}
	entry := c.Path(key)
	if _, err := os.Stat(entry); err == nil {
		return
	}
	payload, err := EncodeParseEntry(contentDigest, scope, fi, tree)
	if err != nil {
		return
	}
	dir := filepath.Dir(entry)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".parse-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return
	}
	// No fsync: L1 entries are rebuildable and digest-verified on
	// restore; a torn write degrades to a reparse, never to bad data.
	if err := tmp.Close(); err != nil {
		return
	}
	if _, err := os.Stat(entry); err == nil {
		return
	}
	if err := os.Rename(tmpName, entry); err != nil {
		if _, statErr := os.Stat(entry); statErr == nil {
			return
		}
		return
	}
	cleanup = false
	c.stores.Add(1)
}

func EncodeParseEntry(contentDigest, scope string, fi *syntax.FileIndex, tree *syntax.Node) ([]byte, error) {
	var body blobcodec.Writer
	body.PutString(contentDigest)
	body.PutString(scope)
	body.PutString(parseCacheParserVer)
	body.PutBool(tree != nil)
	nodes := 0
	if err := body.PutFileIndex(fi, &nodes); err != nil {
		return nil, err
	}
	if tree != nil {
		body.PutUvarint(1)
		if err := body.PutNode(tree, 0, &nodes); err != nil {
			return nil, err
		}
	} else {
		body.PutUvarint(0)
	}
	sum := sha256.Sum256(body.Buf)
	out := make([]byte, 0, parseCacheHeaderBytes+len(body.Buf))
	out = append(out, parseCacheMagic...)
	out = append(out, parseCacheFormat)
	out = append(out, sum[:]...)
	out = append(out, body.Buf...)
	return out, nil
}

func DecodeParseEntry(data []byte, contentDigest, scope string) (*syntax.FileIndex, error) {
	if len(data) <= parseCacheHeaderBytes {
		return nil, errors.New("parse cache entry truncated")
	}
	if string(data[:len(parseCacheMagic)]) != parseCacheMagic {
		return nil, errors.New("parse cache magic mismatch")
	}
	if data[len(parseCacheMagic)] != parseCacheFormat {
		return nil, errors.New("parse cache format mismatch")
	}
	wantSum := data[len(parseCacheMagic)+1 : parseCacheHeaderBytes]
	body := data[parseCacheHeaderBytes:]
	gotSum := sha256.Sum256(body)
	if !bytes.Equal(wantSum, gotSum[:]) {
		return nil, errors.New("parse cache digest mismatch")
	}
	r := blobcodec.Reader{Data: body}
	gotDigest, err := r.ReadString()
	if err != nil {
		return nil, err
	}
	if gotDigest != contentDigest {
		return nil, errors.New("parse cache source digest mismatch")
	}
	gotScope, err := r.ReadString()
	if err != nil {
		return nil, err
	}
	if gotScope != scope {
		return nil, errors.New("parse cache dialect scope mismatch")
	}
	gotParser, err := r.ReadString()
	if err != nil {
		return nil, err
	}
	if gotParser != parseCacheParserVer {
		return nil, errors.New("parse cache parser version mismatch")
	}
	hasTree, err := r.ReadBool()
	if err != nil {
		return nil, err
	}
	nodes := 0
	fi, err := r.ReadFileIndex(&nodes)
	if err != nil {
		return nil, err
	}
	if fi.SourceDigest != contentDigest {
		return nil, errors.New("parse cache index source digest mismatch")
	}
	if fi.ParseErrs != 0 {
		return nil, errors.New("parse cache entry with parse errors")
	}
	treeFlag, err := r.ReadUvarint()
	if err != nil {
		return nil, err
	}
	if (treeFlag == 1) != hasTree {
		return nil, errors.New("parse cache tree flag mismatch")
	}
	if hasTree {
		tree, err := r.ReadNode(0, &nodes)
		if err != nil {
			return nil, err
		}
		fi.GraphTree = tree
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("parse cache trailing data")
	}
	return fi, nil
}
