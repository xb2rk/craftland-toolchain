package compiler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/generation"
)

func runStockCompiler(t *testing.T, work, compilerPath string) ([]byte, error) {
	t.Helper()
	cmd := exec.Command(compilerPath,
		"-i", "Assets", "-o", "compiled",
		"-e", "EditorGen", "-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g", "-bnd", "-----------boundary-----------")
	cmd.Dir = work
	return cmd.CombinedOutput()
}

func assembleParityWorkspace(t *testing.T, fixture, editorGen string) string {
	t.Helper()
	return assembleParityWorkspaceRoot(t, fixtureRoot(t, fixture), editorGen)
}

func assembleParityWorkspaceRoot(t *testing.T, root, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	if err := copyDir(filepath.Join(root, "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

func sourceKeyFromDisplay(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "Assets/")
	return p
}

func decodeOutputAssembly(t *testing.T, data []byte) *wire.Msg {
	t.Helper()
	m := wire.DecodeMsg(wire.UnwrapBlob(data), "Assembly")
	if m == nil {
		t.Fatal("nil assembly")
	}
	return m
}

// bindEventTypes names anonymous derived event parameter types by matching
// event declarations in source order. Stock and candidate assign different
// numeric IDs to the same structural type, so parity compares their names.
func bindEventTypes(idx *ProjectIndex, assemblies map[string]*wire.Msg, ids bindings, seed uint64) error {
	seen := map[string]uint64{}
	for file, asm := range assemblies {
		fi := idx.Files[file]
		if fi == nil {
			continue
		}
		decls := map[string]Decl{}
		for _, d := range fi.Decls {
			if d.Kind != "event" {
				continue
			}
			if _, dup := decls[d.Name]; dup {
				return fmt.Errorf("duplicate source event %s", d.Name)
			}
			decls[d.Name] = d
		}
		for _, m := range wire.MsgList(asm, wire.AssemblyFieldCustomEventData) {
			n := wire.MsgStr(m, wire.CustomEventFieldName)
			d, ok := decls[n]
			if !ok {
				continue
			}
			types := wire.MsgPacked(m, wire.CustomEventFieldArgsType)
			names := m.V[5]
			if len(types) != len(d.Params) || len(names) != len(d.Params) {
				continue
			}
			matches := true
			for i, p := range d.Params {
				if names[i] != p.Name {
					matches = false
					break
				}
			}
			if !matches {
				continue
			}
			for i, p := range d.Params {
				shape, found := findTypeShape(idx, cleanType(p.Type))
				if !found {
					continue
				}
				id := types[i]
				if name := ids[tupleSpace][id]; name != "" {
					if shape.kind != "tuple" || shape.name != name {
						return fmt.Errorf("tuple %d has incompatible witness %s", id, shape.key)
					}
					continue
				}
				key := "struct:" + shape.key
				if id <= seed || (seen[key] != 0 && seen[key] != id) {
					return fmt.Errorf("type %d has incompatible witness %s", id, key)
				}
				if err := ids.bind(typeSpace, id, key); err != nil {
					return err
				}
				seen[key] = id
			}
		}
	}
	return nil
}

func TestParityMiniWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "mini", editorGen)
	assertParityWithStock(t, work, compilerPath, toolchainDir)
}

func assertParityWithStock(t *testing.T, work, compilerPath, toolchainDir string) {
	t.Helper()
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected workspace: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 4})
	if err != nil {
		t.Fatalf("emitter failed: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected emitter bundle: %+v", bundle.Validation)
	}

	stockDir := filepath.Join(work, "compiled")
	stockManifest := readManifestForTest(t, filepath.Join(stockDir, "ScriptManifest.json"))
	candManifest := readManifestForTestBytes(t, bundle.Files[scriptManifestFileName])

	// Assemblies keyed by source-relative path.
	stockAsms := map[string]*wire.Msg{}
	stockPaths, _ := filepath.Glob(filepath.Join(stockDir, "*.fccb"))
	for _, p := range stockPaths {
		asm := decodeOutputAssembly(t, mustReadFile(t, p))
		key := sourceKeyFromDisplay(wire.MsgStr(asm, 5))
		if key == "" || stockAsms[key] != nil {
			t.Fatalf("invalid stock assembly path %q in %s", key, p)
		}
		stockAsms[key] = asm
	}
	candAsms := map[string]*wire.Msg{}
	for name, data := range bundle.Files {
		if !strings.HasSuffix(name, ".fccb") {
			continue
		}
		asm := decodeOutputAssembly(t, data)
		key := sourceKeyFromDisplay(wire.MsgStr(asm, 5))
		if key == "" || candAsms[key] != nil {
			t.Fatalf("invalid candidate assembly path %q in %s", key, name)
		}
		candAsms[key] = asm
	}
	if len(candAsms) != len(stockAsms) {
		t.Fatalf("assembly inventory: stock=%d candidate=%d", len(stockAsms), len(candAsms))
	}

	// Graphs keyed by source-relative path via GraphID2Path.
	stockGraphs := map[string]*wire.Msg{}
	for id, rel := range stockManifest.GraphID2Path {
		key := sourceKeyFromDisplay(rel)
		if stockGraphs[key] != nil {
			t.Fatalf("duplicate stock graph path %q", key)
		}
		stockGraphs[key] = wire.DecodeMsg(wire.UnwrapBlob(mustReadFile(t, filepath.Join(stockDir, id))), "Graph")
	}
	candGraphs := map[string]*wire.Msg{}
	for id, rel := range candManifest.GraphID2Path {
		key := sourceKeyFromDisplay(rel)
		if candGraphs[key] != nil {
			t.Fatalf("duplicate candidate graph path %q", key)
		}
		data, ok := bundle.Files[id]
		if !ok {
			t.Fatalf("missing candidate graph blob %s", id)
		}
		candGraphs[key] = wire.DecodeMsg(wire.UnwrapBlob(data), "Graph")
	}
	if !reflect.DeepEqual(paritySortedKeys(stockGraphs), paritySortedKeys(candGraphs)) {
		t.Fatalf("graph paths: stock=%v candidate=%v", paritySortedKeys(stockGraphs), paritySortedKeys(candGraphs))
	}

	// Shared generation bindings and operand roles.
	stockIDs, err := assemblyBindings(stockAsms)
	if err != nil {
		t.Fatalf("stock bindings: %v", err)
	}
	candIDs, err := assemblyBindings(candAsms)
	if err != nil {
		t.Fatalf("candidate bindings: %v", err)
	}
	editor, err := readEditorSnapshot(compilerPath, filepath.Join(work, "EditorGen"))
	if err != nil {
		t.Fatalf("editor snapshot: %v", err)
	}
	bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := loadCallables(toolchainDir, bs); err != nil {
		t.Fatal(err)
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := buildProjectIndex(filepath.Join(work, "Assets"), true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	bindAll := func(ids bindings, asms, graphs map[string]*wire.Msg) {
		t.Helper()
		if err := bindEditorIDs(ids, editor); err != nil {
			t.Fatalf("editor bindings: %v", err)
		}
		if err := bindAssemblyGenerics(asms, ids, bs); err != nil {
			t.Fatalf("generic bindings: %v", err)
		}
		if err := bindEventTypes(idx, asms, ids, editor.profile.Symbol.Seed); err != nil {
			t.Fatalf("event type bindings: %v", err)
		}
		if err := bs.bindPropertyNames(ids); err != nil {
			t.Fatalf("property bindings: %v", err)
		}
		if err := bindStockReceiverTypes(graphs, ids, editor.profile.Symbol.Seed); err != nil {
			t.Fatalf("receiver witness: %v", err)
		}
		if err := bindStockReturnTypes(graphs, idx, bs, editor, ids); err != nil {
			t.Fatalf("return-type witness: %v", err)
		}
	}
	bindAll(stockIDs, stockAsms, stockGraphs)
	bindAll(candIDs, candAsms, candGraphs)

	// Assembly canonical parity, including owner/PropID bindings.
	wantCan := canonicalizer{ids: stockIDs, roles: roles, unproven: map[string]bool{}}
	gotCan := canonicalizer{ids: candIDs, roles: roles, unproven: map[string]bool{}}
	var assemblyDiffs []string
	for _, key := range paritySortedKeys(stockAsms) {
		cm, ok := candAsms[key]
		if !ok {
			t.Fatalf("candidate missing assembly %s", key)
		}
		wantKey, err := wantCan.key(stockAsms[key], "Assembly", "")
		if err != nil {
			t.Fatalf("stock assembly %s: %v", key, err)
		}
		gotKey, err := gotCan.key(cm, "Assembly", "")
		if err != nil {
			t.Fatalf("candidate assembly %s: %v", key, err)
		}
		if !bytes.Equal(gotKey, wantKey) {
			assemblyDiffs = append(assemblyDiffs, fmt.Sprintf("assembly %s differs canonically:\nstock=%s\ncand =%s", key, wantKey, gotKey))
		}
	}
	if len(assemblyDiffs) != 0 {
		t.Fatal(strings.Join(assemblyDiffs, "\n"))
	}
	if !reflect.DeepEqual(bindingNameSet(stockIDs[propSpace]), bindingNameSet(candIDs[propSpace])) {
		t.Fatalf("owner/PropID names differ:\nstock=%v\ncand =%v", stockIDs[propSpace], candIDs[propSpace])
	}

	// Graph canonical parity.
	for _, key := range paritySortedKeys(stockGraphs) {
		wantKey, err := wantCan.key(stockGraphs[key], "Graph", "")
		if err != nil {
			t.Fatalf("stock graph %s: %v", key, err)
		}
		gotKey, err := gotCan.key(candGraphs[key], "Graph", "")
		if err != nil {
			t.Fatalf("candidate graph %s: %v", key, err)
		}
		if !bytes.Equal(gotKey, wantKey) {
			t.Fatalf("graph %s differs canonically:\nstock=%s\ncand =%s", key, wantKey, gotKey)
		}
	}
	if len(wantCan.unproven) != 0 || len(gotCan.unproven) != 0 {
		t.Fatalf("unproven generation operands: stock=%v candidate=%v", wantCan.unproven, gotCan.unproven)
	}

	// Manifest dependency rows canonical parity (ignoring duplicate script
	// spellings and null-vs-empty containers).
	wantRows := canonicalManifestRows(t, stockManifest, stockIDs)
	gotRows := canonicalManifestRows(t, candManifest, candIDs)
	if !reflect.DeepEqual(gotRows, wantRows) {
		t.Fatalf("dependency manifest differs:\nstock=%+v\ncand =%+v", wantRows, gotRows)
	}
	if !reflect.DeepEqual(sortedStringMapValues(stockManifest.GraphID2Path), sortedStringMapValues(candManifest.GraphID2Path)) {
		t.Fatalf("GraphID2Path values differ: stock=%v cand=%v", stockManifest.GraphID2Path, candManifest.GraphID2Path)
	}
	stockModules := append([]string(nil), stockManifest.ModuleDepend...)
	candModules := append([]string(nil), candManifest.ModuleDepend...)
	slices.Sort(stockModules)
	slices.Sort(candModules)
	if !reflect.DeepEqual(stockModules, candModules) {
		t.Fatalf("ModuleDepend differs: stock=%v cand=%v", stockManifest.ModuleDepend, candManifest.ModuleDepend)
	}
}

func TestParityProjectWithStock(t *testing.T) {
	project := os.Getenv("FC_TEST_PROJECT")
	if project == "" {
		t.Skip("set FC_TEST_PROJECT to a Studio project for T2 project parity")
	}
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := os.Getenv("FC_TEST_EDITORGEN")
	if editorGen == "" {
		editorGen = filepath.Join(project, "Temp", "UGCLanguage", "editorGen")
	}
	work := stageProjectSources(t, filepath.Join(project, "Assets"), editorGen)
	assertParityWithStock(t, work, compilerPath, toolchainDir)
}

func stageProjectSources(t *testing.T, assets, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	err := filepath.WalkDir(assets, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".fcc", ".fcg", ".fcgt":
		default:
			return nil
		}
		rel, err := filepath.Rel(assets, path)
		if err != nil {
			return err
		}
		target := filepath.Join(work, "Assets", rel)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := copyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

func TestParityCorpusWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	corpusRoot, err := filepath.Abs(filepath.Join("..", "..", "testdata", "corpus"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(corpusRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		entry := entry
		t.Run(entry.Name(), func(t *testing.T) {
			work := assembleParityWorkspaceRoot(t, filepath.Join(corpusRoot, entry.Name()), editorGen)
			assertParityWithStock(t, work, compilerPath, toolchainDir)
		})
	}
}

func TestParityImplicitEnumsWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "enums", editorGen)
	if out, err := runStockCompiler(t, work, compilerPath); err != nil {
		t.Fatalf("stock compiler rejected enums fixture: %v\n%s", err, out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	bundle, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
	if err != nil {
		t.Fatalf("emitter failed: %v", err)
	}
	if !bundle.Validation.Valid {
		t.Fatalf("validator rejected emitter bundle: %+v", bundle.Validation)
	}

	stockDir := filepath.Join(work, "compiled")
	stockManifest := readManifestForTest(t, filepath.Join(stockDir, "ScriptManifest.json"))
	candManifest := readManifestForTestBytes(t, bundle.Files[scriptManifestFileName])
	wantEnums := canonicalElementEnums(t, stockManifest.ElementEnumValueIDs)
	gotEnums := canonicalElementEnums(t, candManifest.ElementEnumValueIDs)
	if !reflect.DeepEqual(gotEnums, wantEnums) {
		t.Fatalf("implicit enum dependencies differ:\nstock=%v\ncand =%v", wantEnums, gotEnums)
	}
	if len(gotEnums["29"]) == 0 {
		t.Fatalf("fixture did not exercise VFXType implicit values: %v", gotEnums)
	}
	if !reflect.DeepEqual(sortedStringMapValues(stockManifest.GraphID2Path), sortedStringMapValues(candManifest.GraphID2Path)) {
		t.Fatalf("GraphID2Path values differ: stock=%v cand=%v", stockManifest.GraphID2Path, candManifest.GraphID2Path)
	}

	editor, err := readEditorSnapshot(compilerPath, filepath.Join(work, "EditorGen"))
	if err != nil {
		t.Fatalf("editor snapshot: %v", err)
	}
	stockGID, err := editor.blobID("Enums.fcg")
	if err != nil {
		t.Fatal(err)
	}
	stockGraph := wire.DecodeMsg(wire.UnwrapBlob(mustReadFile(t, filepath.Join(stockDir, stockGID))), "Graph")
	var candGraph *wire.Msg
	for id, rel := range candManifest.GraphID2Path {
		if sourceKeyFromDisplay(rel) != "Enums.fcg" {
			t.Fatalf("unexpected candidate graph path %q", rel)
		}
		candGraph = wire.DecodeMsg(wire.UnwrapBlob(bundle.Files[id]), "Graph")
	}
	if stockGraph == nil || candGraph == nil {
		t.Fatal("missing enums graph")
	}

	bs, err := loadBuiltinSymbol(filepath.Join(toolchainDir, "BuiltinSymbol.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := loadCallables(toolchainDir, bs); err != nil {
		t.Fatal(err)
	}
	roles, err := bs.operandRoles(profileOperandRoles(editor.profile))
	if err != nil {
		t.Fatal(err)
	}
	idx, err := buildProjectIndex(filepath.Join(work, "Assets"), true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	stockIDs, err := assemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	candIDs, err := assemblyBindings(map[string]*wire.Msg{})
	if err != nil {
		t.Fatal(err)
	}
	bindAll := func(ids bindings, graph *wire.Msg) {
		t.Helper()
		graphs := map[string]*wire.Msg{"Enums.fcg": graph}
		if err := bindEditorIDs(ids, editor); err != nil {
			t.Fatalf("editor bindings: %v", err)
		}
		if err := bindAssemblyGenerics(map[string]*wire.Msg{}, ids, bs); err != nil {
			t.Fatalf("generic bindings: %v", err)
		}
		if err := bs.bindPropertyNames(ids); err != nil {
			t.Fatalf("property bindings: %v", err)
		}
		if err := bindStockReceiverTypes(graphs, ids, editor.profile.Symbol.Seed); err != nil {
			t.Fatalf("receiver witness: %v", err)
		}
		if err := bindStockReturnTypes(graphs, idx, bs, editor, ids); err != nil {
			t.Fatalf("return-type witness: %v", err)
		}
	}
	bindAll(stockIDs, stockGraph)
	bindAll(candIDs, candGraph)

	wantCan := canonicalizer{ids: stockIDs, roles: roles, unproven: map[string]bool{}}
	gotCan := canonicalizer{ids: candIDs, roles: roles, unproven: map[string]bool{}}
	wantKey, err := wantCan.key(stockGraph, "Graph", "")
	if err != nil {
		t.Fatalf("stock graph: %v", err)
	}
	gotKey, err := gotCan.key(candGraph, "Graph", "")
	if err != nil {
		t.Fatalf("candidate graph: %v", err)
	}
	if !bytes.Equal(gotKey, wantKey) {
		t.Fatalf("enums graph differs canonically:\nstock=%s\ncand =%s", wantKey, gotKey)
	}
	if len(wantCan.unproven) != 0 || len(gotCan.unproven) != 0 {
		t.Fatalf("unproven generation operands: stock=%v candidate=%v", wantCan.unproven, gotCan.unproven)
	}
}

func canonicalElementEnums(t *testing.T, in map[string]json.RawMessage) map[string][]string {
	t.Helper()
	out := make(map[string][]string, len(in))
	for id, raw := range in {
		var items []string
		if err := json.Unmarshal(raw, &items); err != nil {
			t.Fatalf("ElementEnumValueIDs[%s]: %v", id, err)
		}
		sort.Strings(items)
		out[id] = items
	}
	return out
}

func TestRejectParityInvalidWithStock(t *testing.T) {
	compilerPath, toolchainDir := testToolchain(t)
	editorGen := realEditorGen(t)
	work := assembleParityWorkspace(t, "invalid", editorGen)
	out, stockErr := runStockCompiler(t, work, compilerPath)
	if stockErr == nil {
		t.Fatalf("stock compiler accepted invalid fixture:\n%s", out)
	}
	in := loadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
	_, err := NewBackend().Compile(context.Background(), in, contract.CompileOptions{Workers: 1})
	if err == nil {
		t.Fatal("emitter accepted invalid fixture that stock rejected")
	}
}

func readManifestForTest(t *testing.T, path string) scriptManifest {
	t.Helper()
	return readManifestForTestBytes(t, mustReadFile(t, path))
}

func readManifestForTestBytes(t *testing.T, data []byte) scriptManifest {
	t.Helper()
	var m scriptManifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("manifest decode: %v", err)
	}
	return m
}

func paritySortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func sortedStringMapValues(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, sourceKeyFromDisplay(v))
	}
	slices.Sort(out)
	return out
}

func bindingNameSet(m map[uint64]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for _, v := range m {
		out[v] = true
	}
	return out
}

type canonicalManifestRow struct {
	Scripts, Components, Props, Enums, Events []string
}

func canonicalManifestRows(t *testing.T, m scriptManifest, ids bindings) map[string]canonicalManifestRow {
	t.Helper()
	out := map[string]canonicalManifestRow{}
	for id, row := range m.ScriptDepend {
		src := generation.BlobSourcePath(id)
		if src == "" {
			t.Fatalf("cannot recover source path for manifest key %q", id)
		}
		key := sourceKeyFromDisplay(src)
		var c canonicalManifestRow
		for _, sid := range row.Scripts {
			sp := generation.BlobSourcePath(sid)
			if sp == "" {
				t.Fatalf("cannot recover script path for %q", sid)
			}
			c.Scripts = append(c.Scripts, sourceKeyFromDisplay(sp))
		}
		sort.Strings(c.Scripts)
		c.Scripts = slices.Compact(c.Scripts)
		c.Props = canonicalProps(t, row.PartialPropItems, ids)
		c.Components = canonicalIDs(t, row.ComponentItems, ids[typeSpace], "component")
		c.Enums = canonicalIDs(t, row.EnumItems, ids[typeSpace], "enum")
		c.Events = canonicalIDs(t, row.EventItems, ids[eventSpace], "event")
		out[key] = c
	}
	return out
}

func canonicalProps(t *testing.T, in map[string][]uint64, ids bindings) []string {
	t.Helper()
	var out []string
	for ownerKey, list := range in {
		owner, err := strconv.ParseUint(ownerKey, 10, 64)
		if err != nil {
			t.Fatalf("owner key %q: %v", ownerKey, err)
		}
		ownerName := ids[typeSpace][owner]
		for _, pid := range list {
			propName := ids[propSpace][pid]
			if propName == "" {
				t.Fatalf("unbound property %d in owner %d", pid, owner)
			}
			if ownerName == "" || !strings.HasPrefix(propName, ownerName+".") {
				t.Fatalf("property %q does not belong to owner %d (%q)", propName, owner, ownerName)
			}
			out = append(out, propName)
		}
	}
	sort.Strings(out)
	return out
}

func canonicalIDs(t *testing.T, ids []uint64, names map[uint64]string, space string) []string {
	t.Helper()
	var out []string
	for _, id := range ids {
		name := names[id]
		if name == "" {
			t.Fatalf("unbound %s ID %d", space, id)
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
