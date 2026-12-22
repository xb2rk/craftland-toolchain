// Package blobcodec provides the binary framing and node/index codecs
// shared by the machine-local caches (L1 parse, L2 graph, builtin and
// EditorGen disk payloads). It is a leaf below syntax: formats are
// private to the compiler, every entry carries magic/version framing
// in its owner cache, and corrupt payloads fail closed at decode.
//
// Writer and Reader own varint/string/map framing and the pre-ID tree
// and index encodings (Param/Member/Decl/FileIndex). Callers own the
// nodes counter threaded through PutNode/ReadNode and the entry
// framing (magic, format byte, SHA-256) around each payload. Formats
// bump with no migration readers (D-048).
package blobcodec

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"

	"craftland/compiler/internal/syntax"
)

// MaxNodes and MaxDepth bound tree/index decoding (fail-closed on
// corrupt or hostile payloads).
const (
	MaxNodes = 5_000_000
	MaxDepth = 4096
)

// SortedKeys returns the sorted keys of m, the canonical map order for
// every encoded map.
func SortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func (w *Writer) PutBool(v bool) {
	if v {
		w.PutUvarint(1)
	} else {
		w.PutUvarint(0)
	}
}

func (w *Writer) PutInt64(v int64) {
	w.PutUvarint(uint64(v))
}

func (w *Writer) PutCount(n int, isNil bool) {
	if isNil {
		w.PutUvarint(0)
		return
	}
	w.PutUvarint(uint64(n) + 1)
}

func (w *Writer) PutStringSlice(ss []string) {
	w.PutCount(len(ss), ss == nil)
	for _, s := range ss {
		w.PutString(s)
	}
}

func (w *Writer) PutStringMap(m map[string]uint64) error {
	return PutStringValues(w, m, func(v uint64) error {
		w.PutUvarint(v)
		return nil
	})
}

func PutStringValues[V any](w *Writer, m map[string]V, putVal func(V) error) error {
	if m == nil {
		w.PutUvarint(0)
		return nil
	}
	w.PutUvarint(uint64(len(m)) + 1)
	for _, k := range SortedKeys(m) {
		w.PutString(k)
		if err := putVal(m[k]); err != nil {
			return err
		}
	}
	return nil
}

func ReadStringValues[V any](r *Reader, readVal func() (V, error)) (map[string]V, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[string]V, n)
	for range n {
		key, err := r.ReadString()
		if err != nil {
			return nil, err
		}
		val, err := readVal()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

// SortedUint64Keys returns the sorted keys of m.
func SortedUint64Keys[V any](m map[uint64]V) []uint64 {
	keys := make([]uint64, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func PutUint64Values[V any](w *Writer, m map[uint64]V, putVal func(uint64, V) error) error {
	if m == nil {
		w.PutUvarint(0)
		return nil
	}
	w.PutUvarint(uint64(len(m)) + 1)
	for _, k := range SortedUint64Keys(m) {
		w.PutUvarint(k)
		if err := putVal(k, m[k]); err != nil {
			return err
		}
	}
	return nil
}

func ReadUint64Values[V any](r *Reader, readVal func() (V, error)) (map[uint64]V, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[uint64]V, n)
	for range n {
		key, err := r.ReadUvarint()
		if err != nil {
			return nil, err
		}
		val, err := readVal()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func (w *Writer) PutBoolMap(m map[string]bool) error {
	return PutStringValues(w, m, func(v bool) error {
		w.PutBool(v)
		return nil
	})
}

func (r *Reader) ReadBoolMap() (map[string]bool, error) {
	return ReadStringValues(r, r.ReadBool)
}

func (w *Writer) PutStringListMap(m map[string][]string) error {
	return PutStringValues(w, m, func(v []string) error {
		w.PutStringSlice(v)
		return nil
	})
}

func (r *Reader) ReadStringListMap() (map[string][]string, error) {
	return ReadStringValues(r, r.ReadStringSlice)
}

func (w *Writer) PutStringStringMap(m map[string]string) error {
	return PutStringValues(w, m, func(v string) error {
		w.PutString(v)
		return nil
	})
}

func (r *Reader) ReadStringStringMap() (map[string]string, error) {
	return ReadStringValues(r, r.ReadString)
}

func (w *Writer) PutBytes(b []byte) {
	w.PutCount(len(b), b == nil)
	w.Buf = append(w.Buf, b...)
}

func (r *Reader) ReadBytes() ([]byte, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache bytes truncated")
	}
	out := make([]byte, n)
	copy(out, r.Data[r.Pos:r.Pos+n])
	r.Pos += n
	return out, nil
}

func (w *Writer) PutMaybeNode(n *syntax.Node, nodes *int) error {
	if n == nil {
		w.PutUvarint(0)
		return nil
	}
	w.PutUvarint(1)
	return w.PutNode(n, 0, nodes)
}

func (r *Reader) ReadBool() (bool, error) {
	v, err := r.ReadUvarint()
	if err != nil {
		return false, err
	}
	switch v {
	case 0:
		return false, nil
	case 1:
		return true, nil
	default:
		return false, errors.New("cache bool invalid")
	}
}

func (r *Reader) ReadInt64() (int64, error) {
	v, err := r.ReadUvarint()
	if err != nil {
		return 0, err
	}
	return int64(v), nil
}

func (r *Reader) ReadCount() (int, bool, error) {
	v, err := r.ReadUvarint()
	if err != nil {
		return 0, false, err
	}
	if v == 0 {
		return 0, true, nil
	}
	n := v - 1
	if n > uint64(MaxNodes) {
		return 0, false, errors.New("cache slice too large")
	}
	return int(n), false, nil
}

func (r *Reader) ReadStringSlice() ([]string, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache string slice invalid")
	}
	out := make([]string, n)
	for i := range out {
		if out[i], err = r.ReadString(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (r *Reader) ReadStringMap() (map[string]uint64, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache map invalid")
	}
	out := make(map[string]uint64, n)
	for range n {
		key, err := r.ReadString()
		if err != nil {
			return nil, err
		}
		val, err := r.ReadUvarint()
		if err != nil {
			return nil, err
		}
		out[key] = val
	}
	return out, nil
}

func (r *Reader) ReadMaybeNode(nodes *int) (*syntax.Node, error) {
	flag, err := r.ReadUvarint()
	if err != nil {
		return nil, err
	}
	switch flag {
	case 0:
		return nil, nil
	case 1:
		return r.ReadNode(0, nodes)
	default:
		return nil, errors.New("cache node flag invalid")
	}
}

type Writer struct {
	Buf []byte
}

func (w *Writer) PutUvarint(v uint64) {
	var scratch [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(scratch[:], v)
	w.Buf = append(w.Buf, scratch[:n]...)
}

func (w *Writer) PutInt(v int) {
	if v < 0 {
		// Parser-produced fields are non-negative; clamp to keep the format
		// simple while never emitting invalid negative varints.
		v = 0
	}
	w.PutUvarint(uint64(v))
}

func (w *Writer) PutString(s string) {
	w.PutUvarint(uint64(len(s)))
	w.Buf = append(w.Buf, s...)
}

func (w *Writer) PutNode(n *syntax.Node, depth int, nodes *int) error {
	if n == nil {
		return errors.New("nil parse tree node")
	}
	if depth > MaxDepth {
		return errors.New("parse tree too deep")
	}
	*nodes++
	if *nodes > MaxNodes {
		return errors.New("parse tree too large")
	}
	// Kind is biased by +2 (KindError=-2, KindNone=-1, rules >= 0) and
	// TokType by +1 (EOF=-1) because putInt only emits unsigned varints.
	w.PutInt(int(n.Kind) + 2)
	w.PutString(n.RawRule)
	w.PutString(n.Tok)
	w.PutInt(int(n.TokType) + 1)
	w.PutInt(n.Channel)
	w.PutInt(n.Line)
	w.PutInt(n.Col)
	w.PutUvarint(uint64(len(n.Children)))
	for _, child := range n.Children {
		if err := w.PutNode(child, depth+1, nodes); err != nil {
			return err
		}
	}
	return nil
}

type Reader struct {
	Data []byte
	Pos  int
}

func (r *Reader) ReadUvarint() (uint64, error) {
	v, n := binary.Uvarint(r.Data[r.Pos:])
	if n <= 0 {
		return 0, errors.New("parse cache varint invalid")
	}
	r.Pos += n
	return v, nil
}

func (r *Reader) ReadInt() (int, error) {
	v, err := r.ReadUvarint()
	if err != nil {
		return 0, err
	}
	if v > uint64(math.MaxInt) {
		return 0, errors.New("parse cache int overflow")
	}
	return int(v), nil
}

func (r *Reader) ReadString() (string, error) {
	n, err := r.ReadUvarint()
	if err != nil {
		return "", err
	}
	if n > uint64(len(r.Data)-r.Pos) {
		return "", errors.New("parse cache string truncated")
	}
	s := string(r.Data[r.Pos : r.Pos+int(n)])
	r.Pos += int(n)
	return s, nil
}

func (r *Reader) ReadNode(depth int, nodes *int) (*syntax.Node, error) {
	if depth > MaxDepth {
		return nil, errors.New("parse tree too deep")
	}
	*nodes++
	if *nodes > MaxNodes {
		return nil, errors.New("parse tree too large")
	}
	n := &syntax.Node{}
	var err error
	var kindInt int
	if kindInt, err = r.ReadInt(); err != nil {
		return nil, err
	}
	n.Kind = syntax.Kind(kindInt - 2)
	if n.Kind < syntax.KindError || n.Kind >= syntax.KindCount {
		return nil, errors.New("parse cache kind invalid")
	}
	if n.RawRule, err = r.ReadString(); err != nil {
		return nil, err
	}
	if n.Tok, err = r.ReadString(); err != nil {
		return nil, err
	}
	var tokTypeInt int
	if tokTypeInt, err = r.ReadInt(); err != nil {
		return nil, err
	}
	n.TokType = syntax.TokKind(tokTypeInt - 1)
	if n.Channel, err = r.ReadInt(); err != nil {
		return nil, err
	}
	if n.Line, err = r.ReadInt(); err != nil {
		return nil, err
	}
	if n.Col, err = r.ReadInt(); err != nil {
		return nil, err
	}
	count, err := r.ReadUvarint()
	if err != nil {
		return nil, err
	}
	if count > uint64(MaxNodes) || count > uint64(len(r.Data)-r.Pos) {
		return nil, errors.New("parse cache child count invalid")
	}
	if count > 0 {
		n.Children = make([]*syntax.Node, 0, int(count))
		for i := uint64(0); i < count; i++ {
			child, err := r.ReadNode(depth+1, nodes)
			if err != nil {
				return nil, err
			}
			n.Children = append(n.Children, child)
		}
	}
	return n, nil
}
