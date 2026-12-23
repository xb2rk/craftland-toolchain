package compiler

// Source parsing and project declaration index. Workers parse independent
// files; the ordered index is assembled deterministically afterwards.

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/incremental"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/syntax"
)

func indexFile(rel string, src string) *syntax.FileIndex {
	root, errs := parseSourceTree(src)
	return syntax.IndexParsedFile(rel, loader.DigestHex([]byte(src)), root, errs)
}

func parseSourceTree(src string) (*syntax.Node, int) {
	var parser sourceParser
	return parser.parse(src)
}

// One project owns the ANTLR recognizers and their prediction tables. The
// copied tree has no references to the recognizers or their input streams.
type sourceParser struct {
	source parser.HandSource
}

func (s *sourceParser) parse(src string) (*syntax.Node, int) {
	return s.source.Parse(src)
}

func buildProjectIndex(root string, keepGraphs bool, profile *emit.Profile, workers int) (*ProjectIndex, error) {
	return buildProjectIndexContext(context.Background(), root, keepGraphs, profile, workers)
}

func buildProjectIndexContext(ctx context.Context, root string, keepGraphs bool, profile *emit.Profile, workers int) (*ProjectIndex, error) {
	return buildProjectIndexCached(ctx, root, keepGraphs, profile, workers, nil, "")
}

func buildProjectIndexCached(ctx context.Context, root string, keepGraphs bool, profile *emit.Profile, workers int, cache *incremental.ParseCache, cacheScope string) (*ProjectIndex, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var sources []contract.SourceFile
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		ext := filepath.Ext(p)
		if !indexedSourceExtension(ext) {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err == nil {
			sources = append(sources, contract.SourceFile{Path: filepath.ToSlash(rel)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return buildSourceIndex(ctx, root, sources, keepGraphs, profile, workers, cache, cacheScope, nil)
}

func indexedSourceExtension(ext string) bool {
	return ext == ".fcg" || ext == ".fcc" || ext == ".fcgt"
}

func indexPreparedSources(ctx context.Context, in contract.PreparedInputs, profile *emit.Profile, workers int, cache *incremental.ParseCache, mgr *source.Manager) (*ProjectIndex, error) {
	sources := make([]contract.SourceFile, 0, len(in.Sources))
	for _, sf := range in.Sources {
		if indexedSourceExtension(filepath.Ext(sf.Path)) {
			sources = append(sources, sf)
		}
	}
	// Single-read path: the Session's Manager already holds every
	// source's bytes. Only the unpinned legacy flow (direct Compile
	// callers) loads a Manager here, still exactly once per compile.
	if mgr == nil {
		loaded, err := source.Load(ctx, in.AssetsDir, in.EditorGenDir)
		if err != nil {
			return nil, err
		}
		mgr = loaded
	}
	return buildSourceIndex(ctx, in.AssetsDir, sources, true, profile, workers, cache, in.DialectID, mgr)
}

func buildSourceIndex(ctx context.Context, root string, sources []contract.SourceFile, keepGraphs bool, profile *emit.Profile, workers int, cache *incremental.ParseCache, cacheScope string, mgr *source.Manager) (*ProjectIndex, error) {
	workers = min(max(1, workers), max(1, len(sources)))
	entries := make([]*syntax.FileIndex, len(sources))
	failures := make([]error, len(sources))
	jobs := make([]int, len(sources))
	for i := range jobs {
		jobs[i] = i
	}
	if workers > 1 {
		// Start the large files early, then let free workers take the next job.
		// Parse completion order never changes diagnostics or the assembled index.
		slices.SortStableFunc(jobs, func(a, b int) int { return cmp.Compare(sources[b].Size, sources[a].Size) })
	}
	parsers := make([]sourceParser, workers)
	workerProfiles := make([]*emit.Profile, workers)
	if profile != nil {
		for worker := range workerProfiles {
			workerProfiles[worker] = emit.StartProfile()
		}
	}
	start := profile.Start()
	parallel.ForContext(ctx, workers, len(jobs), func(worker, j int) {
		i := jobs[j]
		entries[i], failures[i] = indexSourceFile(root, sources[i], keepGraphs, &parsers[worker], workerProfiles[worker], cache, cacheScope, mgr)
	})
	profile.Record("indexWall", start)
	if profile != nil {
		for _, stats := range workerProfiles {
			profile.Merge(stats)
		}
		profile.Counts["parseWorkers"] = workers
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Workers produce file-local trees only. Identity allocation still consumes
	// the same ordered index, independent of when any worker finishes.
	idx := &ProjectIndex{ProjectIndex: syntax.ProjectIndex{Files: make(map[string]*syntax.FileIndex, len(sources)), Order: make([]string, 0, len(sources))}, profile: profile}
	for i, source := range sources {
		if failures[i] != nil {
			return nil, failures[i]
		}
		idx.Files[source.Path] = entries[i]
		idx.Order = append(idx.Order, source.Path)
	}
	indexGraphImportSpellings(root, idx)
	sort.Strings(idx.Order)
	return idx, nil
}

func indexSourceFile(root string, source contract.SourceFile, keepGraphs bool, parser *sourceParser, profile *emit.Profile, cache *incremental.ParseCache, cacheScope string, mgr *source.Manager) (*syntax.FileIndex, error) {
	path := source.Path
	start := profile.Start()
	var data []byte
	var digest string
	if mgr != nil {
		// Single-read path: bytes and digest come from the Manager
		// that already read this file for the snapshot. No disk read.
		f, ok := mgr.Get(path)
		if !ok {
			return nil, fmt.Errorf("snapshot: source missing from manager: %s", path)
		}
		data, digest = f.Bytes, f.Digest
	} else {
		var err error
		data, err = os.ReadFile(filepath.Join(root, path))
		if err != nil {
			return nil, err
		}
		digest = loader.DigestHex(data)
	}
	profile.Record("sourceRead", start)
	if source.SHA256 != "" && (source.SHA256 != digest || source.Size != int64(len(data))) {
		return nil, fmt.Errorf("snapshot: project source changed while indexing: %s", path)
	}
	graphFile := filepath.Ext(path) == ".fcg"
	key := ""
	var fi *syntax.FileIndex
	loaded := false
	if cache != nil {
		key = incremental.ParseCacheKey(cacheScope, digest)
		start = profile.Start()
		if cached, ok := cache.Load(key, digest, cacheScope); ok {
			profile.Record("parseCacheHit", start)
			if graphFile && keepGraphs && cached.GraphTree == nil {
				// A graph entry without its lowering tree is unusable; rebuild
				// fail-closed instead of lowering from a partial cache entry.
				cache.Remove(key)
			} else {
				cached.Path = path
				for i := range cached.Decls {
					cached.Decls[i].File = path
				}
				if !keepGraphs {
					cached.GraphTree = nil
				}
				fi = cached
				loaded = true
			}
		} else {
			profile.Record("parseCacheMiss", start)
		}
	}
	if !loaded {
		var tree *syntax.Node
		var errs int
		start = profile.Start()
		tree, errs = parser.parse(string(data))
		profile.Record("parseIndex", start)
		start = profile.Start()
		fi = syntax.IndexParsedFile(path, digest, tree, errs)
		profile.Record("index", start)
		if keepGraphs && graphFile {
			fi.GraphTree = tree
		}
		if cache != nil && errs == 0 {
			if key == "" {
				key = incremental.ParseCacheKey(cacheScope, digest)
			}
			var storeTree *syntax.Node
			if graphFile {
				storeTree = tree
			}
			start = profile.Start()
			cache.Store(key, digest, cacheScope, fi, storeTree)
			profile.Record("parseCacheStore", start)
		}
	}
	return fi, nil
}

// Stock assigns graph blob and debug identities to the logical source path.
// On a case-insensitive filesystem an import may name the same file under a
// second spelling. Prove the physical identity before indexing that unit.
func indexGraphImportSpellings(root string, idx *ProjectIndex) {
	byFoldedPath := make(map[string]string, len(idx.Files))
	for file := range idx.Files {
		if filepath.Ext(file) != ".fcg" {
			continue
		}
		key := strings.ToLower(file)
		if _, duplicate := byFoldedPath[key]; duplicate {
			byFoldedPath[key] = ""
		} else {
			byFoldedPath[key] = file
		}
	}
	for i := 0; i < len(idx.Order); i++ {
		file := idx.Order[i]
		for _, im := range idx.Files[file].Imports {
			name := localImportPath(file, im.Target)
			if name == "" || idx.Files[name] != nil {
				continue
			}
			physical := byFoldedPath[strings.ToLower(name)]
			if physical == "" {
				continue
			}
			want, err := os.Stat(filepath.Join(root, name))
			if err != nil {
				continue
			}
			actual, err := os.Stat(filepath.Join(root, physical))
			if err != nil || !os.SameFile(want, actual) {
				continue
			}
			unit := *idx.Files[physical]
			unit.Path = name
			idx.Files[name] = &unit
			idx.Order = append(idx.Order, name)
		}
	}
}
