package toolchain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/source"
)

// Options is everything Load needs. Sources is required: EditorGen
// bytes must already have been read exactly once by source.Manager —
// toolchain never re-reads them, which is what makes the single-read
// invariant hold end to end.
type Options struct {
	Cfg      config.Config
	Sources  *source.Manager
	Registry *dialect.Registry // nil => embedded default registry
	Workers  int               // 0 => config.DefaultWorkers()
}

// Load harvests the pinned generation for cfg. Toolchain files are
// read exactly once (library reads fan out over Workers goroutines
// into indexed slots, then merge in sorted-path order, so results
// never depend on scheduling). EditorGen files are not read at all:
// they come from the already-loaded Manager.
func Load(ctx context.Context, opts Options) (*Generation, error) {
	return load(ctx, opts, func(path string) (io.ReadCloser, error) { return os.Open(path) })
}

// fileOpener is the single disk seam for toolchain reads. Tests wrap
// it to count opens and prove the one-read invariant; production
// uses os.Open via Load.
type fileOpener func(path string) (io.ReadCloser, error)

func load(ctx context.Context, opts Options, open fileOpener) (*Generation, error) {
	cfg := opts.Cfg
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if opts.Sources == nil {
		return nil, fmt.Errorf("toolchain: source manager required (EditorGen bytes must be read once, upstream)")
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = config.DefaultWorkers()
	}
	if workers < 1 {
		workers = 1
	}
	ld := &loader{open: open, workers: workers}

	// 1. Hash the stock executable by streaming (never materialize
	//    the whole binary in memory for a digest).
	compilerHash, err := ld.hashFile(ctx, cfg.CompilerPath)
	if err != nil {
		return nil, fmt.Errorf("toolchain: hash compiler: %w", err)
	}

	// 2. Discover + read every .fcc library exactly once, in parallel.
	libPaths, err := discoverLibraries(cfg.ToolchainDir)
	if err != nil {
		return nil, err
	}
	libraries, librariesHash, err := ld.readLibraries(ctx, cfg.ToolchainDir, libPaths)
	if err != nil {
		return nil, err
	}

	// 3. Mirror + meta type map. Mirror bytes are hashed then parsed;
	//    meta bytes are hashed only (content is consumed by later
	//    stages through its pinned hash until they need the values).
	mirrorBytes, err := ld.readAll(ctx, filepath.Join(cfg.ToolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		return nil, fmt.Errorf("toolchain: read mirror: %w", err)
	}
	mirrorHash := shaHexBytes(mirrorBytes)
	metaHash := ""
	metaBytes, err := ld.readAll(ctx, filepath.Join(cfg.ToolchainDir, "UGCMetaTypeMap.bytes"))
	switch {
	case err == nil:
		metaHash = shaHexBytes(metaBytes)
	case os.IsNotExist(err):
		// Optional in some generations; the descriptor pin decides
		// whether absence is acceptable (hash equality below).
	default:
		return nil, fmt.Errorf("toolchain: read meta type map: %w", err)
	}
	hashes := dialect.ToolchainHashes{
		Compiler:    compilerHash,
		Libraries:   librariesHash,
		Mirror:      mirrorHash,
		MetaTypeMap: metaHash,
	}

	// 4. Resolve exactly one reviewed descriptor for these hashes.
	registry := opts.Registry
	if registry == nil {
		registry, err = dialect.DefaultRegistry()
		if err != nil {
			return nil, err
		}
	}
	descriptor, err := resolveDescriptor(registry, cfg.DialectID, hashes)
	if err != nil {
		return nil, err
	}
	opcodes, err := OpcodesForDescriptor(descriptor)
	if err != nil {
		return nil, err
	}
	codec, err := compwire.New(descriptor.WireSchema)
	if err != nil {
		return nil, err
	}

	// 5. Mirror identity tables + pin validation against the descriptor.
	mirror, err := ParseMirror(mirrorBytes)
	if err != nil {
		return nil, err
	}
	if err := validatePins(descriptor, mirror); err != nil {
		return nil, err
	}
	roles, rolesByID, err := resolveRoles(descriptor, mirror)
	if err != nil {
		return nil, err
	}

	// 6. EditorGen identities from Manager bytes (zero disk reads).
	editor, err := loadEditor(opts.Sources)
	if err != nil {
		return nil, err
	}

	gen := &Generation{
		Descriptor:   descriptor,
		Hashes:       hashes,
		ProfileHash:  profileHash(descriptor.Profile),
		RegistryHash: mirror.RegistryDigest(),
		Opcodes:      opcodes,
		Codec:        codec,
		Mirror:       mirror,
		Libraries:    libraries,
		libraries:    make(map[string]*LibrarySource, len(libraries)),
		Editor:       editor,
		Roles:        roles,
		RolesByAPIID: rolesByID,
		Seed:         editor.Seed,
	}
	for _, lib := range libraries {
		gen.libraries[lib.Path] = lib
	}
	gen.EffectiveSeed = gen.Seed
	if floor := descriptor.Profile.Floor; gen.EffectiveSeed < floor {
		gen.EffectiveSeed = floor
	}
	return gen, nil
}

type loader struct {
	open    fileOpener
	workers int
}

func (l *loader) readAll(ctx context.Context, path string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rc, err := l.open(path)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

func (l *loader) hashFile(ctx context.Context, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	rc, err := l.open(path)
	if err != nil {
		return "", err
	}
	defer rc.Close()
	h := sha256.New()
	if _, err := io.Copy(h, rc); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// discoverLibraries lists .fcc files under dir (recursive, slash
// paths, sorted). Sorting here is what makes the parallel read
// merge — and therefore the libraries hash — deterministic.
func discoverLibraries(dir string) ([]string, error) {
	var rels []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".fcc") {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("toolchain: walk libraries: %w", err)
	}
	sort.Strings(rels)
	return rels, nil
}

// readLibraries reads+hashes every library once. Workers claim
// indexes atomically; results land in indexed slots and merge in
// sorted-path order regardless of completion order.
func (l *loader) readLibraries(ctx context.Context, dir string, rels []string) ([]*LibrarySource, string, error) {
	type slot struct {
		lib *LibrarySource
		err error
	}
	slots := make([]slot, len(rels))
	workers := l.workers
	if workers > len(rels) {
		workers = len(rels)
	}
	if workers < 1 {
		workers = 1
	}
	var next atomic.Int64
	runWorker := func() {
		for {
			if ctx.Err() != nil {
				return
			}
			i := int(next.Add(1) - 1)
			if i >= len(rels) {
				return
			}
			rel := rels[i]
			full := filepath.Join(dir, filepath.FromSlash(rel))
			data, err := l.readAll(ctx, full)
			if err != nil {
				slots[i].err = fmt.Errorf("toolchain: read library %s: %w", rel, err)
				continue
			}
			slots[i].lib = &LibrarySource{
				Path:   rel,
				Bytes:  data,
				Digest: shaHexBytes(data),
				Size:   int64(len(data)),
			}
		}
	}
	if workers == 1 {
		runWorker()
	} else {
		finished := make(chan struct{}, workers)
		for w := 0; w < workers; w++ {
			go func() {
				runWorker()
				finished <- struct{}{}
			}()
		}
		for w := 0; w < workers; w++ {
			<-finished
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	libraries := make([]*LibrarySource, 0, len(slots))
	for _, s := range slots {
		if s.err != nil {
			return nil, "", s.err
		}
		libraries = append(libraries, s.lib)
	}
	// Canonical libraries hash: sorted (path, digest, size) lines.
	// This encoding is the definition of the Libraries toolchain
	// hash for compiler2; descriptor pins are computed against it.
	// It intentionally differs from v1's JSON-map encoding — the
	// descriptor pin in data/profiles.json was updated to match,
	// which is safe because the hash only identifies the file set
	// within this generation, never crosses to v1 caches.
	var d digestBuilder
	d.str("compiler2/toolchain-libraries/v1")
	d.num(uint64(len(libraries)))
	for _, lib := range libraries {
		d.str(lib.Path)
		d.str(lib.Digest)
		d.num(uint64(lib.Size))
	}
	return libraries, shaHexString(d.sb.String()), nil
}

// resolveDescriptor picks the single reviewed descriptor matching
// the harvested hashes (or the explicitly pinned ID, which must
// still match). Zero or multiple matches fail closed.
func resolveDescriptor(registry *dialect.Registry, pinnedID string, hashes dialect.ToolchainHashes) (dialect.Descriptor, error) {
	if pinnedID != "" {
		sel, err := registry.Select(pinnedID)
		if err != nil {
			return dialect.Descriptor{}, err
		}
		d := sel.All()[0]
		if d.Profile.Toolchain != hashes {
			return dialect.Descriptor{}, fmt.Errorf(
				"toolchain: dialect %q pins toolchain %s/%s/%s/%s but harvested %s/%s/%s/%s",
				d.ID,
				shortHash(d.Profile.Toolchain.Compiler), shortHash(d.Profile.Toolchain.Libraries),
				shortHash(d.Profile.Toolchain.Mirror), shortHash(d.Profile.Toolchain.MetaTypeMap),
				shortHash(hashes.Compiler), shortHash(hashes.Libraries),
				shortHash(hashes.Mirror), shortHash(hashes.MetaTypeMap))
		}
		return d, nil
	}
	var matches []dialect.Descriptor
	for _, d := range registry.All() {
		if d.Profile.Toolchain == hashes {
			matches = append(matches, d)
		}
	}
	switch len(matches) {
	case 0:
		return dialect.Descriptor{}, fmt.Errorf("toolchain: unreviewed toolchain (compiler %s libraries %s mirror %s)",
			shortHash(hashes.Compiler), shortHash(hashes.Libraries), shortHash(hashes.Mirror))
	case 1:
		return matches[0], nil
	default:
		return dialect.Descriptor{}, fmt.Errorf("toolchain: ambiguous toolchain hashes match %d descriptors", len(matches))
	}
}

func shortHash(h string) string {
	if len(h) > 12 {
		return h[:12]
	}
	return h
}

// validatePins checks every descriptor carrier pin against the
// mirror. Required pins must be present with the pinned ID; optional
// pins are checked when the mirror carries the type at all.
func validatePins(d dialect.Descriptor, mirror *MirrorIndex) error {
	required := map[string]bool{}
	for _, name := range dialect.RequiredCarrierPinNames {
		required[name] = true
	}
	for name, want := range d.CarrierPins {
		got, ok := mirror.Types[name]
		if !ok {
			if required[name] {
				return fmt.Errorf("toolchain: carrier pin %q missing from mirror", name)
			}
			continue
		}
		if got != want {
			return fmt.Errorf("toolchain: carrier pin %q id=%d, want %d (descriptor %s)", name, got, want, d.ID)
		}
	}
	return nil
}

// resolveRoles validates descriptor operand roles against the mirror
// (every reviewed role API must exist) and indexes them by API ID.
func resolveRoles(d dialect.Descriptor, mirror *MirrorIndex) (map[string]dialect.OperandRole, map[uint64]dialect.OperandRole, error) {
	roles := make(map[string]dialect.OperandRole, len(d.Profile.Roles))
	byID := map[uint64]dialect.OperandRole{}
	known := map[string]bool{}
	for _, fileAPIs := range mirror.APIsByFile {
		for name := range fileAPIs {
			known[name] = true
		}
	}
	for name, role := range d.Profile.Roles {
		if !known[name] {
			return nil, nil, fmt.Errorf("toolchain: operand role for unknown API %q", name)
		}
		roles[name] = role
		if id, ok := mirror.UniqueAPI(name); ok {
			if prev, dup := byID[id]; dup && prev != role {
				return nil, nil, fmt.Errorf("toolchain: conflicting operand roles for API %d (%q)", id, name)
			}
			byID[id] = role
		}
	}
	return roles, byID, nil
}
