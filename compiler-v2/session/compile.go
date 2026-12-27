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
	deps := map[string][]string{}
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
			}
			continue
		}
		prog, diags := lower.LowerWithIndex(pf, bf, f.Path, f.Bytes, callIndex)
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
		}
		graphPaths = append(graphPaths, display)
		var projectRefs []string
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
				// Use the shipped file's actual spelling (casefold paths,
				// GRAMMAR §14/OB56 probe: PEE.fcc vs pee.fcc) so the
				// manifest target resolves.
				projectRefs = append(projectRefs, "./Assets/"+actual)
			} else {
				modules = append(modules, stem)
			}
		}
		// Stock registers project refs in three passes over the
		// import list (F-M4A-002, mini stock manifest: Comp, Alias,
		// Comp, Alias, Comp, Alias), not per-import triples.
		for pass := 0; pass < 3; pass++ {
			deps[display] = append(deps[display], projectRefs...)
		}
	}
	sort.Strings(graphPaths)
	sort.Strings(modules)
	items := map[string]emit.DepItems{}
	elementEnums := map[string][]string{}
	for i, f := range files {
		bf := bound[i]
		if bf == nil {
			continue
		}
		display := "./Assets/" + filepath.Base(f.Path)
		var dep emit.DepItems
		for name := range bf.Facts.Components {
			if ti, ok := bf.Types[name]; ok && ti.ID != 0 {
				dep.Components = append(dep.Components, ti.ID)
			}
		}
		for name := range bf.Facts.Enums {
			if ti, ok := bf.Types[name]; ok && ti.ID != 0 {
				dep.Enums = append(dep.Enums, ti.ID)
			}
		}
		// Witnessed element enums (editor enums in particular) are
		// ambient: stock records their local type in both EnumItems
		// and ComponentItems (V1 dependency.go facts collection).
		for enumName := range bf.Facts.Elements {
			id := uint64(0)
			if ti, ok := bf.Types[enumName]; ok {
				id = ti.ID
			}
			if id == 0 {
				id = ix.EditorTypes[enumName]
			}
			if id != 0 {
				dep.Enums = append(dep.Enums, id)
				dep.Components = append(dep.Components, id)
			}
		}
		for key, id := range bf.Symbols {
			if strings.HasPrefix(key, "event\x00") {
				name := key[strings.LastIndex(key, "\x00")+1:]
				if bf.Facts.Events[name] {
					dep.Events = append(dep.Events, id)
				}
			}
		}
		sort.Slice(dep.Components, func(a, b int) bool { return dep.Components[a] < dep.Components[b] })
		dep.Components = dedupeSorted(dep.Components)
		sort.Slice(dep.Enums, func(a, b int) bool { return dep.Enums[a] < dep.Enums[b] })
		dep.Enums = dedupeSorted(dep.Enums)
		sort.Slice(dep.Events, func(a, b int) bool { return dep.Events[a] < dep.Events[b] })
		dep.Events = dedupeSorted(dep.Events)
		// Stock writes a ScriptDepend row for every graph carrying
		// dep items, even with no project imports (editor enums are
		// ambient). Without a row the items would be dropped.
		if _, hasRow := deps[display]; !hasRow && filepath.Ext(f.Path) != ".fcc" &&
			(len(dep.Components) > 0 || len(dep.Enums) > 0 || len(dep.Events) > 0 ||
				len(dep.Partial) > 0 || len(bf.Facts.Elements) > 0) {
			deps[display] = []string{}
		}
		items[display] = dep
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
				if ti, ok := bf.Types[enumName]; ok {
					lt = ti.ID
				}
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
	}
	manifestBytes, err := emit.BuildManifestFull(emit.ManifestInput{
		Graphs: graphPaths, Deps: deps, Modules: uniqueStrings(modules),
		PrefixHex: abi.GraphIDPrefixHex, Items: items, ElementEnums: elementEnums,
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

func dedupeSorted(ids []uint64) []uint64 {
	if len(ids) < 2 {
		return ids
	}
	out := ids[:1]
	for _, id := range ids[1:] {
		if id != out[len(out)-1] {
			out = append(out, id)
		}
	}
	return out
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
