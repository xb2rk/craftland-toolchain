package session

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"sort"
	"sync"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/blobstore"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// cacheFormatVersion versions the L3 entry payload format.
// v3 stores the bundle as an index blob plus one
// content-addressed blob per output file (dedup across
// entries and projects), each payload gzip-compressed:
// wire data is mostly zero/repetitive bytes (~10x), and
// unchanged files are stored once no matter how many
// compiles produce them.
const cacheFormatVersion = "l3-bundle-v3"

// l2FormatVersion versions per-graph emit cache entries.
const l2FormatVersion = "l2-emit-v1"

// l2AssemblyVersion versions per-assembly emit cache entries.
const l2AssemblyVersion = "l2-assembly-v1"

// maxDecompressedBytes bounds a gunzipped cache payload read.
const maxDecompressedBytes = 512 << 20

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gunzipBytes(raw []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	plain, err := io.ReadAll(io.LimitReader(zr, maxDecompressedBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(plain)) > maxDecompressedBytes {
		return nil, fmt.Errorf("session cache: decompressed payload exceeds bound")
	}
	return plain, nil
}

// l3CacheKey derives the exact-bundle cache key from
// everything that can change the output bundle: cache and
// allocator format versions prepended to the generation's
// IdentityParts (the one shared part list — semantic digest,
// sources digest, mode/manifest/gate, seed — also used by
// backend's BundleIdentity under its own namespace). Roles
// are not keyed separately: they are a pure function of the
// generation's mirror+libs already inside the semantic digest.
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
		// semantic digest by design. Serving a previous
		// session's L3 bundle pairs its registration IDs with
		// the new editorGen and the match fails
		// registration/prefab lookups; renaming the cache dir
		// (forcing a miss) was the manual workaround. Keying
		// the generation token plus the Res suffix makes the
		// first compile of every editor session a miss while
		// within-session hits stay valid. (The suffix itself
		// is normalized away in the token, hence the explicit
		// suffix part; do not rely on random IDs to bust —
		// the stable-ids spec removed that accidental bust.)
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

// fileBlobKey is the content address of one bundle file.
func fileBlobKey(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

// publishCacheEntry stores bundle as an index blob under key
// (the commit point, written last) plus one gzipped blob per
// distinct file content. Files already present are skipped,
// so recompiles of mostly-unchanged projects store only the
// changed files. Best-effort like the old monolith publish:
// callers ignore errors.
func publishCacheEntry(store *blobstore.Store, key string, bundle assembly.Bundle, oracle returnOracle) error {
	var idx bytes.Buffer
	putU := func(v uint64) {
		var tmp [binary.MaxVarintLen64]byte
		n := binary.PutUvarint(tmp[:], v)
		idx.Write(tmp[:n])
	}
	names := bundle.Names()
	putU(uint64(len(names)))
	for _, name := range names {
		data := bundle.Files[name]
		fk := fileBlobKey(data)
		if !store.Has(fk) {
			gz, err := gzipBytes(data)
			if err != nil {
				return err
			}
			if err := store.Put(fk, gz); err != nil {
				return err
			}
		}
		putU(uint64(len(name)))
		idx.WriteString(name)
		idx.WriteString(fk)
		putU(uint64(len(data)))
	}
	tables := oracleTables{Builtin: oracle.builtin, Declared: oracle.declared}
	var ob bytes.Buffer
	if err := gob.NewEncoder(&ob).Encode(tables); err != nil {
		return err
	}
	putU(uint64(ob.Len()))
	idx.Write(ob.Bytes())
	gz, err := gzipBytes(idx.Bytes())
	if err != nil {
		return err
	}
	return store.Put(key, gz)
}

// loadCacheEntry reads the index blob under key and assembles
// the bundle from its per-file blobs. Any missing or corrupt
// piece is an error (the caller falls through to a full
// compile, whose publish re-stores whatever is missing).
func loadCacheEntry(store *blobstore.Store, key string) (assembly.Bundle, returnOracle, error) {
	raw, ok := store.Get(key)
	if !ok {
		return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: entry missing")
	}
	plain, err := gunzipBytes(raw)
	if err != nil {
		return assembly.Bundle{}, returnOracle{}, err
	}
	r := bytes.NewReader(plain)
	getU := func() (uint64, error) {
		return binary.ReadUvarint(r)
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
		nameB := make([]byte, nameLen)
		if _, err := io.ReadFull(r, nameB); err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		fk := make([]byte, 64)
		if _, err := io.ReadFull(r, fk); err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		dataLen, err := getU()
		if err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		if dataLen > 1<<31 {
			return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: implausible file size %d", dataLen)
		}
		fraw, ok := store.Get(string(fk))
		if !ok {
			return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: file blob %s missing", fk)
		}
		data, err := gunzipBytes(fraw)
		if err != nil {
			return assembly.Bundle{}, returnOracle{}, err
		}
		if uint64(len(data)) != dataLen {
			return assembly.Bundle{}, returnOracle{}, fmt.Errorf("session cache: file %s size mismatch", nameB)
		}
		files[string(nameB)] = data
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

// msgEmitCache adapts the blobstore to emit.MsgEmitCache:
// one gzipped blob per file holding [uvarint msgLen | wire
// bytes | gob diags]. Entries are only ever served into the
// exact key the session derived, and a decode failure is a
// miss (fresh emit overwrites).
type msgEmitCache struct{ store *blobstore.Store }

func (g msgEmitCache) Lookup(key string, kind wire.MessageKind) (*wire.Msg, []contract.Diagnostic, bool) {
	raw, ok := g.store.Get(key)
	if !ok {
		return nil, nil, false
	}
	plain, err := gunzipBytes(raw)
	if err != nil {
		return nil, nil, false
	}
	r := bytes.NewReader(plain)
	msgLen, err := binary.ReadUvarint(r)
	if err != nil || msgLen > 1<<31 {
		return nil, nil, false
	}
	msgBytes := make([]byte, msgLen)
	if _, err := io.ReadFull(r, msgBytes); err != nil {
		return nil, nil, false
	}
	msg := wire.DecodeMsg(msgBytes, kind)
	if msg == nil {
		return nil, nil, false
	}
	var diags []contract.Diagnostic
	if err := gob.NewDecoder(r).Decode(&diags); err != nil {
		return nil, nil, false
	}
	return msg, diags, true
}

func (g msgEmitCache) Store(key string, msg *wire.Msg, diags []contract.Diagnostic) {
	if msg == nil {
		return
	}
	enc := wire.EncodeMsg(msg)
	var buf bytes.Buffer
	var tmp [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(tmp[:], uint64(len(enc)))
	buf.Write(tmp[:n])
	buf.Write(enc)
	if err := gob.NewEncoder(&buf).Encode(diags); err != nil {
		return
	}
	gz, err := gzipBytes(buf.Bytes())
	if err != nil {
		return
	}
	_ = g.store.Put(key, gz) // best-effort publish
}

// interfaceDigest hashes the project interface: for every
// file (sorted by path), each declaration's interface slices
// — decorators, names, signatures (incl. defaults), types and
// field initializers — with func/listener bodies cut out. A
// body-only edit leaves the digest unchanged (per-graph emit
// cache hits survive); any signature or initializer change
// busts it (conservative). Slices are taken from AST spans
// over the file source bytes; anon funcs inside initializers
// are included whole (conservative).
func interfaceDigest(files []*ast.File, srcByPath map[string][]byte) string {
	parts := []string{"iface-v1"}
	sorted := slices.Clone(files)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	for _, f := range sorted {
		src := srcByPath[f.Path]
		parts = append(parts, "file:"+f.Path)
		if src == nil {
			parts = append(parts, "nosrc")
			continue
		}
		slice := func(start, end int) {
			if start < 0 {
				start = 0
			}
			if end > len(src) {
				end = len(src)
			}
			if end > start {
				parts = append(parts, string(src[start:end]))
			}
		}
		var walk func(d ast.Decl)
		walk = func(d ast.Decl) {
			switch n := d.(type) {
			case *ast.GraphDecl:
				end := d.Span().EndByte
				for _, m := range n.Body {
					if s := m.Span().StartByte; s < end {
						end = s
					}
				}
				slice(d.Span().StartByte, end)
				for _, m := range n.Body {
					walk(m)
				}
			case *ast.FuncDecl:
				end := d.Span().EndByte
				if n.Body != nil && n.Body.Span().StartByte > d.Span().StartByte && n.Body.Span().StartByte < end {
					end = n.Body.Span().StartByte
				}
				slice(d.Span().StartByte, end)
			case *ast.EventListenerDecl:
				end := d.Span().EndByte
				if n.Body != nil && n.Body.Span().StartByte > d.Span().StartByte && n.Body.Span().StartByte < end {
					end = n.Body.Span().StartByte
				}
				slice(d.Span().StartByte, end)
			default:
				slice(d.Span().StartByte, d.Span().EndByte)
			}
		}
		if f.Graph != nil {
			walk(f.Graph)
		}
		for _, d := range f.HeaderDecls {
			walk(d)
		}
	}
	return blobstore.DiskCacheKey(parts...)
}

// declPosStrings renders the position-sensitive identity
// of every declaration in a file: emit stamps FuncCaller_ID
// (and VarDef IDs) as path:line:col strings, and callers
// embed the *target* func's position — so a line inserted
// above a referenced decl stales its callers' cached
// messages even when signatures are unchanged (probe
// 2027-01-01: PVZ LiveOpsMetrics body edit shifted
// CreditDebugCoins, validate rejected the stale caller).
// The per-file digest over these strings is part of every
// dependent graph's L2 key.
func declPosStrings(f *ast.File) []string {
	display := assembly.DisplayPathFunc()
	pos := func(sp contract.Span) string {
		col := sp.StartCol - 1
		if col < 0 {
			col = 0
		}
		return fmt.Sprintf("%s:%d:%d", display(sp.Path), sp.StartLine, col)
	}
	var out []string
	var walk func(d ast.Decl)
	walk = func(d ast.Decl) {
		out = append(out, pos(d.Span()))
		switch n := d.(type) {
		case *ast.FuncDecl:
			out = append(out, pos(n.NameSpan))
		case *ast.FieldDecl:
			out = append(out, pos(n.NameSpan))
		case *ast.EventListenerDecl:
			out = append(out, pos(n.NameSpan))
		case *ast.FuncHeaderDecl:
			out = append(out, pos(n.NameSpan))
		case *ast.GraphDecl:
			for _, m := range n.Body {
				walk(m)
			}
		}
	}
	if f.Graph != nil {
		walk(f.Graph)
	}
	for _, d := range f.HeaderDecls {
		walk(d)
	}
	return out
}

// posDigestsByFile digests each project file's decl
// positions (see declPosStrings).
func posDigestsByFile(files []*ast.File) map[string]string {
	out := make(map[string]string, len(files))
	for _, f := range files {
		parts := append([]string{"pos-v1", f.Path}, declPosStrings(f)...)
		out[f.Path] = blobstore.DiskCacheKey(parts...)
	}
	return out
}

// emitKeyFuncs builds the per-file emit cache key functions
// function for one compile: keyed by generation digest
// (mirror+libs+editor stable tier, via IdentityParts —
// parts 0 and 6 are the semantic digest and effective
// seed), project interface digest, the graph's own path
// and source hash, format versions, and the same busting
// parts as the L3 key (producer namespace, editor-volatile
// token+suffix, debug). Emit is a pure function of (IR,
// indexes, deps); IR is a pure function of (source,
// interface, generation) — IDs are hash-derived from
// identity strings, never allocation-ordered — so equal
// keys imply byte-equal encoded graphs.
func (p *pipeline) emitKeyFuncs() (graphKey, assemblyKey func(f *ir.File) string) {
	srcByPath := make(map[string][]byte, len(p.req.Files))
	srcHash := make(map[string]string, len(p.req.Files))
	for _, sf := range p.req.Files {
		srcByPath[sf.Path] = sf.Bytes
		sum := sha256.Sum256(sf.Bytes)
		srcHash[sf.Path] = hex.EncodeToString(sum[:])
	}
	iface := interfaceDigest(p.project, srcByPath)
	posDigests := posDigestsByFile(p.project)
	var genParts []string
	if p.gen != nil {
		idp := p.gen.IdentityParts("-", 0, 0, false, false)
		genParts = []string{idp[0], idp[6]}
		if p.gen.Editor != nil {
			genParts = append(genParts,
				"edvolatile:"+p.gen.EditorVolatile,
				"edsuffix:"+p.gen.Editor.ResRegistrationSuffix())
		}
	}
	// Transitive project-import closure per module,
	// memoized: a graph's cached message embeds decl
	// positions from every file it (transitively)
	// imports, so those files' position digests are key
	// parts (see declPosStrings).
	// GraphKey runs on emit's parallel workers: the memo
	// is mutex-guarded (and precomputed below) so lazy
	// fills can never race.
	var closureMu sync.Mutex
	closureMemo := map[string][]string{}
	var closureFor func(mod sema.Module) []string
	closureFor = func(mod sema.Module) []string {
		closureMu.Lock()
		defer closureMu.Unlock()
		if got, ok := closureMemo[mod.Path]; ok {
			return got
		}
		seen := map[string]bool{}
		var out []string
		queue := []sema.Module{mod}
		for len(queue) > 0 {
			m := queue[0]
			queue = queue[1:]
			if p.reg == nil {
				continue
			}
			for _, im := range p.reg.ImportsOf(m) {
				if im.Module.Origin != sema.OriginProject || im.Module.Path == "" || seen[im.Module.Path] {
					continue
				}
				seen[im.Module.Path] = true
				out = append(out, im.Module.Path)
				queue = append(queue, im.Module)
			}
		}
		sort.Strings(out)
		closureMemo[mod.Path] = out
		return out
	}
	if p.reg != nil {
		for _, f := range p.irFiles {
			if f != nil {
				closureFor(p.reg.SourceModule(f.Path))
			}
		}
	}
	debug := p.req.Debug
	ns := p.req.CacheNamespace
	makeKey := func(version string) func(f *ir.File) string {
		return func(f *ir.File) string {
			sh, ok := srcHash[f.Path]
			if !ok {
				return ""
			}
			parts := []string{version, alloc.FormatVersion}
			parts = append(parts, genParts...)
			parts = append(parts, "iface:"+iface, f.Path, sh)
			if p.reg != nil {
				for _, dep := range closureFor(p.reg.SourceModule(f.Path)) {
					parts = append(parts, "pos:"+dep+":"+posDigests[dep])
				}
			}
			if debug {
				parts = append(parts, "debug")
			}
			if ns != "" {
				parts = append(parts, "ns:"+ns)
			}
			return blobstore.DiskCacheKey(parts...)
		}
	}
	return makeKey(l2FormatVersion), makeKey(l2AssemblyVersion)
}
