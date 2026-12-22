package compiler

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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"sort"
	"sync/atomic"

	"craftland/compiler/contract"
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/blobcodec"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

const (
	l2GraphMagic        = "FCL2GRF"
	l2GraphFormat       = uint8(2)
	l2GraphCacheVersion = "fcg-l2-graph-v2"
	l2AllocatorVersion  = "stable-id-v1"
	maxL2GraphBytes     = 256 << 20
)

type l2GraphEntry struct {
	file            string
	sourceDigest    string
	interfaceDigest string
	graphBytes      []byte
	row             dependencyRow
	facts           *alloc.Facts
	derived         []alloc.DerivedType
}

type l2GraphCacheStats struct {
	Hits    int64
	Misses  int64
	Corrupt int64
	Stores  int64
}

type l2GraphCache struct {
	disk    *blobcodec.DiskCache
	hits    atomic.Int64
	misses  atomic.Int64
	corrupt atomic.Int64
	stores  atomic.Int64
}

func openL2GraphCache(parseCache *l1ParseCache) *l2GraphCache {
	disk := parseCache.sub("_graphs")
	if disk == nil {
		return nil
	}
	return &l2GraphCache{disk: disk}
}

func (c *l2GraphCache) stats() l2GraphCacheStats {
	if c == nil {
		return l2GraphCacheStats{}
	}
	return l2GraphCacheStats{
		Hits:    c.hits.Load(),
		Misses:  c.misses.Load(),
		Corrupt: c.corrupt.Load(),
		Stores:  c.stores.Load(),
	}
}

func l2GraphCacheKey(interfaceDigest, file, sourceDigest string) string {
	return blobcodec.DiskCacheKey(l2GraphCacheVersion, l2AllocatorVersion, interfaceDigest, file, sourceDigest)
}

func (c *l2GraphCache) load(key, file, sourceDigest, interfaceDigest string) (*l2GraphEntry, bool) {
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
	entry, err := decodeL2GraphEntry(payload)
	if err != nil || entry.file != file || entry.sourceDigest != sourceDigest ||
		entry.interfaceDigest != interfaceDigest || len(entry.graphBytes) == 0 || len(entry.graphBytes) > maxL2GraphBytes {
		c.disk.Remove(key)
		c.corrupt.Add(1)
		c.misses.Add(1)
		return nil, false
	}
	c.hits.Add(1)
	return entry, true
}

func (c *l2GraphCache) invalidate(key string) {
	if c == nil {
		return
	}
	c.disk.Remove(key)
	c.corrupt.Add(1)
}

// reject converts an optimistic load hit into a miss after semantic
// validation failed. The corrupt entry is removed; the caller lowers normally.
func (c *l2GraphCache) reject(key string) {
	if c == nil {
		return
	}
	c.hits.Add(-1)
	c.misses.Add(1)
	c.invalidate(key)
}

func (c *l2GraphCache) store(key string, entry *l2GraphEntry) bool {
	if c == nil || entry == nil {
		return false
	}
	payload, err := encodeL2GraphEntry(entry)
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

// decodeL2GraphMessage decodes a cached canonical graph blob and verifies
// that it still carries the expected graph registration identity.
func decodeL2GraphMessage(entry *l2GraphEntry, file string, e *loader.EditorSnapshot) (*wire.Msg, error) {
	if entry == nil || len(entry.graphBytes) == 0 {
		return nil, errors.New("empty cached graph")
	}
	g := wire.DecodeMsg(entry.graphBytes, "Graph")
	if g == nil || len(g.U) != 0 {
		return nil, errors.New("invalid cached graph message")
	}
	want, err := e.BlobID(file)
	if err != nil {
		return nil, err
	}
	if got := wire.MsgStr(g, wire.GraphFieldID); got == "" || got != want {
		return nil, errors.New("cached graph identity mismatch")
	}
	return g, nil
}

// l2InterfaceDigest hashes every input other than graph bodies that can
// affect lowering of an unchanged graph: full build identity minus source
// digests, declarations/signatures/positions, EditorGen and toolchain
// hashes, dialect features, operand roles, element witnesses and generated
// assembly interface bytes. Graph function/event BodyHash values are the
// only excluded declaration field, which is exactly the logic-only boundary.
func l2InterfaceDigest(identity contract.BundleIdentity, e *loader.EditorSnapshot, roles map[uint64]operandRole,
	idx *ProjectIndex, alloc *alloc.Allocator, assemblyBytes map[string][]byte) string {
	var w blobcodec.Writer
	w.PutString(l2GraphCacheVersion)
	w.PutString(l2AllocatorVersion)
	for _, s := range []string{
		identity.Producer, identity.ProducerVersion, identity.SchemaVersion, identity.ValidatorVersion,
		identity.DialectID, identity.CompilerHash, identity.LibrariesHash, identity.MirrorHash,
		identity.ProfileHash, identity.RegistryHash, identity.EditorStable, identity.EditorVolatile,
	} {
		w.PutString(s)
	}
	w.PutUvarint(identity.Seed)
	w.PutUvarint(identity.EffectiveSeed)
	w.PutBool(identity.Debug)
	w.PutBool(identity.Optimize)
	w.PutString(identity.EditorGenDigest)
	w.PutInt(identity.EditorGenFileCount)
	if e != nil {
		w.PutBool(e.Contract.TupleAssembly)
		w.PutBool(e.Contract.EnforcePlatform)
		w.PutBool(e.Contract.IndexedUpdate)
		for _, name := range blobcodec.SortedKeys(e.Files) {
			w.PutString(name)
			w.PutString(e.Files[name])
		}
	}
	if alloc != nil {
		w.PutUvarint(alloc.SeedEff)
		for _, key := range blobcodec.SortedKeys(alloc.ElementsTable()) {
			v := alloc.ElementsTable()[key]
			w.PutString(key)
			w.PutString(v.Name)
			w.PutUvarint(uint64(v.Integer))
			w.PutString(v.Str)
			w.PutBool(v.IsString)
			w.PutUvarint(v.LocalType)
		}
		for _, key := range blobcodec.SortedKeys(alloc.ElementStorageTable()) {
			w.PutString(key)
			w.PutUvarint(alloc.ElementStorageTable()[key])
		}
	}
	roleIDs := make([]uint64, 0, len(roles))
	for id := range roles {
		roleIDs = append(roleIDs, id)
	}
	sort.Slice(roleIDs, func(i, j int) bool { return roleIDs[i] < roleIDs[j] })
	for _, id := range roleIDs {
		role := roles[id]
		w.PutUvarint(id)
		w.PutString(role.Space)
		w.PutInt(role.Position)
	}
	for _, file := range blobcodec.SortedKeys(assemblyBytes) {
		w.PutString(file)
		sum := sha256.Sum256(assemblyBytes[file])
		w.PutString(hex.EncodeToString(sum[:]))
	}
	if idx != nil {
		for _, file := range idx.Order {
			fi := idx.Files[file]
			w.PutString(file)
			if fi == nil {
				w.PutBool(false)
				continue
			}
			w.PutBool(true)
			w.PutString(fi.Path)
			w.PutInt(fi.ParseErrs)
			w.PutCount(len(fi.Imports), fi.Imports == nil)
			for _, im := range fi.Imports {
				w.PutString(im.Alias)
				w.PutString(im.Target)
				w.PutString(im.Ident)
			}
			w.PutCount(len(fi.Decls), fi.Decls == nil)
			for _, d := range fi.Decls {
				w.PutString(d.Name)
				w.PutString(d.Kind)
				w.PutString(d.SigHash)
				w.PutString(d.TargetText)
				w.PutString(d.NominalBase)
				w.PutStringSlice(d.ComponentBases)
				w.PutStringSlice(d.AcceptedTypes)
				w.PutBool(d.NotNull)
				w.PutBool(d.IsStatic)
				w.PutString(d.Platform)
				w.PutString(d.ElementType)
				w.PutCount(len(d.Params), d.Params == nil)
				for _, p := range d.Params {
					w.PutString(p.Name)
					w.PutString(p.Type)
					w.PutBool(p.IsOut)
					w.PutInt(p.Line)
					w.PutInt(p.Col)
				}
				w.PutCount(len(d.Members), d.Members == nil)
				for _, m := range d.Members {
					w.PutString(m.Name)
					w.PutString(m.Kind)
					w.PutString(m.SigHash)
					// m.BodyHash is deliberately excluded: function bodies
					// are the logic-only mutable region.
					w.PutString(m.InitHash)
					w.PutString(m.InitText)
					w.PutString(m.TypeText)
					w.PutString(m.Result)
					w.PutString(m.Owner)
					w.PutBool(m.IsAsync)
					w.PutBool(m.ReadOnly)
					w.PutString(m.Platform)
					w.PutInt(m.Line)
					w.PutInt(m.Col)
					w.PutCount(len(m.Params), m.Params == nil)
					for _, p := range m.Params {
						w.PutString(p.Name)
						w.PutString(p.Type)
						w.PutBool(p.IsOut)
						w.PutInt(p.Line)
						w.PutInt(p.Col)
					}
				}
			}
		}
	}
	sum := sha256.Sum256(w.Buf)
	return hex.EncodeToString(sum[:])
}

func encodeL2GraphEntry(e *l2GraphEntry) ([]byte, error) {
	if e == nil || e.file == "" || e.sourceDigest == "" || e.graphBytes == nil || e.facts == nil {
		return nil, errors.New("incomplete L2 graph entry")
	}
	var w blobcodec.Writer
	w.PutString(e.file)
	w.PutString(e.sourceDigest)
	w.PutString(e.interfaceDigest)
	w.PutBytes(e.graphBytes)
	putDependencyRow(&w, e.row)
	if err := putGraphFacts(&w, e.facts); err != nil {
		return nil, err
	}
	derived := append([]alloc.DerivedType(nil), e.derived...)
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

func decodeL2GraphEntry(data []byte) (*l2GraphEntry, error) {
	r := &blobcodec.Reader{Data: data}
	entry := &l2GraphEntry{}
	var err error
	if entry.file, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.sourceDigest, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.interfaceDigest, err = r.ReadString(); err != nil {
		return nil, err
	}
	if entry.graphBytes, err = r.ReadBytes(); err != nil {
		return nil, err
	}
	if entry.row, err = readDependencyRow(r); err != nil {
		return nil, err
	}
	if entry.facts, err = readGraphFacts(r); err != nil {
		return nil, err
	}
	n, isNil, err := r.ReadCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		entry.derived = nil
	} else {
		if n > len(r.Data)-r.Pos {
			return nil, errors.New("L2 graph derived list invalid")
		}
		entry.derived = make([]alloc.DerivedType, n)
		for i := range entry.derived {
			t := &entry.derived[i]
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

func putDependencyRow(w *blobcodec.Writer, row dependencyRow) {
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

func readDependencyRow(r *blobcodec.Reader) (dependencyRow, error) {
	var row dependencyRow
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
