package session

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler-v2/assembly"
	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/blobstore"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/emit"
	"craftland/compiler-v2/lower"
	"craftland/compiler-v2/parser"
	"craftland/compiler-v2/sema"
	"craftland/compiler-v2/source"
	"craftland/compiler-v2/toolchain"
	"craftland/compiler-v2/validate"
)

// Options configures one session. Workers is advisory: core stages are pure
// and deterministic. FixedTypes carries evidence-backed external ID overrides
// for canonical stock parity (never derived by guessing).
type Options struct {
	Workers    int
	Cache      *blobstore.Store
	FixedTypes map[string]uint64
	// Debug retains release log calls (LogInfo/LogWarning/LogError/
	// Assert) that stock strips in non-debug builds.
	Debug bool
}

// Compile runs the full deterministic pipeline over the pinned Generation.
func Compile(ctx context.Context, gen *toolchain.Generation, opts Options) (*contract.Bundle, []contract.Diagnostic) {
	c := &diag.Collector{}
	if gen == nil || gen.Sources == nil || gen.Lookup == nil || gen.Builtins == nil {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseSource, contract.Span{}, " session: incomplete Generation")
		return nil, c.Sorted()
	}
	for _, d := range emit.ValidatePins(gen.Lookup) {
		_ = c.Add(d)
	}
	if len(c.Sorted()) > 0 {
		return nil, c.Sorted()
	}
	seed := editorSeed(gen)
	abi := gen.Lookup.ABI()
	all := gen.Sources.Files()
	editorGen := make([]sema.Input, 0)
	projectBytes := make([]sema.Input, 0)
	for _, f := range all {
		in := sema.Input{Path: f.Path, Bytes: f.Bytes}
		if f.Kind == source.KindEditorGen {
			editorGen = append(editorGen, in)
		} else {
			projectBytes = append(projectBytes, in)
		}
	}
	libs := make([]sema.Input, 0, len(gen.Libraries))
	for _, f := range gen.Libraries {
		libs = append(libs, sema.Input{Path: f.Path, Bytes: f.Bytes})
	}
	ix, err := sema.BuildRegistry(gen.Builtins, gen.Lookup.Descriptor().ImplicitEnums, libs, editorGen, projectBytes, opts.FixedTypes)
	if err != nil {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseSource, contract.Span{}, " session: symbol index: "+err.Error())
		return nil, c.Sorted()
	}
	files := sourceAssets(gen.Sources)

	// 1. Parse all sources in canonical order.
	parsed := make([]*ast.File, len(files))
	for i, f := range files {
		if ctx.Err() != nil {
			return nil, c.Sorted()
		}
		if opts.Cache != nil {
			if cached, ok := opts.Cache.Get("parse:" + hexDigest(f.Digest)); ok {
				if pf, diags := parser.Parse(cached, 1); len(diags) == 0 {
					parsed[i] = pf
					continue
				}
			}
			_ = opts.Cache.Put("parse:"+hexDigest(f.Digest), f.Bytes)
		}
		pf, diags := parser.Parse(f.Bytes, 1)
		for _, d := range diags {
			_ = c.Add(d)
		}
		parsed[i] = pf
	}
	if len(c.Sorted()) > 0 {
		return nil, c.Sorted()
	}

	// 2. Semantic analysis against one immutable 4-layer index.
	bound, diags := sema.BindProject(ix, gen.Lookup, projectBytes, parsed, seed, opts.FixedTypes)
	for _, d := range diags {
		_ = c.Add(d)
	}
	if len(c.Sorted()) > 0 {
		return nil, c.Sorted()
	}
	callIndex := BuildCallIndex(files, parsed, bound, abi.GraphIDPrefixHex)

	var artifacts []contract.Artifact
	var graphPaths []string
	// Dependency derivation inputs, consumed by emit.DeriveDependencyRows
	// (wire-walk over the blobs emitted below). Imports are single-pass
	// project refs; graph rows triple them pass-major inside emit.
	importsByDisplay := map[string][]string{}
	graphBlobs := map[string][][]byte{}
	assemblyBlobs := map[string][]byte{}
	var modules []string
	// Project stems distinguish shipped scripts (ScriptDepend) from pinned
	// library headers (ModuleDepend), matching stock manifest semantics.
	projectStems := map[string]string{}
	for _, f := range files {
		base := filepath.Base(f.Path)
		projectStems[strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))] = base
	}
	reachable := reachableProjectFiles(files, parsed)
	for i, f := range files {
		if ctx.Err() != nil {
			return nil, c.Sorted()
		}
		display := "./Assets/" + filepath.Base(f.Path)
		pf := parsed[i]
		bf := bound[i]
		// Project/module imports for every file (graph rows and
		// assembly rows both derive from this single-pass list).
		for _, d := range pf.Decls {
			var target string
			switch v := d.(type) {
			case *ast.ImportDecl:
				target = v.Path
			case *ast.ImportPartDecl:
				target = v.Path
			}
			if target == "" {
				continue
			}
			base := filepath.Base(target)
			stem := strings.TrimSuffix(base, filepath.Ext(base))
			if actual, isProject := projectStems[strings.ToLower(stem)]; isProject {
				// Shipped file's actual spelling (casefold paths,
				// GRAMMAR §14/OB56 probe: PEER.fcc vs peer.fcc).
				importsByDisplay[display] = append(importsByDisplay[display], "./Assets/"+actual)
			} else {
				modules = append(modules, stem)
			}
		}
		if filepath.Ext(f.Path) == ".fcc" {
			if !reachable[i] {
				continue
			}
			name, blob, diags := assembly.EmitAssembly(pf, bf, gen.Lookup, display)
			for _, d := range diags {
				_ = c.Add(d)
			}
			if len(blob) > 0 {
				artifacts = append(artifacts, contract.Artifact{Kind: contract.ArtifactAssembly, Path: name, Bytes: blob})
				assemblyBlobs[display] = blob
			}
			continue
		}
		prog, diags := lower.LowerWithIndex(pf, bf, f.Path, f.Bytes, callIndex, gen.Lookup, opts.Debug)
		for _, d := range diags {
			_ = c.Add(d)
		}
		blobs, diags := emit.EmitAll(prog, gen.Lookup)
		for _, d := range diags {
			_ = c.Add(d)
		}
		for _, blob := range blobs {
			for _, d := range validate.ValidateGraphBytes(blob, gen.Lookup) {
				_ = c.Add(d)
			}
		}
		if len(c.Sorted()) > 0 || len(blobs) == 0 {
			return nil, c.Sorted()
		}
		for _, blob := range blobs {
			id := emit.GraphIDFromPath(display, abi.GraphIDPrefixHex)
			artifacts = append(artifacts, contract.Artifact{Kind: contract.ArtifactGraph, Path: id, Bytes: blob})
			graphBlobs[display] = append(graphBlobs[display], blob)
		}
		graphPaths = append(graphPaths, display)
	}
	sort.Strings(graphPaths)
	// ElementEnumValueIDs aggregates witnessed element values per
	// local type across graphs (V1 bundle.go:523-532). Dependency
	// rows themselves are derived by emit.DeriveDependencyRows
	// walking the emitted wire; session only translates name-keyed
	// sema facts to generation IDs (supplements) and collects seeds.
	elementEnums := map[string][]string{}
	supplements := map[string]emit.FactsSupplement{}
	var forceExports []string
	for i, f := range files {
		bf := bound[i]
		if bf == nil {
			continue
		}
		display := "./Assets/" + filepath.Base(f.Path)
		if filepath.Ext(f.Path) == ".fcc" {
			continue
		}
		for enumName, byKey := range bf.Facts.Elements {
			lt := uint64(0)
			vals := map[string]bool{}
			for _, ev := range byKey {
				lt = ev.LocalType
				switch ev.Kind {
				case sema.ElementInt:
					vals[fmt.Sprintf("%d", ev.Int)] = true
				case sema.ElementString:
					vals[ev.Str] = true
				default:
					if ev.Literal != "" {
						vals[ev.Literal] = true
					}
				}
			}
			if lt == 0 {
				lt = typeIDOfName(bf, ix, enumName)
			}
			if lt != 0 {
				key := fmt.Sprintf("%d", lt)
				set := map[string]bool{}
				for _, v := range elementEnums[key] {
					set[v] = true
				}
				for v := range vals {
					set[v] = true
				}
				list := make([]string, 0, len(set))
				for v := range set {
					list = append(list, v)
				}
				sort.Strings(list)
				elementEnums[key] = list
			}
		}
		supplements[display] = factsSupplementFor(bf, ix, bound)
		for _, d := range parsed[i].Decls {
			gd, ok := d.(*ast.GraphDecl)
			if !ok || !gd.Static {
				continue
			}
			for _, m := range gd.Decls {
				if _, isEvent := m.(*ast.EventDecl); isEvent {
					forceExports = append(forceExports, display)
					break
				}
			}
		}
	}
	var seedComp, seedEnum, seedEvent []uint64
	seedProps := map[uint64]emit.PropSeed{}
	for _, refs := range ix.Decls {
		for _, ref := range refs {
			if ref.Origin != sema.OriginEditorGen {
				continue
			}
			id := ref.ID
			if id == 0 {
				id = ix.EditorTypes[ref.Name]
			}
			if id == 0 {
				continue
			}
			switch ref.Kind {
			case sema.DeclComponent:
				seedComp = append(seedComp, id)
			case sema.DeclEnum:
				seedEnum = append(seedEnum, id)
			case sema.DeclEvent:
				seedEvent = append(seedEvent, id)
			}
		}
	}
	for _, pr := range ix.Properties {
		if pr.Origin != sema.OriginEditorGen || pr.ID == 0 {
			continue
		}
		ownerID := ix.EditorTypes[pr.Owner]
		if ownerID == 0 {
			continue
		}
		seedProps[pr.ID] = emit.PropSeed{Owner: ownerID, Name: pr.Name}
	}
	rows, depDiags := emit.DeriveDependencyRows(emit.DependencyInput{
		Lookup: gen.Lookup, PrefixHex: abi.GraphIDPrefixHex,
		GraphBlobs: graphBlobs, AssemblyBlobs: assemblyBlobs,
		Imports: importsByDisplay, Supplements: supplements,
		SeedCompPaths: seedComp, SeedEnumPaths: seedEnum, SeedEventPaths: seedEvent, SeedProps: seedProps,
	})
	for _, d := range depDiags {
		_ = c.Add(d)
	}
	if len(c.Sorted()) > 0 {
		return nil, c.Sorted()
	}
	manifestBytes, err := emit.BuildManifestFull(emit.ManifestInput{
		Graphs: graphPaths, Rows: rows, Modules: uniqueStrings(modules),
		PrefixHex: abi.GraphIDPrefixHex, ElementEnums: elementEnums, ForceExports: forceExports,
	})
	if err != nil {
		_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError, Phase: contract.PhaseEmit, Message: err.Error()})
		return nil, c.Sorted()
	}
	artifacts = append(artifacts, contract.Artifact{Kind: contract.ArtifactManifest, Path: "ScriptManifest.json", Bytes: manifestBytes})
	sort.Slice(artifacts, func(i, j int) bool { return artifacts[i].Path < artifacts[j].Path })

	id := contract.ComputeIdentity(contract.Identity{
		Producer:         "craftland-compiler-v2",
		ProducerVersion:  "0.2.0-v2",
		SchemaVersion:    "ob56-wire-1",
		ValidatorVersion: "r1",
		DialectID:        gen.Desc.ID,
		CompilerHash:     gen.Desc.Pins.Compiler,
		LibrariesHash:    gen.Desc.Pins.Libraries,
		MirrorHash:       gen.Desc.Pins.Mirror,
		ProfileHash:      gen.Desc.ImplicitEnumsSha,
		SourcesDigest:    fmt.Sprintf("%x", gen.SemanticDigest),
		EditorDigest:     fmt.Sprintf("%x", gen.RawDigest),
	})
	proof := contract.ProofFor(id, artifacts)
	if err := contract.VerifyProof(proof, artifacts); err != nil {
		_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalProof, Severity: contract.SeverityError, Phase: contract.PhaseValidate, Message: err.Error()})
		return nil, c.Sorted()
	}
	for _, d := range validate.ValidateBundle(artifacts, gen.Lookup) {
		_ = c.Add(d)
	}
	if len(c.Sorted()) > 0 {
		return nil, c.Sorted()
	}
	return &contract.Bundle{Identity: id, Proof: proof, Artifacts: artifacts}, c.Sorted()
}

// reachableProjectFiles computes the transitive import closure of
// graph files over project files. Stock writes a .fccb assembly
// only for headers in this closure (probed on stock 1.14.0: direct
// import, transitive import, and unimported headers — the last
// produce no artifact). Graph files (non-.fcc, matching the artifact
// loop's branch) are roots; import targets resolve by basename in
// the flat Assets model session already uses for display paths.
func reachableProjectFiles(files []source.File, parsed []*ast.File) map[int]bool {
	byBase := make(map[string]int, len(files))
	for i, f := range files {
		base := strings.ToLower(filepath.Base(f.Path))
		if _, exists := byBase[base]; !exists {
			byBase[base] = i
		}
	}
	reachable := make(map[int]bool, len(files))
	queue := make([]int, 0, len(files))
	for i, f := range files {
		if filepath.Ext(f.Path) != ".fcc" {
			reachable[i] = true
			queue = append(queue, i)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if cur < 0 || cur >= len(parsed) || parsed[cur] == nil {
			continue
		}
		for _, d := range parsed[cur].Decls {
			var target string
			switch v := d.(type) {
			case *ast.ImportDecl:
				target = v.Path
			case *ast.ImportPartDecl:
				target = v.Path
			}
			if target == "" {
				continue
			}
			if idx, ok := byBase[strings.ToLower(filepath.Base(target))]; ok && !reachable[idx] {
				reachable[idx] = true
				queue = append(queue, idx)
			}
		}
	}
	return reachable
}

// typeIDOfName resolves a generation type ID by name: per-file bound
// types first, editor symbol IDs second.
func typeIDOfName(bf *sema.BoundFile, ix *sema.Registry, name string) uint64 {
	if ti, ok := bf.Types[name]; ok && ti.ID != 0 {
		return ti.ID
	}
	return ix.EditorTypes[name]
}

// factsSupplementFor translates the name-keyed sema facts of one
// graph file into the ID-keyed supplement the wire-walk consumes.
// Element-enum witnesses are ambient: their local type lands in
// both Enums and Components (stock S011a manifest shape).
func factsSupplementFor(bf *sema.BoundFile, ix *sema.Registry, all []*sema.BoundFile) emit.FactsSupplement {
	var sup emit.FactsSupplement
	for name := range bf.Facts.Enums {
		if id := typeIDOfName(bf, ix, name); id != 0 {
			sup.Enums = append(sup.Enums, id)
		}
	}
	for name := range bf.Facts.Components {
		if id := typeIDOfName(bf, ix, name); id != 0 {
			sup.Components = append(sup.Components, id)
		}
	}
	for enumName := range bf.Facts.Elements {
		if id := typeIDOfName(bf, ix, enumName); id != 0 {
			sup.Enums = append(sup.Enums, id)
			sup.Components = append(sup.Components, id)
		}
	}
	for name := range bf.Facts.Events {
		for _, key := range sortedSymbolKeys(bf.Symbols) {
			if strings.HasPrefix(key, "event\x00") && key[strings.LastIndex(key, "\x00")+1:] == name {
				sup.Events = append(sup.Events, bf.Symbols[key])
				break
			}
		}
	}
	for key := range bf.Facts.Properties {
		owner, _, _ := strings.Cut(key, ".")
		propID := uint64(0)
		for _, other := range all {
			if other == nil {
				continue
			}
			if id, ok := other.Symbols["prop\x00"+key]; ok {
				propID = id
				break
			}
		}
		if propID != 0 {
			sup.Properties = append(sup.Properties, emit.BoundProperty{Owner: typeIDOfName(bf, ix, owner), ID: propID})
		}
	}
	return sup
}

func sortedSymbolKeys(m map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sourceAssets(m *source.Manager) []source.File {
	var out []source.File
	for _, f := range m.Files() {
		if f.Kind != source.KindAsset {
			continue
		}
		ext := strings.ToLower(filepath.Ext(f.Path))
		if ext == ".fcg" || ext == ".fcc" || ext == ".fcgt" {
			out = append(out, f)
		}
	}
	return out
}

func editorSeed(gen *toolchain.Generation) uint64 {
	f, ok := gen.Sources.GetKind(source.KindEditorGen, "EditorGenSymbol.json")
	if !ok {
		return 0
	}
	var doc struct {
		NameSpace struct {
			UIDSeed uint64 `json:"UIDSeed"`
		} `json:"NameSpace"`
	}
	if err := json.Unmarshal(f.Bytes, &doc); err != nil {
		return 0
	}
	return doc.NameSpace.UIDSeed
}

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func hexDigest(d contract.Hash256) string {
	return fmt.Sprintf("%x", d)
}
