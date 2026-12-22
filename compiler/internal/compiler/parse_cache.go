package compiler

// L1 parse/declaration cache. Entries are keyed by source bytes, parser
// grammar version and dialect ID, and contain only the reconstructed parse
// tree (pre-ID data). They are written atomically and verified on restore;
// corrupt entries are removed and the file is reparsed fail-closed.

import (
	"bytes"
	"craftland/compiler/internal/syntax"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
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
	maxParseCacheNodes     = 5_000_000
	maxParseCacheDepth     = 4096
	maxParseCacheFileBytes = 256 << 20
)

type l1ParseCache struct {
	root   string
	hits   atomic.Int64
	misses atomic.Int64
	stores atomic.Int64
}

type parseCacheStats struct {
	Hits   int64
	Misses int64
	Stores int64
}

// openParseCache returns a disk-backed L1 cache rooted at root. An empty root
// disables the cache; callers treat a nil cache as a no-op.
func openParseCache(root string) *l1ParseCache {
	if strings.TrimSpace(root) == "" {
		return nil
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	return &l1ParseCache{root: filepath.Clean(abs)}
}

func (c *l1ParseCache) stats() parseCacheStats {
	if c == nil {
		return parseCacheStats{}
	}
	return parseCacheStats{Hits: c.hits.Load(), Misses: c.misses.Load(), Stores: c.stores.Load()}
}

func parseCacheKey(scope, contentDigest string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00", parseCacheParserVer, scope, contentDigest)
	return hex.EncodeToString(h.Sum(nil))
}

func (c *l1ParseCache) path(key string) string {
	return filepath.Join(c.root, key[:2], key+".bin")
}

func (c *l1ParseCache) load(key, contentDigest, scope string) (*syntax.FileIndex, bool) {
	if c == nil {
		return nil, false
	}
	entry := c.path(key)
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
	fi, err := decodeParseCacheEntry(data, contentDigest, scope)
	if err != nil {
		c.misses.Add(1)
		_ = os.Remove(entry)
		return nil, false
	}
	c.hits.Add(1)
	return fi, true
}

func (c *l1ParseCache) remove(key string) {
	if c == nil {
		return
	}
	_ = os.Remove(c.path(key))
}

func (c *l1ParseCache) store(key, contentDigest, scope string, fi *syntax.FileIndex, tree *syntax.Node) {
	if c == nil || fi == nil {
		return
	}
	entry := c.path(key)
	if _, err := os.Stat(entry); err == nil {
		return
	}
	payload, err := encodeParseCacheEntry(contentDigest, scope, fi, tree)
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
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return
	}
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

func encodeParseCacheEntry(contentDigest, scope string, fi *syntax.FileIndex, tree *syntax.Node) ([]byte, error) {
	var body treeWriter
	body.putString(contentDigest)
	body.putString(scope)
	body.putString(parseCacheParserVer)
	body.putBool(tree != nil)
	nodes := 0
	if err := body.putFileIndex(fi, &nodes); err != nil {
		return nil, err
	}
	if tree != nil {
		body.putUvarint(1)
		if err := body.putNode(tree, 0, &nodes); err != nil {
			return nil, err
		}
	} else {
		body.putUvarint(0)
	}
	sum := sha256.Sum256(body.buf)
	out := make([]byte, 0, parseCacheHeaderBytes+len(body.buf))
	out = append(out, parseCacheMagic...)
	out = append(out, parseCacheFormat)
	out = append(out, sum[:]...)
	out = append(out, body.buf...)
	return out, nil
}

func decodeParseCacheEntry(data []byte, contentDigest, scope string) (*syntax.FileIndex, error) {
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
	r := treeReader{data: body}
	gotDigest, err := r.readString()
	if err != nil {
		return nil, err
	}
	if gotDigest != contentDigest {
		return nil, errors.New("parse cache source digest mismatch")
	}
	gotScope, err := r.readString()
	if err != nil {
		return nil, err
	}
	if gotScope != scope {
		return nil, errors.New("parse cache dialect scope mismatch")
	}
	gotParser, err := r.readString()
	if err != nil {
		return nil, err
	}
	if gotParser != parseCacheParserVer {
		return nil, errors.New("parse cache parser version mismatch")
	}
	hasTree, err := r.readBool()
	if err != nil {
		return nil, err
	}
	nodes := 0
	fi, err := r.readFileIndex(&nodes)
	if err != nil {
		return nil, err
	}
	if fi.SourceDigest != contentDigest {
		return nil, errors.New("parse cache index source digest mismatch")
	}
	if fi.ParseErrs != 0 {
		return nil, errors.New("parse cache entry with parse errors")
	}
	treeFlag, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	if (treeFlag == 1) != hasTree {
		return nil, errors.New("parse cache tree flag mismatch")
	}
	if hasTree {
		tree, err := r.readNode(0, &nodes)
		if err != nil {
			return nil, err
		}
		fi.GraphTree = tree
	}
	if r.pos != len(r.data) {
		return nil, errors.New("parse cache trailing data")
	}
	return fi, nil
}

type treeWriter struct {
	buf []byte
}

func (w *treeWriter) putUvarint(v uint64) {
	var scratch [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(scratch[:], v)
	w.buf = append(w.buf, scratch[:n]...)
}

func (w *treeWriter) putInt(v int) {
	if v < 0 {
		// Parser-produced fields are non-negative; clamp to keep the format
		// simple while never emitting invalid negative varints.
		v = 0
	}
	w.putUvarint(uint64(v))
}

func (w *treeWriter) putString(s string) {
	w.putUvarint(uint64(len(s)))
	w.buf = append(w.buf, s...)
}

func (w *treeWriter) putNode(n *syntax.Node, depth int, nodes *int) error {
	if n == nil {
		return errors.New("nil parse tree node")
	}
	if depth > maxParseCacheDepth {
		return errors.New("parse tree too deep")
	}
	*nodes++
	if *nodes > maxParseCacheNodes {
		return errors.New("parse tree too large")
	}
	// Kind is biased by +2 (KindError=-2, KindNone=-1, rules >= 0) and
	// TokType by +1 (EOF=-1) because putInt only emits unsigned varints.
	w.putInt(int(n.Kind) + 2)
	w.putString(n.RawRule)
	w.putString(n.Tok)
	w.putInt(int(n.TokType) + 1)
	w.putInt(n.Channel)
	w.putInt(n.Line)
	w.putInt(n.Col)
	w.putUvarint(uint64(len(n.Children)))
	for _, child := range n.Children {
		if err := w.putNode(child, depth+1, nodes); err != nil {
			return err
		}
	}
	return nil
}

type treeReader struct {
	data []byte
	pos  int
}

func (r *treeReader) readUvarint() (uint64, error) {
	v, n := binary.Uvarint(r.data[r.pos:])
	if n <= 0 {
		return 0, errors.New("parse cache varint invalid")
	}
	r.pos += n
	return v, nil
}

func (r *treeReader) readInt() (int, error) {
	v, err := r.readUvarint()
	if err != nil {
		return 0, err
	}
	if v > uint64(math.MaxInt) {
		return 0, errors.New("parse cache int overflow")
	}
	return int(v), nil
}

func (r *treeReader) readString() (string, error) {
	n, err := r.readUvarint()
	if err != nil {
		return "", err
	}
	if n > uint64(len(r.data)-r.pos) {
		return "", errors.New("parse cache string truncated")
	}
	s := string(r.data[r.pos : r.pos+int(n)])
	r.pos += int(n)
	return s, nil
}

func (r *treeReader) readNode(depth int, nodes *int) (*syntax.Node, error) {
	if depth > maxParseCacheDepth {
		return nil, errors.New("parse tree too deep")
	}
	*nodes++
	if *nodes > maxParseCacheNodes {
		return nil, errors.New("parse tree too large")
	}
	n := &syntax.Node{}
	var err error
	var kindInt int
	if kindInt, err = r.readInt(); err != nil {
		return nil, err
	}
	n.Kind = syntax.Kind(kindInt - 2)
	if n.Kind < syntax.KindError || n.Kind >= syntax.KindCount {
		return nil, errors.New("parse cache kind invalid")
	}
	if n.RawRule, err = r.readString(); err != nil {
		return nil, err
	}
	if n.Tok, err = r.readString(); err != nil {
		return nil, err
	}
	var tokTypeInt int
	if tokTypeInt, err = r.readInt(); err != nil {
		return nil, err
	}
	n.TokType = syntax.TokKind(tokTypeInt - 1)
	if n.Channel, err = r.readInt(); err != nil {
		return nil, err
	}
	if n.Line, err = r.readInt(); err != nil {
		return nil, err
	}
	if n.Col, err = r.readInt(); err != nil {
		return nil, err
	}
	count, err := r.readUvarint()
	if err != nil {
		return nil, err
	}
	if count > uint64(maxParseCacheNodes) || count > uint64(len(r.data)-r.pos) {
		return nil, errors.New("parse cache child count invalid")
	}
	if count > 0 {
		n.Children = make([]*syntax.Node, 0, int(count))
		for i := uint64(0); i < count; i++ {
			child, err := r.readNode(depth+1, nodes)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
	}
	return n, nil
}
