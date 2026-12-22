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
	wire "craftland/compiler/internal/compwire"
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
	disk    *l1DiskCache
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
	return diskCacheKey(l2GraphCacheVersion, l2AllocatorVersion, interfaceDigest, file, sourceDigest)
}

func (c *l2GraphCache) load(key, file, sourceDigest, interfaceDigest string) (*l2GraphEntry, bool) {
	if c == nil {
		return nil, false
	}
	data, err := c.disk.get(key)
	if err != nil {
		if !os.IsNotExist(err) {
			c.corrupt.Add(1)
		}
		c.misses.Add(1)
		return nil, false
	}
	payload, err := decodeDiskEntry(l2GraphMagic, l2GraphFormat, data, key)
	if err != nil {
		c.disk.remove(key)
		c.corrupt.Add(1)
		c.misses.Add(1)
		return nil, false
	}
	entry, err := decodeL2GraphEntry(payload)
	if err != nil || entry.file != file || entry.sourceDigest != sourceDigest ||
		entry.interfaceDigest != interfaceDigest || len(entry.graphBytes) == 0 || len(entry.graphBytes) > maxL2GraphBytes {
		c.disk.remove(key)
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
	c.disk.remove(key)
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
	data := encodeDiskEntry(l2GraphMagic, l2GraphFormat, key, payload)
	if !c.disk.put(key, data) {
		return false
	}
	c.stores.Add(1)
	return true
}

// decodeL2GraphMessage decodes a cached canonical graph blob and verifies
// that it still carries the expected graph registration identity.
func decodeL2GraphMessage(entry *l2GraphEntry, file string, e *editorSnapshot) (*wire.Msg, error) {
	if entry == nil || len(entry.graphBytes) == 0 {
		return nil, errors.New("empty cached graph")
	}
	g := wire.DecodeMsg(entry.graphBytes, "Graph")
	if g == nil || len(g.U) != 0 {
		return nil, errors.New("invalid cached graph message")
	}
	want, err := e.blobID(file)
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
func l2InterfaceDigest(identity contract.BundleIdentity, e *editorSnapshot, roles map[uint64]operandRole,
	idx *ProjectIndex, alloc *alloc.Allocator, assemblyBytes map[string][]byte) string {
	var w treeWriter
	w.putString(l2GraphCacheVersion)
	w.putString(l2AllocatorVersion)
	for _, s := range []string{
		identity.Producer, identity.ProducerVersion, identity.SchemaVersion, identity.ValidatorVersion,
		identity.DialectID, identity.CompilerHash, identity.LibrariesHash, identity.MirrorHash,
		identity.ProfileHash, identity.RegistryHash, identity.EditorStable, identity.EditorVolatile,
	} {
		w.putString(s)
	}
	w.putUvarint(identity.Seed)
	w.putUvarint(identity.EffectiveSeed)
	w.putBool(identity.Debug)
	w.putBool(identity.Optimize)
	w.putString(identity.EditorGenDigest)
	w.putInt(identity.EditorGenFileCount)
	if e != nil {
		w.putBool(e.contract.TupleAssembly)
		w.putBool(e.contract.EnforcePlatform)
		w.putBool(e.contract.IndexedUpdate)
		for _, name := range sortedKeys(e.files) {
			w.putString(name)
			w.putString(e.files[name])
		}
	}
	if alloc != nil {
		w.putUvarint(alloc.SeedEff)
		for _, key := range sortedKeys(alloc.ElementsTable()) {
			v := alloc.ElementsTable()[key]
			w.putString(key)
			w.putString(v.Name)
			w.putUvarint(uint64(v.Integer))
			w.putString(v.Str)
			w.putBool(v.IsString)
			w.putUvarint(v.LocalType)
		}
		for _, key := range sortedKeys(alloc.ElementStorageTable()) {
			w.putString(key)
			w.putUvarint(alloc.ElementStorageTable()[key])
		}
	}
	roleIDs := make([]uint64, 0, len(roles))
	for id := range roles {
		roleIDs = append(roleIDs, id)
	}
	sort.Slice(roleIDs, func(i, j int) bool { return roleIDs[i] < roleIDs[j] })
	for _, id := range roleIDs {
		role := roles[id]
		w.putUvarint(id)
		w.putString(role.Space)
		w.putInt(role.Position)
	}
	for _, file := range sortedKeys(assemblyBytes) {
		w.putString(file)
		sum := sha256.Sum256(assemblyBytes[file])
		w.putString(hex.EncodeToString(sum[:]))
	}
	if idx != nil {
		for _, file := range idx.Order {
			fi := idx.Files[file]
			w.putString(file)
			if fi == nil {
				w.putBool(false)
				continue
			}
			w.putBool(true)
			w.putString(fi.Path)
			w.putInt(fi.ParseErrs)
			w.putCount(len(fi.Imports), fi.Imports == nil)
			for _, im := range fi.Imports {
				w.putString(im.Alias)
				w.putString(im.Target)
				w.putString(im.Ident)
			}
			w.putCount(len(fi.Decls), fi.Decls == nil)
			for _, d := range fi.Decls {
				w.putString(d.Name)
				w.putString(d.Kind)
				w.putString(d.SigHash)
				w.putString(d.TargetText)
				w.putString(d.NominalBase)
				w.putStringSlice(d.ComponentBases)
				w.putStringSlice(d.AcceptedTypes)
				w.putBool(d.NotNull)
				w.putBool(d.IsStatic)
				w.putString(d.Platform)
				w.putString(d.ElementType)
				w.putCount(len(d.Params), d.Params == nil)
				for _, p := range d.Params {
					w.putString(p.Name)
					w.putString(p.Type)
					w.putBool(p.IsOut)
					w.putInt(p.Line)
					w.putInt(p.Col)
				}
				w.putCount(len(d.Members), d.Members == nil)
				for _, m := range d.Members {
					w.putString(m.Name)
					w.putString(m.Kind)
					w.putString(m.SigHash)
					// m.BodyHash is deliberately excluded: function bodies
					// are the logic-only mutable region.
					w.putString(m.InitHash)
					w.putString(m.InitText)
					w.putString(m.TypeText)
					w.putString(m.Result)
					w.putString(m.Owner)
					w.putBool(m.IsAsync)
					w.putBool(m.ReadOnly)
					w.putString(m.Platform)
					w.putInt(m.Line)
					w.putInt(m.Col)
					w.putCount(len(m.Params), m.Params == nil)
					for _, p := range m.Params {
						w.putString(p.Name)
						w.putString(p.Type)
						w.putBool(p.IsOut)
						w.putInt(p.Line)
						w.putInt(p.Col)
					}
				}
			}
		}
	}
	sum := sha256.Sum256(w.buf)
	return hex.EncodeToString(sum[:])
}

func encodeL2GraphEntry(e *l2GraphEntry) ([]byte, error) {
	if e == nil || e.file == "" || e.sourceDigest == "" || e.graphBytes == nil || e.facts == nil {
		return nil, errors.New("incomplete L2 graph entry")
	}
	var w treeWriter
	w.putString(e.file)
	w.putString(e.sourceDigest)
	w.putString(e.interfaceDigest)
	w.putBytes(e.graphBytes)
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
	w.putCount(len(derived), derived == nil)
	for _, t := range derived {
		w.putString(t.Key)
		w.putString(t.Kind)
		w.putUvarint(t.ID)
		putUint64Slice(&w, t.Parts)
	}
	return w.buf, nil
}

func decodeL2GraphEntry(data []byte) (*l2GraphEntry, error) {
	r := &treeReader{data: data}
	entry := &l2GraphEntry{}
	var err error
	if entry.file, err = r.readString(); err != nil {
		return nil, err
	}
	if entry.sourceDigest, err = r.readString(); err != nil {
		return nil, err
	}
	if entry.interfaceDigest, err = r.readString(); err != nil {
		return nil, err
	}
	if entry.graphBytes, err = r.readBytes(); err != nil {
		return nil, err
	}
	if entry.row, err = readDependencyRow(r); err != nil {
		return nil, err
	}
	if entry.facts, err = readGraphFacts(r); err != nil {
		return nil, err
	}
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		entry.derived = nil
	} else {
		if n > len(r.data)-r.pos {
			return nil, errors.New("L2 graph derived list invalid")
		}
		entry.derived = make([]alloc.DerivedType, n)
		for i := range entry.derived {
			t := &entry.derived[i]
			if t.Key, err = r.readString(); err != nil {
				return nil, err
			}
			if t.Kind, err = r.readString(); err != nil {
				return nil, err
			}
			if t.ID, err = r.readUvarint(); err != nil {
				return nil, err
			}
			if t.Parts, err = readUint64Slice(r); err != nil {
				return nil, err
			}
		}
	}
	if r.pos != len(r.data) {
		return nil, errors.New("L2 graph cache trailing data")
	}
	return entry, nil
}

func putUint64Slice(w *treeWriter, values []uint64) {
	w.putCount(len(values), values == nil)
	for _, v := range values {
		w.putUvarint(v)
	}
}

func readUint64Slice(r *treeReader) ([]uint64, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache uint64 slice invalid")
	}
	out := make([]uint64, n)
	for i := range out {
		if out[i], err = r.readUvarint(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func putDependencyRow(w *treeWriter, row dependencyRow) {
	w.putStringSlice(row.Scripts)
	putUint64Slice(w, row.ComponentItems)
	putUint64Slice(w, row.EnumItems)
	putUint64Slice(w, row.EventItems)
	w.putCount(len(row.PartialPropItems), row.PartialPropItems == nil)
	for _, key := range sortedKeys(row.PartialPropItems) {
		w.putString(key)
		putUint64Slice(w, row.PartialPropItems[key])
	}
}

func readDependencyRow(r *treeReader) (dependencyRow, error) {
	var row dependencyRow
	var err error
	if row.Scripts, err = r.readStringSlice(); err != nil {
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
	n, isNil, err := r.readCount()
	if err != nil {
		return row, err
	}
	if isNil {
		row.PartialPropItems = nil
		return row, nil
	}
	if n > len(r.data)-r.pos {
		return row, errors.New("cache partial property map invalid")
	}
	row.PartialPropItems = make(map[string][]uint64, n)
	for range n {
		key, err := r.readString()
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

func putUint64BoolMap(w *treeWriter, values map[uint64]bool) {
	w.putCount(len(values), values == nil)
	keys := make([]uint64, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, key := range keys {
		w.putUvarint(key)
		w.putBool(values[key])
	}
}

func readUint64BoolMap(r *treeReader) (map[uint64]bool, error) {
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		return nil, nil
	}
	if n > len(r.data)-r.pos {
		return nil, errors.New("cache uint64 bool map invalid")
	}
	out := make(map[uint64]bool, n)
	for range n {
		key, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		value, err := r.readBool()
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

func putGraphFacts(w *treeWriter, f *alloc.Facts) error {
	if f == nil {
		return errors.New("nil graph facts")
	}
	putUint64BoolMap(w, f.Enums)
	putUint64BoolMap(w, f.Events)
	putUint64BoolMap(w, f.Components)
	// Elements map enum storage ID -> set of int64/string values. Values are
	// encoded independently so sorting is total and independent of Go types.
	w.putCount(len(f.Elements), f.Elements == nil)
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
			var vw treeWriter
			switch typed := value.(type) {
			case int64:
				vw.putUvarint(0)
				vw.putUvarint(uint64(typed))
			case string:
				vw.putUvarint(1)
				vw.putString(typed)
			case bool:
				vw.putUvarint(2)
				vw.putBool(typed)
			default:
				return fmt.Errorf("unsupported element value type %T", value)
			}
			values = append(values, vw.buf)
		}
		sort.Slice(values, func(i, j int) bool { return bytes.Compare(values[i], values[j]) < 0 })
		w.putUvarint(id)
		w.putCount(len(values), values == nil)
		for _, value := range values {
			w.putBytes(value)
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
	w.putCount(len(props), f.Properties == nil)
	for _, p := range props {
		w.putUvarint(p.Owner)
		w.putUvarint(p.ID)
	}
	return nil
}

func readGraphFacts(r *treeReader) (*alloc.Facts, error) {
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
	n, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		f.Elements = nil
	} else {
		if n > len(r.data)-r.pos {
			return nil, errors.New("cache element map invalid")
		}
		f.Elements = make(map[uint64]map[any]bool, n)
		for range n {
			id, err := r.readUvarint()
			if err != nil {
				return nil, err
			}
			count, isNil, err := r.readCount()
			if err != nil {
				return nil, err
			}
			values := map[any]bool{}
			if !isNil {
				if count > len(r.data)-r.pos {
					return nil, errors.New("cache element values invalid")
				}
				for range count {
					raw, err := r.readBytes()
					if err != nil {
						return nil, err
					}
					vr := &treeReader{data: raw}
					tag, err := vr.readUvarint()
					if err != nil {
						return nil, err
					}
					var value any
					switch tag {
					case 0:
						rawInt, err := vr.readUvarint()
						if err != nil {
							return nil, err
						}
						value = int64(rawInt)
					case 1:
						str, err := vr.readString()
						if err != nil {
							return nil, err
						}
						value = str
					case 2:
						b, err := vr.readBool()
						if err != nil {
							return nil, err
						}
						value = b
					default:
						return nil, errors.New("cache element value tag invalid")
					}
					if vr.pos != len(vr.data) {
						return nil, errors.New("cache element value trailing data")
					}
					values[value] = true
				}
			}
			f.Elements[id] = values
		}
	}
	props, isNil, err := r.readCount()
	if err != nil {
		return nil, err
	}
	if isNil {
		f.Properties = nil
		return f, nil
	}
	if props > len(r.data)-r.pos {
		return nil, errors.New("cache property fact list invalid")
	}
	f.Properties = make(map[alloc.BoundProperty]bool, props)
	for range props {
		owner, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		id, err := r.readUvarint()
		if err != nil {
			return nil, err
		}
		f.Properties[alloc.BoundProperty{Owner: owner, ID: id}] = true
	}
	return f, nil
}
