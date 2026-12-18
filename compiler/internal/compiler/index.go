package compiler

// Source parsing and project declaration index. Workers parse independent
// files; the ordered index is assembled deterministically afterwards.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"craftland/compiler/internal/compiler/parser/antlr"
	gen "craftland/compiler/internal/compiler/parser/gen"
	lex "craftland/compiler/internal/compiler/parser/lexer"
)

func indexFile(rel string, src string) *FileIndex {
	root, errs := parseSourceTree(src)
	return indexParsedFile(rel, src, root, errs)
}

func parseSourceTree(src string) (*gnode, int) {
	var parser sourceParser
	return parser.parse(src)
}

// One project owns the ANTLR recognizers and their prediction tables. The
// copied tree has no references to the recognizers or their input streams.
type sourceParser struct {
	lexer        *lex.FCGLexer
	parser       *gen.FCGParser
	lexerErrors  errListener
	parserErrors errListener
}

func (s *sourceParser) parse(src string) (*gnode, int) {
	input := antlr.NewInputStream(src)
	if s.lexer == nil {
		s.lexer = lex.NewFCGLexer(input)
		s.lexer.RemoveErrorListeners()
		s.lexer.AddErrorListener(&s.lexerErrors)
		s.parser = gen.NewFCGParser(antlr.NewCommonTokenStream(s.lexer, 0))
		s.parser.RemoveErrorListeners()
		s.parser.AddErrorListener(&s.parserErrors)
	} else {
		s.lexer.SetInputStream(input)
		s.parser.SetInputStream(antlr.NewCommonTokenStream(s.lexer, 0))
	}
	s.lexerErrors.msgs = s.lexerErrors.msgs[:0]
	s.parserErrors.msgs = s.parserErrors.msgs[:0]
	tree := s.parser.SourceFile()
	return dumpTree(tree), len(s.lexerErrors.msgs) + len(s.parserErrors.msgs)
}

func indexParsedFile(rel, src string, root *gnode, errs int) *FileIndex {
	fi := &FileIndex{Path: rel, ParseErrs: errs, sourceDigest: digestHex([]byte(src))}

	var visit func(n *gnode)
	visit = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "importFile":
			imp := Import{Target: unquoteStringTok(findChild(n, "string_"))}
			if q := findChild(n, "qualifiedIdent"); q != nil {
				imp.Alias = identOf(q)
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case "importPartFile":
			imp := Import{Target: unquoteStringTok(findChild(n, "string_"))}
			if q := findChild(n, "qualifiedIdent"); q != nil {
				imp.Alias = identOf(q)
			}
			for _, t := range allChan0(n) {
				if t.TokType == 60 { // IDENTIFIER right after import
					imp.Ident = t.Tok
					break
				}
			}
			fi.Imports = append(fi.Imports, imp)
			return
		case "defineType":
			fi.Decls = append(fi.Decls, nominalTypeDecl(n))
			return
		case "defineEnum":
			fi.Decls = append(fi.Decls, enumDecl(n))
			return
		case "defineTuple":
			d := Decl{Kind: "tuple"}
			if dt := findChild(n, "domainType"); dt != nil {
				d.Name = domainTypeName(dt)
			}
			if blk := findChild(n, "tupleBlock"); blk != nil {
				d.Members = collectMembers(blk)
				for i := range d.Members {
					d.Members[i].Kind = "tuple-field"
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineAlias":
			h := findChild(n, "defineAliasHeader")
			d := Decl{Kind: "alias"}
			if h != nil {
				d.Name = identOf(findChild(h, "qualifiedIdent"))
				if a := findChild(h, "aliasStmt"); a != nil {
					d.TargetText = tokTextJoined(a)
					d.SigHash = hashNode(a)
					d.aliasTypes = aliasAlternatives(a)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineFuncPointType":
			d := Decl{Kind: "funcpoint"}
			if tn := findChild(n, "type_"); tn != nil {
				d.Name = typeNameOf(tn)
			}
			if a := findChild(n, "anonFuncHeaderDecl"); a != nil {
				d.SigHash = hashNode(a)
				d.functionHeader = a
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineComponent":
			h := findChild(n, "defineComponentHeader")
			d := Decl{Kind: "component", componentBases: componentBases(n)}
			if h != nil {
				// partial flag = ABSTRACT/PARTIAL tokens before COMPONENT
				var pre []string
				for _, c := range h.Children {
					if c.Rule == "componentDecl" {
						break
					}
					if c.Rule == "" {
						pre = append(pre, c.Tok)
					}
				}
				d.SigHash = hashStrings(pre)
				if cd := findChild(h, "componentDecl"); cd != nil {
					d.Name = domainTypeName(findChild(cd, "domainType"))
					if blk := findChild(cd, "componentBlockDecl"); blk != nil {
						d.Members = collectMembers(blk)
					}
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineGraph":
			d := Decl{Kind: "graph"}
			if dg := findChild(n, "declareGraph"); dg != nil {
				for _, c := range dg.Children {
					if c.Tok == "static" {
						d.IsStatic = true
					}
					if c.Rule == "" && c.TokType == 60 {
						d.Name = c.Tok
						break
					}
				}
				if blk := findChild(dg, "declareGraphBlock"); blk != nil {
					d.Members = graphBlockMembers(blk)
				}
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "graphDecl":
			d := Decl{Kind: "graph"}
			for _, c := range n.Children {
				if c.Rule == "decoratorForGraph" {
					platform := strings.ToLower(tokTextJoined(c))
					if platform == "[platform_server]" {
						d.Platform = "server"
					} else if platform == "[platform_client]" {
						d.Platform = "client"
					}
				}
				if c.Rule == "" && c.Tok == "static" {
					d.IsStatic = true
				}
				if c.Rule == "" && c.TokType == 60 {
					d.Name = c.Tok
					break
				}
			}
			if blk := findChild(n, "graphBlock"); blk != nil {
				d.Members = collectMembers(blk)
			}
			fi.Decls = append(fi.Decls, d)
			return
		case "defineFunc":
			if h := findChild(n, "funcHeaderDecl"); h != nil {
				m := memberFromFunc(&gnode{Rule: "funcDecl", Children: []*gnode{h}})
				fi.Decls = append(fi.Decls, Decl{Kind: "func", Name: m.Name, SigHash: m.SigHash})
			}
			return
		case "defineEvent":
			hdr := findChild(n, "eventHeaderDecl")
			d := Decl{Kind: "event"}
			if hdr != nil {
				d.Name = identOf(findChild(hdr, "qualifiedIdent"))
				if p := findChild(hdr, "parameters"); p != nil {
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
					if prev.Kind == "event" && prev.Name == d.Name && prev.SigHash == d.SigHash && sameParams(prev.Params, d.Params) {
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
	var refWalk func(n *gnode)
	refWalk = func(n *gnode) {
		if n == nil {
			return
		}
		if n.Rule == "general_identifier_token" {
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

	identTypes := map[int]bool{60: true, 53: true, 54: true, 49: true, 56: true, 43: true, 15: true, 17: true}
	toks := allChan0(root)
	chainSet := map[string]bool{}
	for i := 0; i < len(toks); i++ {
		if !identTypes[toks[i].TokType] {
			continue
		}
		parts := []string{toks[i].Tok}
		j := i
		for j+2 < len(toks) && toks[j+1].TokType == 70 && identTypes[toks[j+2].TokType] {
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
		fi.Decls[i].file = rel
	}
	sort.Slice(fi.Decls, func(a, b int) bool {
		if fi.Decls[a].Name != fi.Decls[b].Name {
			return fi.Decls[a].Name < fi.Decls[b].Name
		}
		return fi.Decls[a].Kind < fi.Decls[b].Kind
	})
	return fi
}

func graphBlockMembers(blk *gnode) []Member {
	var out []Member
	var walk func(n *gnode)
	walk = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "declareGraphDefProp":
			m := Member{Name: identOf(findChild(n, "qualifiedIdent")), Kind: "field"}
			if dt := findChild(n, "domainType"); dt != nil {
				m.TypeText = tokTextJoined(dt)
				m.SigHash = hashNode(dt)
			}
			out = append(out, m)
			return
		case "declareGraphDefFunc":
			m := Member{Name: identOf(findChild(n, "qualifiedIdent")), Kind: "func"}
			if sig := findChild(n, "signature"); sig != nil {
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
	var paths []string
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
		if ext != ".fcg" && ext != ".fcc" && ext != ".fcgt" {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err == nil {
			paths = append(paths, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	workers = min(max(1, workers), max(1, len(paths)))
	entries := make([]*FileIndex, len(paths))
	failures := make([]error, len(paths))
	workerProfiles := make([]*bundleProfile, workers)
	run := func(worker int) {
		var parser sourceParser
		var stats *bundleProfile
		if profile != nil {
			stats = startBundleProfile()
		}
		for i := worker; i < len(paths); i += workers {
			if err := ctx.Err(); err != nil {
				failures[i] = err
				continue
			}
			entries[i], failures[i] = indexSourceFile(root, paths[i], keepGraphs, &parser, stats, cache, cacheScope)
		}
		workerProfiles[worker] = stats
	}
	start := profile.start()
	if workers == 1 {
		run(0)
	} else {
		var group sync.WaitGroup
		for worker := range workers {
			group.Go(func() { run(worker) })
		}
		group.Wait()
	}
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
	idx := &ProjectIndex{Files: make(map[string]*FileIndex, len(paths)), Order: paths, profile: profile}
	for i, path := range paths {
		if failures[i] != nil {
			return nil, failures[i]
		}
		idx.Files[path] = entries[i]
	}
	indexGraphImportSpellings(root, idx)
	sort.Strings(idx.Order)
	return idx, nil
}

func indexSourceFile(root, path string, keepGraphs bool, parser *sourceParser, profile *bundleProfile, cache *l1ParseCache, cacheScope string) (*FileIndex, error) {
	start := profile.start()
	data, err := os.ReadFile(filepath.Join(root, path))
	profile.record("sourceRead", start)
	if err != nil {
		return nil, err
	}
	src := string(data)
	digest := digestHex(data)
	graphFile := filepath.Ext(path) == ".fcg"
	key := ""
	var fi *FileIndex
	loaded := false
	if cache != nil {
		key = parseCacheKey(cacheScope, digest)
		start = profile.start()
		if cached, ok := cache.load(key, digest, cacheScope); ok {
			profile.record("parseCacheHit", start)
			if graphFile && keepGraphs && cached.graphTree == nil {
				// A graph entry without its lowering tree is unusable; rebuild
				// fail-closed instead of lowering from a partial cache entry.
				cache.remove(key)
			} else {
				cached.Path = path
				for i := range cached.Decls {
					cached.Decls[i].file = path
				}
				if !keepGraphs {
					cached.graphTree = nil
				}
				fi = cached
				loaded = true
			}
		} else {
			profile.record("parseCacheMiss", start)
		}
	}
	if !loaded {
		var tree *gnode
		var errs int
		start = profile.start()
		tree, errs = parser.parse(src)
		profile.record("parseIndex", start)
		start = profile.start()
		fi = indexParsedFile(path, src, tree, errs)
		profile.record("index", start)
		if keepGraphs && graphFile {
			fi.graphTree = tree
		}
		if cache != nil && errs == 0 {
			if key == "" {
				key = parseCacheKey(cacheScope, digest)
			}
			var storeTree *gnode
			if graphFile {
				storeTree = tree
			}
			cache.store(key, digest, cacheScope, fi, storeTree)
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
