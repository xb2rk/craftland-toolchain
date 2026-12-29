package session

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"sort"
	"strconv"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// cacheFormatVersion versions the L3 entry payload format.
const cacheFormatVersion = "l3-bundle-v1"

// l3CacheKey derives the exact-bundle cache key (Phase 9.1b)
// from everything that can change the output bundle: cache and
// allocator format versions, the generation's semantic digest
// (mirror + editor stable tier + library digests — volatile
// editor registrations excluded, DEBT-009), the project
// snapshot digest, and the request shape (mode, manifest,
// platform gate). Roles are not keyed separately: they are a
// pure function of the generation's mirror+libs already inside
// the semantic digest.
func l3CacheKey(req Request, gen *toolchain.Generation) string {
	return blobstore.DiskCacheKey(
		cacheFormatVersion,
		alloc.FormatVersion,
		gen.SemanticDigest.String(),
		snapshotDigest(req.Files),
		strconv.Itoa(int(req.Mode)),
		strconv.FormatBool(req.Manifest),
		strconv.Itoa(int(req.Gate.Context)),
		strconv.FormatBool(req.Gate.Enforce),
		strconv.FormatInt(int64(gen.SeedEff()), 10),
	)
}

// snapshotDigest hashes the project input set independent of
// slice order: sorted paths with per-file digests (computed
// from bytes when the loader left Digest zero).
func snapshotDigest(files []source.File) string {
	sorted := append([]source.File(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	h := sha256.New()
	for _, f := range sorted {
		d := f.Digest
		if d.IsZero() {
			d = sha256.Sum256(f.Bytes)
		}
		fmt.Fprintf(h, "%s\x00%x\x00", f.Path, d)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// oracleTables is the gob-carried half of an L3 entry: the
// same-compile return-class tables parity binds against.
type oracleTables struct {
	Builtin  map[uint64]string
	Declared map[string]string
}

// encodeCacheEntry serializes a finished bundle + oracle into
// one blobstore payload: deterministic length-prefixed file
// archive followed by the gob-encoded oracle tables.
func encodeCacheEntry(bundle assembly.Bundle, oracle returnOracle) ([]byte, error) {
	var buf bytes.Buffer
	putU := func(v uint64) {
		var tmp [binary.MaxVarintLen64]byte
		n := binary.PutUvarint(tmp[:], v)
		buf.Write(tmp[:n])
	}
	names := bundle.Names()
	putU(uint64(len(names)))
	for _, name := range names {
		putU(uint64(len(name)))
		buf.WriteString(name)
		data := bundle.Files[name]
		putU(uint64(len(data)))
		buf.Write(data)
	}
	tables := oracleTables{Builtin: oracle.builtin, Declared: oracle.declared}
	var ob bytes.Buffer
	if err := gob.NewEncoder(&ob).Encode(tables); err != nil {
		return nil, err
	}
	putU(uint64(ob.Len()))
	buf.Write(ob.Bytes())
	return buf.Bytes(), nil
}

func decodeCacheEntry(raw []byte) (assembly.Bundle, returnOracle, error) {
	r := bytes.NewReader(raw)
	getU := func() (uint64, error) {
		v, err := binary.ReadUvarint(r)
		return v, err
	}
	count, err := getU()
	if err != nil {
		return assembly.Bundle{}, returnOracle{}, err
	}
	if count > 1<<20 {
		return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: implausible file count %d", count)
	}
	files := make(map[string][]byte, count)
	for i := uint64(0); i < count; i++ {
		nameLen, err := getU()
		if err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		name := make([]byte, nameLen)
		if _, err := io.ReadFull(r, name); err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		dataLen, err := getU()
		if err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		if dataLen > 1<<31 {
			return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: implausible file size %d", dataLen)
		}
		data := make([]byte, dataLen)
		if _, err := io.ReadFull(r, data); err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		files[string(name)] = data
	}
	oracleLen, err := getU()
	if err != nil {
		return assembly.Bundle{}, returnOracle{}, err
	}
	oracleRaw := make([]byte, oracleLen)
	if _, err := io.ReadFull(r, oracleRaw); err != nil {
		return assembly.Bundle{}, returnOracle{}, err
	}
	var tables oracleTables
	if err := gob.NewDecoder(bytes.NewReader(oracleRaw)).Decode(&tables); err != nil {
		return assembly.Bundle{}, returnOracle{}, err
	}
	oracle := returnOracle{builtin: tables.Builtin, declared: tables.Declared}
	if oracle.builtin == nil {
		oracle.builtin = map[uint64]string{}
	}
	if oracle.declared == nil {
		oracle.declared = map[string]string{}
	}
	return assembly.Bundle{Files: files}, oracle, nil
}
