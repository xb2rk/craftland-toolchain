package session

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/assembly"
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/emit"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/lower"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/source"
	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/validate"
	"craftland/compiler-v3/internal/wire"
)

const errInputEmpty = "The input path cannot be empty."

type Options struct {
	InputDirs    []string
	DisplayRoots []string
	OutputDir    string
	EditorGenDir string
	SymbolPath   string
	ReleaseRoot  string

	Debug    bool
	Generate bool
	Metadata bool
	KeepName bool
	Collect  bool
	Beta     bool
	ELog     bool
	Agent    string
	Session  string
	Bound    string
}

type Result struct {
	Bundle      assembly.Bundle
	Diagnostics []contract.Diagnostic
}

func Compile(ctx context.Context, opts Options) (Result, error) {
	_ = ctx
	if len(opts.InputDirs) == 0 {
		return Result{}, fmt.Errorf(errInputEmpty)
	}
	for _, dir := range opts.InputDirs {
		if strings.TrimSpace(dir) == "" {
			return Result{}, fmt.Errorf(errInputEmpty)
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return Result{}, fmt.Errorf("The input path is not a valid path:  %s", dir)
		}
	}

	gen, project, displayByPath, err := loadGeneration(opts)
	if err != nil {
		return Result{}, err
	}
	if err := toolchain.ValidatePins(gen.Descriptor, gen.Mirror); err != nil {
		return Result{}, err
	}
	if gen.Editor == nil {
		return Result{}, fmt.Errorf("toolchain: missing editor snapshot")
	}

	res := sema.CheckWithResult(gen, project)
	if len(res.Diagnostics) > 0 {
		return Result{Diagnostics: res.Diagnostics}, nil
	}
	lowered, ldiags := lower.LowerProject(res)
	if len(ldiags) > 0 {
		return Result{Diagnostics: ldiags}, nil
	}
	alloc := sema.Allocate(res.Index, gen)

	displayBySource := map[string]string{}
	graphIDs := map[string]string{}
	for _, f := range lowered {
		if f == nil {
			continue
		}
		dp := normalizeDisplayPath(displayByPath[f.Path], f.Path)
		displayBySource[f.Path] = dp
		if f.Graph != nil {
			graphIDs[f.Path] = assembly.GraphID(dp, gen.Editor.Prefix)
		}
	}

	emitted := emit.EmitProjectWithGraphIDs(lowered, res.Index, gen, alloc, graphIDs)
	if len(emitted.Diagnostics) > 0 {
		return Result{Diagnostics: emitted.Diagnostics}, nil
	}

	graphFiles := make([]assembly.GraphFile, 0, len(emitted.Graphs))
	graphPaths := make([]string, 0, len(emitted.Graphs))
	forceExports := []string{}
	rows := map[string]assembly.DepRow{}
	for _, g := range emitted.Graphs {
		dp := normalizeDisplayPath(displayBySource[g.Path], g.Path)
		graphPaths = append(graphPaths, dp)
		msg := g.Msg
		if msg == nil {
			msg = wire.NewMsg(map[int][]any{})
		}
		graphFiles = append(graphFiles, assembly.GraphFile{DisplayPath: dp, SourcePath: g.Path, Msg: msg})
		if needsForceExport(res.Index, g.Path) {
			forceExports = append(forceExports, dp)
		}
	}
	own := assembly.NewOwnership(gen)
	fileIDByPath := map[string]contract.FileID{}
	for _, f := range project {
		fileIDByPath[f.Path] = f.ID
	}
	for _, g := range emitted.Graphs {
		dp := displayBySource[g.Path]
		row := assembly.DepRow{}
		deps := collectProjectScriptDeps(res.Index, g.Path, displayBySource)
		for _, depDP := range collectRefScriptDeps(res, g.Path, displayBySource) {
			deps = append(deps, depDP)
		}
		if len(deps) > 0 {
			seenDeps := map[string]bool{}
			ids := make([]string, 0, len(deps))
			for _, depDP := range deps {
				if depDP == "" || seenDeps[depDP] {
					continue
				}
				seenDeps[depDP] = true
				ids = append(ids, assembly.GraphID(depDP, gen.Editor.Prefix))
			}
			sort.Strings(ids)
			row.Scripts = ids
		}
		comps, enums, events, partial := assembly.CollectGraphDeps(g.Msg, own)
		// Supplement from sema refs (facts-like): catches enum/type refs not present in wire blob.
		sc, se, sev, sp := collectRefDepSupplement(res, gen, fileIDByPath[g.Path])
		sc = filterKnownIDsEither(sc, own.Components, own.Enums)
		se = filterKnownIDs(se, own.Enums)
		sev = filterKnownIDs(sev, own.Events)
		sp = filterKnownProps(sp, own.Props)
		row.Components = mergeU64s(comps, sc)
		row.Enums = mergeU64s(enums, se)
		row.Events = mergeU64s(events, sev)
		row.Partial = mergePartial(partial, sp)
		if !row.Empty() {
			rows[dp] = row
		}
	}
	sort.Strings(graphPaths)
	sort.Strings(forceExports)
	sort.Slice(graphFiles, func(i, j int) bool { return graphFiles[i].DisplayPath < graphFiles[j].DisplayPath })

	elemValues := map[string][]any{}
	for id, vals := range res.ElementEnumValues {
		key := strconv.FormatUint(id, 10)
		elemValues[key] = append(elemValues[key], vals...)
	}
	assemblies := emit.EmitAssemblies(res.Index, gen, alloc)
	assemblyFiles := make([]assembly.AssemblyFile, 0, len(assemblies))
	assemblyPaths := make([]string, 0, len(assemblies))
	for _, a := range assemblies {
		dp := normalizeDisplayPath(displayByPath[a.Path], a.Path)
		assemblyFiles = append(assemblyFiles, assembly.AssemblyFile{DisplayPath: dp, SourcePath: a.Path, Msg: a.Msg})
		assemblyPaths = append(assemblyPaths, dp)
	}

	manifest, err := assembly.BuildManifest(assembly.ManifestInput{
		GraphDisplayPaths:    graphPaths,
		AssemblyDisplayPaths: assemblyPaths,
		Rows:                 rows,
		Modules:              collectModules(project, res.Index),
		Prefix:               gen.Editor.Prefix,
		ForceExports:         forceExports,
		ElementEnumValues:    elemValues,
	})
	if err != nil {
		return Result{}, err
	}
	mode := assembly.ModeGraphOnly
	switch {
	case opts.KeepName && opts.Generate:
		mode = assembly.ModeKeepNameManifest
	case opts.KeepName:
		mode = assembly.ModeKeepName
	case opts.Metadata && opts.Generate:
		mode = assembly.ModeMetadataManifest
	case opts.Metadata:
		mode = assembly.ModeMetadata
	case opts.Generate:
		mode = assembly.ModeGraphManifest
	}
	bundle, err := assembly.Materialize(graphFiles, assemblyFiles, manifest, gen.Editor.Prefix, mode)
	if err != nil {
		return Result{}, err
	}
	if mode == assembly.ModeGraphManifest {
		vres := validate.Bundle(bundle)
		if !vres.OK() {
			return Result{Diagnostics: vres.Diagnostics}, nil
		}
	}
	return Result{Bundle: bundle}, nil
}

func loadGeneration(opts Options) (*toolchain.Generation, []source.File, map[string]string, error) {
	releaseRoot := opts.ReleaseRoot
	if releaseRoot == "" {
		releaseRoot = defaultReleaseRoot()
	}
	if releaseRoot == "" {
		return nil, nil, nil, fmt.Errorf("toolchain: release root not found")
	}
	desc := dialect.OB56Descriptor()
	rfs := os.DirFS(releaseRoot)
	mirror, _, err := toolchain.LoadMirror(rfs, "BuiltinSymbol.json", desc.Pins.Mirror)
	if err != nil {
		return nil, nil, nil, err
	}
	libs, err := toolchain.LoadLibSources(rfs, ".", nil)
	if err != nil {
		return nil, nil, nil, err
	}
	var editorLibs []source.File
	var snap *toolchain.EditorSnapshot
	var stable string
	editorDir := opts.EditorGenDir
	if editorDir != "" {
		if st, err := os.Stat(editorDir); err == nil && st.IsDir() {
			efsys := os.DirFS(editorDir)
			editorLibs, _ = toolchain.LoadEditorSources(efsys, ".", nil)
			sym := opts.SymbolPath
			if sym == "" {
				sym = "EditorGenSymbol.json"
			}
			sym = filepath.Base(sym)
			if s, stbl, _, _, err := toolchain.LoadEditorSnapshot(efsys, sym, "", toolchain.DefaultEditorContract()); err == nil {
				snap = s
				stable = stbl
			}
		}
	}
	gen := toolchain.NewGenerationFull("session", desc, mirror, libs, editorLibs, stable, snap)
	project, displayByPath, err := loadProjectFiles(opts)
	if err != nil {
		return nil, nil, nil, err
	}
	return gen, project, displayByPath, nil
}

func loadProjectFiles(opts Options) ([]source.File, map[string]string, error) {
	displayByPath := map[string]string{}
	var files []source.File
	for i, dir := range opts.InputDirs {
		root := dir
		displayRoot := root
		if i < len(opts.DisplayRoots) && opts.DisplayRoots[i] != "" {
			displayRoot = opts.DisplayRoots[i]
		}
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".fcg" && ext != ".fcc" {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			key := relSlash
			if _, exists := displayByPath[key]; exists {
				return fmt.Errorf("compile: duplicate source relative path %q (input roots overlap)", relSlash)
			}
			display := displayFor(relSlash, displayRoot)
			for otherKey, otherDisplay := range displayByPath {
				if otherDisplay == display {
					return fmt.Errorf("compile: duplicate display path %q for %q and %q", display, otherKey, key)
				}
			}
			files = append(files, source.File{ID: contract.FileID(len(files) + 1), Path: key, Digest: contract.SumSHA256(b), Bytes: b})
			displayByPath[key] = display
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	outDisplay := make(map[string]string, len(files))
	for i := range files {
		outDisplay[files[i].Path] = displayByPath[files[i].Path]
		files[i].ID = contract.FileID(i + 1)
	}
	return files, outDisplay, nil
}

func displayFor(relSlash, displayRoot string) string {
	base := strings.ReplaceAll(displayRoot, "\\", "/")
	base = strings.TrimSuffix(base, "/")
	relSlash = strings.TrimPrefix(relSlash, "/")
	if base == "" {
		return toolchain.DisplayPath(relSlash)
	}
	return base + "/" + relSlash
}

func normalizeDisplayPath(displayPath, fallbackSourcePath string) string {
	if strings.TrimSpace(displayPath) != "" {
		return strings.ReplaceAll(displayPath, "\\", "/")
	}
	return toolchain.DisplayPath(fallbackSourcePath)
}

func collectProjectScriptDeps(ix *sema.Index, path string, displayBySource map[string]string) []string {
	if ix == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, info := range ix.Files() {
		if info == nil || info.Path != path || info.Parsed == nil {
			continue
		}
		for _, imp := range info.Imports {
			depDisplay, ok := displayBySource[imp.Module]
			if !ok {
				modBase := strings.TrimSuffix(filepath.Base(imp.Module), filepath.Ext(imp.Module))
				for src, dp := range displayBySource {
					srcBase := filepath.Base(src)
					if strings.EqualFold(srcBase, filepath.Base(imp.Module)) || strings.EqualFold(strings.TrimSuffix(srcBase, filepath.Ext(srcBase)), modBase) {
						depDisplay = dp
						ok = true
						break
					}
				}
			}
			// Only include deps that resolve to known project source files.
			if !ok || depDisplay == "" || seen[depDisplay] {
				continue
			}
			seen[depDisplay] = true
			out = append(out, depDisplay)
		}
	}
	sort.Strings(out)
	return out
}

func collectRefScriptDeps(res *sema.CheckResult, path string, displayBySource map[string]string) []string {
	if res == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	selfDP := displayBySource[path]
	for n, r := range res.Refs {
		if n == nil {
			continue
		}
		sp := n.Span()
		if sp.Path != "" && sp.Path != path {
			continue
		}
		mod := ""
		switch r.Kind {
		case sema.RefEventValue, sema.RefPropertyRead, sema.RefPropertyValue, sema.RefGraphRef, sema.RefGraphField, sema.RefFuncValue:
			mod = r.Module
		default:
			continue
		}
		if mod == "" {
			continue
		}
		depDisplay, ok := displayBySource[mod]
		if !ok {
			modBase := strings.TrimSuffix(filepath.Base(mod), filepath.Ext(mod))
			for src, dp := range displayBySource {
				srcBase := filepath.Base(src)
				if strings.EqualFold(srcBase, filepath.Base(mod)) || strings.EqualFold(strings.TrimSuffix(srcBase, filepath.Ext(srcBase)), modBase) {
					depDisplay = dp
					ok = true
					break
				}
			}
		}
		if !ok || depDisplay == "" || depDisplay == selfDP || seen[depDisplay] {
			continue
		}
		seen[depDisplay] = true
		out = append(out, depDisplay)
	}
	sort.Strings(out)
	return out
}

func collectRefDepSupplement(res *sema.CheckResult, gen *toolchain.Generation, fileID contract.FileID) (compIDs, enumIDs, eventIDs []uint64, propsByOwner map[uint64][]uint64) {
	comps := map[uint64]struct{}{}
	enums := map[uint64]struct{}{}
	events := map[uint64]struct{}{}
	props := map[uint64]map[uint64]struct{}{}
	propsByOwner = map[uint64][]uint64{}
	addProp := func(owner, id uint64) {
		if id == 0 {
			return
		}
		if props[owner] == nil {
			props[owner] = map[uint64]struct{}{}
		}
		props[owner][id] = struct{}{}
		if owner != 0 {
			comps[owner] = struct{}{}
		}
	}
	enumTypeID := func(name string) uint64 {
		if name == "" {
			return 0
		}
		if gen != nil && gen.Editor != nil {
			if id := gen.Editor.EnumIDs[name]; id != 0 {
				return id
			}
			if id := gen.Editor.Types[name]; id != 0 {
				return id
			}
		}
		if gen != nil && gen.Mirror != nil {
			if id := gen.Mirror.EnumsByName[name]; id > 0 {
				return uint64(id)
			}
		}
		return 0
	}
	if res != nil {
		for n, r := range res.Refs {
			if fileID != contract.NoFileID && n != nil {
				sp := n.Span()
				if sp.File != contract.NoFileID && sp.File != fileID {
					continue
				}
			}
			switch r.Kind {
			case sema.RefEnumValue:
				if id := enumTypeID(r.EnumType); id != 0 {
					enums[id] = struct{}{}
				}
			case sema.RefPropertyRead, sema.RefPropertyValue:
				if r.HasID && r.ID != 0 {
					owner := uint64(0)
					if gen != nil && gen.Editor != nil {
						if p, ok := gen.Editor.Props[r.ID]; ok {
							owner = p.OwnerID
						}
					}
					addProp(owner, r.ID)
				}
			case sema.RefEventValue:
				if r.HasID && r.ID != 0 {
					events[r.ID] = struct{}{}
				}
			}
		}
	}
	for id := range comps {
		compIDs = append(compIDs, id)
	}
	for id := range enums {
		enumIDs = append(enumIDs, id)
	}
	for id := range events {
		eventIDs = append(eventIDs, id)
	}
	for owner, m := range props {
		ids := make([]uint64, 0, len(m))
		for id := range m {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		propsByOwner[owner] = ids
	}
	sort.Slice(compIDs, func(i, j int) bool { return compIDs[i] < compIDs[j] })
	sort.Slice(enumIDs, func(i, j int) bool { return enumIDs[i] < enumIDs[j] })
	sort.Slice(eventIDs, func(i, j int) bool { return eventIDs[i] < eventIDs[j] })
	return compIDs, enumIDs, eventIDs, propsByOwner
}

func mergeU64s(a, b []uint64) []uint64 {
	if len(b) == 0 {
		return a
	}
	m := map[uint64]struct{}{}
	for _, v := range a {
		m[v] = struct{}{}
	}
	for _, v := range b {
		m[v] = struct{}{}
	}
	out := make([]uint64, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func filterKnownIDs(ids []uint64, known map[uint64]struct{}) []uint64 {
	if len(ids) == 0 || len(known) == 0 {
		return nil
	}
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if _, ok := known[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

func filterKnownIDsEither(ids []uint64, a, b map[uint64]struct{}) []uint64 {
	if len(ids) == 0 || (len(a) == 0 && len(b) == 0) {
		return nil
	}
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		_, oka := a[id]
		_, okb := b[id]
		if oka || okb {
			out = append(out, id)
		}
	}
	return out
}

func filterKnownProps(props map[uint64][]uint64, knownProps map[uint64]uint64) map[uint64][]uint64 {
	if len(props) == 0 || len(knownProps) == 0 {
		return nil
	}
	out := map[uint64][]uint64{}
	for owner, ids := range props {
		kept := make([]uint64, 0, len(ids))
		for _, id := range ids {
			if _, ok := knownProps[id]; ok {
				kept = append(kept, id)
			}
		}
		if len(kept) > 0 {
			out[owner] = kept
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergePartial(a, b map[uint64][]uint64) map[uint64][]uint64 {
	if len(b) == 0 {
		return a
	}
	out := map[uint64][]uint64{}
	for k, vs := range a {
		out[k] = append([]uint64(nil), vs...)
	}
	for k, vs := range b {
		out[k] = mergeU64s(out[k], vs)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func collectModules(_ []source.File, ix *sema.Index) []string {
	seen := map[string]bool{}
	out := []string{}
	if ix == nil {
		return out
	}
	for _, info := range ix.Files() {
		if info == nil || info.Tier != sema.TierProject || info.Parsed == nil {
			continue
		}
		for _, imp := range info.Imports {
			if imp.Tier == sema.TierProject || imp.Module == "" {
				continue
			}
			name := strings.TrimSuffix(filepath.Base(imp.Module), filepath.Ext(imp.Module))
			if name == "" {
				continue
			}
			key := strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func needsForceExport(ix *sema.Index, path string) bool {
	if ix == nil {
		return false
	}
	for _, info := range ix.Files() {
		if info == nil || info.Path != path || info.Parsed == nil || info.Parsed.Graph == nil {
			continue
		}
		g := info.Parsed.Graph
		if !g.Static {
			return false
		}
		for _, m := range g.Body {
			if _, ok := m.(*ast.EventListenerDecl); ok {
				return true
			}
		}
		return false
	}
	return false
}

func defaultReleaseRoot() string {
	if v := os.Getenv("FC_RELEASE_ROOT"); v != "" {
		return v
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return ""
	}
	return filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
}

func WriteBundle(outDir string, b assembly.Bundle) error {
	if len(b.Files) == 0 {
		return fmt.Errorf("session: refusing to write empty bundle")
	}
	parent := filepath.Dir(filepath.Clean(outDir))
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, "."+filepath.Base(filepath.Clean(outDir))+".stage-*")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	names := make([]string, 0, len(b.Files))
	for name := range b.Files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(stage, name), b.Files[name], 0o644); err != nil {
			return err
		}
	}
	backup := ""
	if _, err := os.Stat(outDir); err == nil {
		b, err := os.MkdirTemp(parent, "."+filepath.Base(filepath.Clean(outDir))+".old-")
		if err != nil {
			return err
		}
		// MkdirTemp created the directory; remove it so Rename can take the name.
		if err := os.Remove(b); err != nil {
			return err
		}
		backup = b
		if err := os.Rename(outDir, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, outDir); err != nil {
		if backup != "" {
			_ = os.Rename(backup, outDir)
		}
		return err
	}
	cleanup = false
	if backup != "" {
		_ = os.RemoveAll(backup)
	}
	return nil
}
