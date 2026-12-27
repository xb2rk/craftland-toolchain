package incremental

// Machine-local L2 per-graph cache. It is keyed by the compiler/allocator
// version, the full symbol/interface digest (declarations, EditorGen,
// toolchain, dialect features, roles and element witnesses), the graph path
// and the graph source digest. A logic-only body/comment edit changes only
// the edited graph's source digest, so unchanged graphs can reuse their
// canonical blob, manifest row and fact table while the edited graph is
// re-lowered. Anything that changes the symbol interface misses every key
// and falls back to a full compile fail-closed.
//
// Entries are private to the compiler, checksummed with SHA-256 and never
// participate in BundleIdentity. Corrupt entries are removed and treated as
// misses.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync/atomic"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/blobcodec"
	"craftland/compiler/internal/emit"
)

// GraphMagic and GraphFormat are the L2 disk entry framing values,
// exported for cache tests that craft corrupted entries.
const (
	GraphMagic  = "FCL2GRF"
	GraphFormat = uint8(2)
)

const (
	l2GraphMagic    = GraphMagic
	l2GraphFormat   = GraphFormat
	maxL2GraphBytes = 256 << 20
)

type GraphEntry = emit.GraphCacheEntry

type GraphStats struct {
	Hits    int64
	Misses  int64
	Corrupt int64
	Stores  int64
}

type GraphCache struct {
	disk    *blobcodec.DiskCache
	hits    atomic.Int64
	misses  atomic.Int64
	corrupt atomic.Int64
	stores  atomic.Int64
}

func OpenGraphCache(parseCache *ParseCache) *GraphCache {
	disk := parseCache.Sub("_graphs")
	if disk == nil {
		return nil
	}
	return &GraphCache{disk: disk}
}

func (c *GraphCache) Stats() GraphStats {
	if c == nil {
		return GraphStats{}
	}
	return GraphStats{
		Hits:    c.hits.Load(),
		Misses:  c.misses.Load(),
		Corrupt: c.corrupt.Load(),
		Stores:  c.stores.Load(),
	}
}

// GraphStats returns the cache counters in the emit-facing shape
// (emit.GraphCache implementation).
func (c *GraphCache) GraphStats() emit.GraphCacheStats {
	s := c.Stats()
	return emit.GraphCacheStats{Hits: s.Hits, Misses: s.Misses, Corrupt: s.Corrupt, Stores: s.Stores}
}

func (c *GraphCache) LoadGraph(key, file, sourceDigest, interfaceDigest string) (*GraphEntry, bool) {
	if c == nil {
		return nil, false
	}
	data, err := c.disk.Get(key)
	if err != nil {
		if !os.IsNotExist(err) {
			c.corrupt.Add(1)
		}
		c.misses.Add(1)
		return nil, false
	}
	payload, err := blobcodec.DecodeDiskEntry(l2GraphMagic, l2GraphFormat, data, key)
	if err != nil {
		c.disk.Remove(key)
		c.corrupt.Add(1)
		c.misses.Add(1)
		return nil, false
	}
	entry, err := DecodeGraphEntry(payload)
	if err != nil || entry.File != file || entry.SourceDigest != sourceDigest ||
		entry.InterfaceDigest != interfaceDigest || len(entry.GraphBytes) == 0 || len(entry.GraphBytes) > maxL2GraphBytes {
		c.disk.Remove(key)
		c.corrupt.Add(1)
		c.misses.Add(1)
		return nil, false
	}
	c.hits.Add(1)
	return entry, true
}

func (c *GraphCache) invalidate(key string) {
	if c == nil {
		return
	}
	c.disk.Remove(key)
	c.corrupt.Add(1)
}

// reject converts an optimistic load hit into a miss after semantic
// validation failed. The corrupt entry is removed; the caller lowers normally.
func (c *GraphCache) RejectGraph(key string) {
	if c == nil {
		return
	}
	c.hits.Add(-1)
	c.misses.Add(1)
	c.invalidate(key)
}

func (c *GraphCache) StoreGraph(key string, entry *GraphEntry) bool {
	if c == nil || entry == nil {
		return false
	}
	payload, err := EncodeGraphEntry(entry)
	if err != nil || len(payload) > maxL2GraphBytes {
		return false
	}
	data := blobcodec.EncodeDiskEntry(l2GraphMagic, l2GraphFormat, key, payload)
	if !c.disk.Put(key, data) {
		return false
	}
	c.stores.Add(1)
	return true
}

func EncodeGraphEntry(e *GraphEntry) ([]byte, error) {
	if e == nil || e.File == "" || e.SourceDigest == "" || e.GraphBytes == nil || e.Facts == nil {
		return nil, errors.New("incomplete L2 graph entry")
	}
	var w blobcodec.Writer
	w.PutString(e.File)
	w.PutString(e.SourceDigest)
	w.PutString(e.InterfaceDigest)
	w.PutBytes(e.GraphBytes)
	putDependencyRow(&w, e.Row)
	if err := putGraphFacts(&w, e.Facts); err != nil {
		return nil, err
	}
	derived := append([]alloc.DerivedType(nil), e.Derived...)
	sort.Slice(derived, func(i, j int) bool {
		if derived[i].Key != derived[j].Key {
			return derived[i].Key < derived[j].Key
		}
		return derived[i].ID < derived[j].ID
	})
	w.PutCount(len(derived), derived == nil)
	for _, t := range derived {
		w.PutString(t.Key)
		w.PutString(t.Kind)
		w.PutUvarint(t.ID)
		putUint64Slice(&w, t.Parts)
	}
	return w.Buf, nil
}

func DecodeGraphEntry(data []byte) (*GraphEntry, error) {
	r := &blobcodec.Reader{Data: data}
	entry := &GraphEntry{}
	var err error
	if entry.File, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.SourceDigest, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.InterfaceDigest, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.GraphBytes, err = r.ReadBytes(); err != nil {
		return nil, err
	}
	if entry.Row, err = readDependencyRow(r); err != nil {
		return nil, err
	}
	if entry.Facts, err = readGraphFacts(r); err != nil {
		return nil, err
	}
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		entry.Derived = nil
	} else {
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("L2 graph derived list invalid")
		}
		entry.Derived = make([]alloc.DerivedType, n)
		for i := range entry.Derived {
			t := &entry.Derived[i]
			if t.Key, err = r.ReadString(); err != nil {
				return nil, err
			}
			if t.Kind, err = r.ReadString(); err != nil {
				return nil, err
			}
			if t.ID, err = r.ReadUvarint(); err != nil {
				return nil, err
			}
			if t.Parts, err = readUint64Slice(r); err != nil {
				return nil, err
			}
		}
	}
	if r.Pos != len(r.Data) {
		return nil, errors.New("L2 graph cache trailing data")
	}
	return entry, nil
}

func putUint64Slice(w *blobcodec.Writer, values []uint64) {
	w.PutCount(len(values), values == nil)
	for _, v := range values {
		w.PutUvarint(v)
	}
}

func readUint64Slice(r *blobcodec.Reader) ([]uint64, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache uint64 slice invalid")
	}
	out := make([]uint64, n)
	for i := range out {
		if out[i], err = r.ReadUvarint(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func putDependencyRow(w *blobcodec.Writer, row emit.DependencyRow) {
	w.PutStringSlice(row.Scripts)
	putUint64Slice(w, row.ComponentItems)
	putUint64Slice(w, row.EnumItems)
	putUint64Slice(w, row.EventItems)
	w.PutCount(len(row.PartialPropItems), row.PartialPropItems == nil)
	for _, key := range blobcodec.SortedKeys(row.PartialPropItems) {
		w.PutString(key)
		putUint64Slice(w, row.PartialPropItems[key])
	}
}

func readDependencyRow(r *blobcodec.Reader) (emit.DependencyRow, error) {
	var row emit.DependencyRow
	var err error
	if row.Scripts, err = r.ReadStringSlice(); err != nil {
		return row, err
	}
	if row.ComponentItems, err = readUint64Slice(r); err != nil {
		return row, err
	}
	if row.EnumItems, err = readUint64Slice(r); err != nil {
		return row, err
	}
	if row.EventItems, err = readUint64Slice(r); err != nil {
		return row, err
	}
	n, isNil, err := r.ReadCount()
	if err != nil {
		return row, err
	}
	if isNil {
		row.PartialPropItems = nil
		return row, nil
	}
	if n > len(r.Data)-r.Pos {
		return row, errors.New("cache partial property map invalid")
	}
	row.PartialPropItems = make(map[string][]uint64, n)
	for range n {
		key, err := r.ReadString()
		if err != nil {
			return row, err
		}
		ids, err := readUint64Slice(r)
		if err != nil {
			return row, err
		}
		row.PartialPropItems[key] = ids
	}
	return row, nil
}

func putUint64BoolMap(w *blobcodec.Writer, values map[uint64]bool) {
	w.PutCount(len(values), values == nil)
	keys := make([]uint64, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, key := range keys {
		w.PutUvarint(key)
		w.PutBool(values[key])
	}
}

func readUint64BoolMap(r *blobcodec.Reader) (map[uint64]bool, error) {
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.Data)-r.Pos {
		return nil, errors.New("cache uint64 bool map invalid")
	}
	out := make(map[uint64]bool, n)
	for range n {
		key, err := r.ReadUvarint()
		if err != nil {
			return nil, err
		}
		value, err := r.ReadBool()
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

func putGraphFacts(w *blobcodec.Writer, f *alloc.Facts) error {
	if f == nil {
		return errors.New("nil graph facts")
	}
	putUint64BoolMap(w, f.Enums)
	putUint64BoolMap(w, f.Events)
	putUint64BoolMap(w, f.Components)
	// Elements map enum storage ID -> set of int64/string values. Values are
	// encoded independently so sorting is total and independent of Go types.
	w.PutCount(len(f.Elements), f.Elements == nil)
	elementIDs := make([]uint64, 0, len(f.Elements))
	for id := range f.Elements {
		elementIDs = append(elementIDs, id)
	}
	sort.Slice(elementIDs, func(i, j int) bool { return elementIDs[i] < elementIDs[j] })
	for _, id := range elementIDs {
		var values [][]byte
		for value, present := range f.Elements[id] {
			if !present {
				continue
			}
			var vw blobcodec.Writer
			switch typed := value.(type) {
			case int64:
				vw.PutUvarint(0)
				vw.PutUvarint(uint64(typed))
			case string:
				vw.PutUvarint(1)
				vw.PutString(typed)
			case bool:
				vw.PutUvarint(2)
				vw.PutBool(typed)
			default:
				return fmt.Errorf("unsupported element value type %T", value)
			}
			values = append(values, vw.Buf)
		}
		sort.Slice(values, func(i, j int) bool { return bytes.Compare(values[i], values[j]) < 0 })
		w.PutUvarint(id)
		w.PutCount(len(values), values == nil)
		for _, value := range values {
			w.PutBytes(value)
		}
	}
	props := make([]alloc.BoundProperty, 0, len(f.Properties))
	for p, present := range f.Properties {
		if present {
			props = append(props, p)
		}
	}
	sort.Slice(props, func(i, j int) bool {
		if props[i].Owner != props[j].Owner {
			return props[i].Owner < props[j].Owner
		}
		return props[i].ID < props[j].ID
	})
	w.PutCount(len(props), f.Properties == nil)
	for _, p := range props {
		w.PutUvarint(p.Owner)
		w.PutUvarint(p.ID)
	}
	return nil
}

func readGraphFacts(r *blobcodec.Reader) (*alloc.Facts, error) {
	f := alloc.NewFacts()
	var err error
	if f.Enums, err = readUint64BoolMap(r); err != nil {
		return nil, err
	}
	if f.Events, err = readUint64BoolMap(r); err != nil {
		return nil, err
	}
	if f.Components, err = readUint64BoolMap(r); err != nil {
		return nil, err
	}
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		f.Elements = nil
	} else {
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("cache element map invalid")
		}
		f.Elements = make(map[uint64]map[any]bool, n)
		for range n {
			id, err := r.ReadUvarint()
			if err != nil {
				return nil, err
			}
			count, isNil, err := r.ReadCount()
			if err != nil {
				return nil, err
			}
			values := map[any]bool{}
			if !isNil {
				if count > len(r.Data)-r.Pos {
					return nil, errors.New("cache element values invalid")
				}
				for range count {
					raw, err := r.ReadBytes()
					if err != nil {
						return nil, err
					}
					vr := &blobcodec.Reader{Data: raw}
					tag, err := vr.ReadUvarint()
					if err != nil {
						return nil, err
					}
					var value any
					switch tag {
					case 0:
						rawInt, err := vr.ReadUvarint()
						if err != nil {
							return nil, err
						}
						value = int64(rawInt)
					case 1:
						str, err := vr.ReadString()
						if err != nil {
							return nil, err
						}
						value = str
					case 2:
						b, err := vr.ReadBool()
						if err != nil {
							return nil, err
						}
						value = b
					default:
						return nil, errors.New("cache element value tag invalid")
					}
					if vr.Pos != len(vr.Data) {
						return nil, errors.New("cache element value trailing data")
					}
					values[value] = true
				}
			}
			f.Elements[id] = values
		}
	}
	props, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		f.Properties = nil
		return f, nil
	}
	if props > len(r.Data)-r.Pos {
		return nil, errors.New("cache property fact list invalid")
	}
	f.Properties = make(map[alloc.BoundProperty]bool, props)
	for range props {
		owner, err := r.ReadUvarint()
		if err != nil {
			return nil, err
		}
		id, err := r.ReadUvarint()
		if err != nil {
			return nil, err
		}
		f.Properties[alloc.BoundProperty{Owner: owner, ID: id}] = true
	}
	return f, nil
}
