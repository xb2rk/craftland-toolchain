package session

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"io"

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
// allocator format versions prepended to the generation's
// IdentityParts (Phase 9.4: the one shared part list — semantic
// digest, sources digest, mode/manifest/gate, seed — also used
// by backend's BundleIdentity under its own namespace). Roles
// are not keyed separately: they are a pure function of the
// generation's mirror+libs already inside the semantic digest.
// The composed parts are byte-identical to the pre-9.4 key, so
// existing cache entries stay valid.
func l3CacheKey(req Request, gen *toolchain.Generation) string {
	parts := append([]string{cacheFormatVersion, alloc.FormatVersion},
		gen.IdentityParts(source.DigestFiles(req.Files), int(req.Mode), int(req.Gate.Context), req.Manifest, req.Gate.Enforce)...)
	if req.Debug {
		// Debug compiles keep log/assert calls (different
		// bytes); keyed only when set so pre-Debug entries
		// stay valid for non-debug requests.
		parts = append(parts, "debug")
	}
	if req.CacheNamespace != "" {
		// Producer namespace (backend ProducerVersion):
		// bumped on every output-affecting compiler change
		// so an upgraded binary can never hit a previous
		// version's bundle. Absent parts keep pre-namespace
		// entries valid for direct session callers.
		parts = append(parts, "ns:"+req.CacheNamespace)
	}
	if gen != nil && gen.Editor != nil {
		// Editor-session bust (live evidence 2026-12-30, PVZ
		// first-launch kicks): compiled output embeds the Res
		// registration suffix (rerolled per editor module
		// load) and volatile enum IDs, both excluded from the
		// semantic digest by design (Phase 11.4). Serving a
		// previous session's L3 bundle pairs its registration
		// IDs with the new editorGen and the match fails
		// registration/prefab lookups; renaming the cache dir
		// (forcing a miss) was the manual workaround. Keying
		// the generation token plus the Res suffix makes the
		// first compile of every editor session a miss while
		// within-session hits stay valid. Mirrors V1, whose
		// identity carried EditorVolatile — V1 was only
		// accidentally safe because stock-random ERes IDs
		// busted its token every regen (the suffix itself is
		// normalized away in the token, hence the explicit
		// suffix part); our stable-ids spec removed that
		// accidental bust.
		parts = append(parts, "edvolatile:"+gen.EditorVolatile, "edsuffix:"+gen.Editor.ResRegistrationSuffix())
	}
	return blobstore.DiskCacheKey(parts...)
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
