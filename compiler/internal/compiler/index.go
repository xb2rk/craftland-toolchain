package compiler

// Source parsing and project declaration index. Workers parse independent
// files; the ordered index is assembled deterministically afterwards.

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"craftland/compiler/contract"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/syntax"
)

func indexFile(rel string, src string) *syntax.FileIndex {
	root, errs := parseSourceTree(src)
	return indexParsedFile(rel, digestHex([]byte(src)), root, errs)
}

func parseSourceTree(src string) (*syntax.Node, int) {
	var parser sourceParser
	return parser.parse(src)
}

// One project owns the ANTLR recognizers and their prediction tables. The
// copied tree has no references to the recognizers or their input streams.
type sourceParser struct {
	source parser.Source
}

func (s *sourceParser) parse(src string) (*syntax.Node, int) {
	tree, errors := s.source.Parse(src)
	return syntax.Build(tree, s.source.RuleNames()), errors
}

func indexParsedFile(rel, digest string, root *syntax.Node, errs int) *syntax.FileIndex {
	fi := &syntax.FileIndex{Path: rel, ParseErrs: errs, SourceDigest: digest}

	var visit func(n *syntax.Node)
	visit = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.KindImportFile:
			imp := syntax.Import{Target: unquoteStringTok(findChild(n, syntax.KindString))}
			if q := findChild(n, syntax.KindQualifiedIdent); q != nil {
				imp.Alias = identOf(q)
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case syntax.KindImportPartFile:
			imp := syntax.Import{Target: unquoteStringTok(findChild(n, syntax.KindString))}
			if q := findChild(n, syntax.KindQualifiedIdent); q != nil {
				imp.Alias = identOf(q)
			}
			for _, t := range allChan0(n) {
				if t.TokType == syntax.TokIdentifier { // IDENTIFIER right after import
					imp.Ident = t.Tok
					break
				}
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case syntax.KindDefineType:
			fi.Decls = append(fi.Decls, nominalTypeDecl(n))
			return
		case syntax.KindDefineEnum:
			fi.Decls = append(fi.Decls, enumDecl(n))
			return
		case syntax.KindDefineTuple:
			d := syntax.Decl{Kind: "tuple"}
			if dt := findChild(n, syntax.KindDomainType); dt != nil {
				d.Name = domainTypeName(dt)
			}
			if blk := findChild(n, syntax.KindTupleBlock); blk != nil {
				d.Members = collectMembers(blk)
				for i := range d.Members {
					d.Members[i].Kind = "tuple-field"
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindDefineAlias:
			h := findChild(n, syntax.KindDefineAliasHeader)
			d := syntax.Decl{Kind: "alias"}
			if h != nil {
				d.Name = identOf(findChild(h, syntax.KindQualifiedIdent))
				if a := findChild(h, syntax.KindAliasStmt); a != nil {
					d.TargetText = tokTextJoined(a)
					d.SigHash = hashNode(a)
					d.AliasExpr = a
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindDefineFuncPointType:
			d := syntax.Decl{Kind: "funcpoint"}
			if tn := findChild(n, syntax.KindType); tn != nil {
				d.Name = typeNameOf(tn)
			}
			if a := findChild(n, syntax.KindAnonFuncHeaderDecl); a != nil {
				d.SigHash = hashNode(a)
				d.FunctionHeader = a
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindDefineComponent:
			h := findChild(n, syntax.KindDefineComponentHeader)
			d := syntax.Decl{Kind: "component", ComponentBases: componentBases(n)}
			if h != nil {
				// partial flag = ABSTRACT/PARTIAL tokens before COMPONENT
				var pre []string
				for _, c := range h.Children {
					if c.Kind == syntax.KindComponentDecl {
						break
					}
					if c.Kind == syntax.KindNone {
						pre = append(pre, c.Tok)
					}
				}
				d.SigHash = hashStrings(pre)
				if cd := findChild(h, syntax.KindComponentDecl); cd != nil {
					d.Name = domainTypeName(findChild(cd, syntax.KindDomainType))
					if blk := findChild(cd, syntax.KindComponentBlockDecl); blk != nil {
						d.Members = collectMembers(blk)
					}
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindDefineGraph:
			d := syntax.Decl{Kind: "graph"}
			if dg := findChild(n, syntax.KindDeclareGraph); dg != nil {
				for _, c := range dg.Children {
					if c.Tok == "static" {
						d.IsStatic = true
					}
					if c.Kind == syntax.KindNone && c.TokType == syntax.TokIdentifier {
						d.Name = c.Tok
						break
					}
				}
				if blk := findChild(dg, syntax.KindDeclareGraphBlock); blk != nil {
					d.Members = graphBlockMembers(blk)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindGraphDecl:
			d := syntax.Decl{Kind: "graph"}
			for _, c := range n.Children {
				if c.Kind == syntax.KindDecoratorForGraph {
					platform := strings.ToLower(tokTextJoined(c))
					if platform == "[platform_server]" {
						d.Platform = "server"
					} else if platform == "[platform_client]" {
						d.Platform = "client"
					}
				}
				if c.Kind == syntax.KindNone && c.Tok == "static" {
					d.IsStatic = true
				}
				if c.Kind == syntax.KindNone && c.TokType == syntax.TokIdentifier {
					d.Name = c.Tok
					break
				}
			}
			if blk := findChild(n, syntax.KindGraphBlock); blk != nil {
				d.Members = collectMembers(blk)
			}
			fi.Decls = append(fi.Decls, d)
			return
		case syntax.KindDefineFunc:
			if h := findChild(n, syntax.KindFuncHeaderDecl); h != nil {
				m := memberFromFunc(n)
				fi.Decls = append(fi.Decls, syntax.Decl{Kind: "func", Name: m.Name, SigHash: m.SigHash,
					Platform: declarationPlatform(n), Members: []syntax.Member{m}})
			}
			return
		case syntax.KindDefineEvent:
			hdr := findChild(n, syntax.KindEventHeaderDecl)
			d := syntax.Decl{Kind: "event", Platform: declarationPlatform(n)}
			if hdr != nil {
				d.Name = identOf(findChild(hdr, syntax.KindQualifiedIdent))
				if p := findChild(hdr, syntax.KindParameters); p != nil {
					d.SigHash = hashNode(p)
					d.Params = memberFromEvent(n).Params
				}
			}
			// Stock tolerates a repeated identical event declaration; keep a
			// single declaration so lookup and binding stay unambiguous. A
			// repeated name with a different signature still stays duplicated
			// and fails binding.
			if d.Name != "" {
				duplicate := false
				for _, prev := range fi.Decls {
					if prev.Kind == "event" && prev.Name == d.Name && prev.Platform == d.Platform && prev.SigHash == d.SigHash && sameParams(prev.Params, d.Params) {
						duplicate = true
						break
					}
				}
				if duplicate {
					return
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		}
		for _, c := range n.Children {
			visit(c)
		}
	}
	visit(root)

	// References: identifier tokens under general_identifier_token,
	// plus dotted chains over the channel-0 token stream.
	nameSet := map[string]bool{}
	var refWalk func(n *syntax.Node)
	refWalk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n.Kind == syntax.KindGeneralIdentifierToken {
			if s := identOf(n); s != "" {
				nameSet[s] = true
			}
			return
		}
		for _, c := range n.Children {
			refWalk(c)
		}
	}
	refWalk(root)
	for name := range nameSet {
		fi.RefNames = append(fi.RefNames, name)
	}
	sort.Strings(fi.RefNames)

	// Soft keywords that can also act as identifiers in dotted chains.
	identTypes := map[syntax.TokKind]bool{
		syntax.TokIdentifier: true, syntax.TokList: true, syntax.TokMap: true,
		syntax.TokColor: true, syntax.TokEntity: true, syntax.TokType: true,
		syntax.TokElement: true, syntax.TokFrom: true,
	}
	toks := allChan0(root)
	chainSet := map[string]bool{}
	for i := 0; i < len(toks); i++ {
		if !identTypes[toks[i].TokType] {
			continue
		}
		parts := []string{toks[i].Tok}
		j := i
		for j+2 < len(toks) && toks[j+1].TokType == syntax.TokDot && identTypes[toks[j+2].TokType] {
			parts = append(parts, toks[j+2].Tok)
			j += 2
		}
		if len(parts) > 1 {
			chainSet[strings.Join(parts, ".")] = true
		}
	}
	for c := range chainSet {
		fi.RefChains = append(fi.RefChains, c)
	}
	sort.Strings(fi.RefChains)
	for i := range fi.Decls {
		fi.Decls[i].File = rel
	}
	sort.Slice(fi.Decls, func(a, b int) bool {
		if fi.Decls[a].Name != fi.Decls[b].Name {
			return fi.Decls[a].Name < fi.Decls[b].Name
		}
		return fi.Decls[a].Kind < fi.Decls[b].Kind
	})
	return fi
}

func graphBlockMembers(blk *syntax.Node) []syntax.Member {
	var out []syntax.Member
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.KindDeclareGraphDefProp:
			m := syntax.Member{Name: identOf(findChild(n, syntax.KindQualifiedIdent)), Kind: "field"}
			if dt := findChild(n, syntax.KindDomainType); dt != nil {
				m.TypeText = tokTextJoined(dt)
				m.SigHash = hashNode(dt)
			}
			out = append(out, m)
			return
		case syntax.KindDeclareGraphDefFunc:
			m := syntax.Member{Name: identOf(findChild(n, syntax.KindQualifiedIdent)), Kind: "func"}
			if sig := findChild(n, syntax.KindSignature); sig != nil {
				m.SigHash = hashNode(sig)
			}
			out = append(out, m)
			return
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(blk)
	return out
}

func hashStrings(ss []string) string {
	h := sha256.New()
	for _, s := range ss {
		h.Write([]byte(s))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

func buildProjectIndex(root string, keepGraphs bool, profile *bundleProfile, workers int) (*ProjectIndex, error) {
	return buildProjectIndexContext(context.Background(), root, keepGraphs, profile, workers)
}

func buildProjectIndexContext(ctx context.Context, root string, keepGraphs bool, profile *bundleProfile, workers int) (*ProjectIndex, error) {
	return buildProjectIndexCached(ctx, root, keepGraphs, profile, workers, nil, "")
}

func buildProjectIndexCached(ctx context.Context, root string, keepGraphs bool, profile *bundleProfile, workers int, cache *l1ParseCache, cacheScope string) (*ProjectIndex, error) {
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
	return buildSourceIndex(ctx, root, sources, keepGraphs, profile, workers, cache, cacheScope)
}

func indexedSourceExtension(ext string) bool {
	return ext == ".fcg" || ext == ".fcc" || ext == ".fcgt"
}

func indexPreparedSources(ctx context.Context, in contract.PreparedInputs, profile *bundleProfile, workers int, cache *l1ParseCache) (*ProjectIndex, error) {
	sources := make([]contract.SourceFile, 0, len(in.Sources))
	for _, source := range in.Sources {
		if indexedSourceExtension(filepath.Ext(source.Path)) {
			sources = append(sources, source)
		}
	}
	return buildSourceIndex(ctx, in.AssetsDir, sources, true, profile, workers, cache, in.DialectID)
}

func buildSourceIndex(ctx context.Context, root string, sources []contract.SourceFile, keepGraphs bool, profile *bundleProfile, workers int, cache *l1ParseCache, cacheScope string) (*ProjectIndex, error) {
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
	workerProfiles := make([]*bundleProfile, workers)
	if profile != nil {
		for worker := range workerProfiles {
			workerProfiles[worker] = startBundleProfile()
		}
	}
	start := profile.start()
	parallel.ForContext(ctx, workers, len(jobs), func(worker, j int) {
		i := jobs[j]
		entries[i], failures[i] = indexSourceFile(root, sources[i], keepGraphs, &parsers[worker], workerProfiles[worker], cache, cacheScope)
	})
	profile.record("indexWall", start)
	if profile != nil {
		for _, stats := range workerProfiles {
			profile.merge(stats)
		}
		profile.counts["parseWorkers"] = workers
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Workers produce file-local trees only. Identity allocation still consumes
	// the same ordered index, independent of when any worker finishes.
	idx := &ProjectIndex{Files: make(map[string]*syntax.FileIndex, len(sources)), Order: make([]string, 0, len(sources)), profile: profile}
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

func indexSourceFile(root string, source contract.SourceFile, keepGraphs bool, parser *sourceParser, profile *bundleProfile, cache *l1ParseCache, cacheScope string) (*syntax.FileIndex, error) {
	path := source.Path
	start := profile.start()
	data, err := os.ReadFile(filepath.Join(root, path))
	profile.record("sourceRead", start)
	if err != nil {
		return nil, err
	}
	digest := digestHex(data)
	if source.SHA256 != "" && (source.SHA256 != digest || source.Size != int64(len(data))) {
		return nil, fmt.Errorf("snapshot: project source changed while indexing: %s", path)
	}
	graphFile := filepath.Ext(path) == ".fcg"
	key := ""
	var fi *syntax.FileIndex
	loaded := false
	if cache != nil {
		key = parseCacheKey(cacheScope, digest)
		start = profile.start()
		if cached, ok := cache.load(key, digest, cacheScope); ok {
			profile.record("parseCacheHit", start)
			if graphFile && keepGraphs && cached.GraphTree == nil {
				// A graph entry without its lowering tree is unusable; rebuild
				// fail-closed instead of lowering from a partial cache entry.
				cache.remove(key)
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
			profile.record("parseCacheMiss", start)
		}
	}
	if !loaded {
		var tree *syntax.Node
		var errs int
		start = profile.start()
		tree, errs = parser.parse(string(data))
		profile.record("parseIndex", start)
		start = profile.start()
		fi = indexParsedFile(path, digest, tree, errs)
		profile.record("index", start)
		if keepGraphs && graphFile {
			fi.GraphTree = tree
		}
		if cache != nil && errs == 0 {
			if key == "" {
				key = parseCacheKey(cacheScope, digest)
			}
			var storeTree *syntax.Node
			if graphFile {
				storeTree = tree
			}
			start = profile.start()
			cache.store(key, digest, cacheScope, fi, storeTree)
			profile.record("parseCacheStore", start)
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
