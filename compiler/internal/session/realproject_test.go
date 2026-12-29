package session_test

// Real-project smoke (env-gated): compiles the named real
// projects through session.Compile with the stock mirror and
// each project's own editor snapshot. Skips unless
// CRAFTLAND_PROJECTS_ROOT points at the projects root.
//
// The test asserts the properties that must hold regardless
// of candidate completeness — no panic, deterministic output
// when a compile succeeds — and logs the diagnostic census
// when it does not. Candidate-vs-stock field parity on these
// projects is measured by running stock into a temp dir and
// setting CRAFTLAND_STOCK_OUT_<KEY> to it (see
// TestRealProjectStockCompare); without that env the compare
// subtest skips rather than guessing.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"craftland/compiler/internal/assembly"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/frontend/parser"
	"craftland/compiler/internal/parity"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

func stockReleaseDir(t *testing.T) string {
	t.Helper()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("no user cache dir: %v", err)
	}
	dir := filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	if _, err := os.Stat(filepath.Join(dir, "BuiltinSymbol.json")); err != nil {
		t.Skipf("stock release unavailable at %s: %v", dir, err)
	}
	return dir
}

func loadGeneration(t *testing.T, projectRoot string) (*toolchain.Generation, *toolchain.EditorSnapshot) {
	t.Helper()
	release := stockReleaseDir(t)
	mirror, _, err := toolchain.LoadMirror(os.DirFS(release), "BuiltinSymbol.json", "")
	if err != nil {
		t.Fatalf("mirror: %v", err)
	}
	entries, err := os.ReadDir(release)
	if err != nil {
		t.Fatal(err)
	}
	libs := []source.File{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".fcc") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(release, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		libs = append(libs, source.File{Path: e.Name(), Bytes: data})
	}
	sort.Slice(libs, func(i, j int) bool { return libs[i].Path < libs[j].Path })

	editorDir := filepath.Join(projectRoot, "Temp", "UGCLanguage", "editorGen")
	var ed *toolchain.EditorSnapshot
	if _, statErr := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); statErr == nil {
		var loadErr error
		ed, _, _, _, loadErr = toolchain.LoadEditorSnapshot(os.DirFS(editorDir), "EditorGenSymbol.json", "", toolchain.DefaultEditorContract())
		if loadErr != nil {
			t.Fatalf("editor snapshot: %v", loadErr)
		}
	} else {
		t.Logf("no editor snapshot under %s; compiling without editor tier", editorDir)
	}
	editorLibs := []source.File{}
	if edEntries, err := os.ReadDir(editorDir); err == nil {
		for _, e := range edEntries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".fcc") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(editorDir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			editorLibs = append(editorLibs, source.File{Path: e.Name(), Bytes: data})
		}
	}
	sort.Slice(editorLibs, func(i, j int) bool { return editorLibs[i].Path < editorLibs[j].Path })
	gen := toolchain.NewGenerationFull("real", mirror, libs, editorLibs, "", ed)
	return gen, ed
}

func loadProjectFiles(t *testing.T, projectRoot string) []source.File {
	t.Helper()
	assets := filepath.Join(projectRoot, "Assets")
	files := []source.File{}
	err := filepath.WalkDir(assets, func(p string, d os.DirEntry, err error) error {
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
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(projectRoot, p)
		if err != nil {
			return err
		}
		files = append(files, source.File{Path: filepath.ToSlash(rel), Bytes: data})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// TestStockRejectParity compiles the lab stock-oracle reject
// fixtures (S014/S015/S017, stock exit=1 per
// lab/stock-oracle/expected/matrix.jsonl) through session
// with the PVZ editor pin and requires rejection. Env-gated:
// needs CRAFTLAND_PROJECTS_ROOT for the pin + stock mirror.
func TestStockRejectParity(t *testing.T) {
	root := os.Getenv("CRAFTLAND_PROJECTS_ROOT")
	if root == "" {
		t.Skip("CRAFTLAND_PROJECTS_ROOT unset")
	}
	pvzRoot := filepath.Join(root, "PlantsVsZombiesFCC")
	if _, err := os.Stat(pvzRoot); err != nil {
		t.Skipf("PVZ project unavailable: %v", err)
	}
	gen, ed := loadGeneration(t, pvzRoot)
	fixtureRoot := filepath.Join("..", "..", "..", "lab", "stock-oracle", "fixtures")
	for _, tc := range []struct{ name, code string }{
		{"S014_platform_reject", "Error_CallNonServerMetaWithServer"},
		{"S015_readonly_reject", "Error_AssignmentTypeNotMatch"},
		{"S017_async_result_reject", "Error_NoReturnInAsyncFunc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(fixtureRoot, tc.name)
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Skipf("fixture unavailable: %v", err)
			}
			files := []source.File{}
			for _, e := range entries {
				ext := strings.ToLower(filepath.Ext(e.Name()))
				if ext != ".fcg" && ext != ".fcc" {
					continue
				}
				data, err := os.ReadFile(filepath.Join(dir, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				files = append(files, source.File{Path: "Assets/" + e.Name(), Bytes: data})
			}
			req := session.Request{Generation: gen, Files: files, Mode: session.ModeFull, Manifest: true}
			if ed != nil {
				req.Gate.Enforce = ed.Contract.EnforcePlatform
			}
			res := session.Compile(req)
			if !res.Diags.HasErrors() {
				t.Fatalf("stock rejects %s (%s) but candidate accepted it (bundle=%v)", tc.name, tc.code, res.Bundle.Names())
			}
			t.Logf("%s rejected by candidate with %d diags (stock code %s)", tc.name, len(res.Diags.Items()), tc.code)
		})
	}
}

var realProjects = []struct{ key, dir, stockEnv string }{
	{"pvz", "PlantsVsZombiesFCC", "CRAFTLAND_STOCK_OUT_PVZ"},
	{"fishit", "fish-it", "CRAFTLAND_STOCK_OUT_FISHIT"},
	{"digapet", "DigAPet", "CRAFTLAND_STOCK_OUT_DIGAPET"},
	{"lethalrun", "LethalRun", "CRAFTLAND_STOCK_OUT_LETHALRUN"},
	{"plantsvspet", "plantsvspet", "CRAFTLAND_STOCK_OUT_PLANTSVSPET"},
	{"stealapet", "stealapet", "CRAFTLAND_STOCK_OUT_STEALAPET"},
}

func TestRealProjectCompile(t *testing.T) {
	root := os.Getenv("CRAFTLAND_PROJECTS_ROOT")
	if root == "" {
		t.Skip("CRAFTLAND_PROJECTS_ROOT unset")
	}
	for _, proj := range realProjects {
		t.Run(proj.key, func(t *testing.T) {
			projectRoot := filepath.Join(root, proj.dir)
			if _, err := os.Stat(filepath.Join(projectRoot, "Assets")); err != nil {
				t.Skipf("project %s unavailable: %v", proj.dir, err)
			}
			gen, ed := loadGeneration(t, projectRoot)
			files := loadProjectFiles(t, projectRoot)
			req := session.Request{
				Generation: gen,
				Files:      files,
				Mode:       session.ModeFull,
				Manifest:   true,
			}
			if ed != nil {
				req.Gate.Enforce = ed.Contract.EnforcePlatform
			}
			res := session.Compile(req)
			diags := res.Diags.Items()
			t.Logf("%s: %d source files, diags=%d bundleFiles=%d", proj.key, len(files), len(diags), len(res.Bundle.Files))
			byRule := map[string]int{}
			for _, d := range diags {
				byRule[string(d.Rule)]++
			}
			rules := make([]string, 0, len(byRule))
			for r := range byRule {
				rules = append(rules, r)
			}
			sort.Strings(rules)
			sample := map[string]string{}
			for _, d := range diags {
				if _, ok := sample[string(d.Rule)]; !ok {
					sample[string(d.Rule)] = d.Message
				}
			}
			for _, r := range rules {
				t.Logf("  diag %s x%d (e.g. %s)", r, byRule[r], sample[r])
			}
			byMsg := map[string]int{}
			for _, d := range diags {
				byMsg[d.Message]++
			}
			type msgCount struct {
				msg string
				n   int
			}
			msgs := make([]msgCount, 0, len(byMsg))
			for m, n := range byMsg {
				msgs = append(msgs, msgCount{m, n})
			}
			sort.Slice(msgs, func(i, j int) bool {
				if msgs[i].n != msgs[j].n {
					return msgs[i].n > msgs[j].n
				}
				return msgs[i].msg < msgs[j].msg
			})
			for i, mc := range msgs {
				if i >= 12 {
					break
				}
				t.Logf("  topmsg x%d %s", mc.n, mc.msg)
			}
			if os.Getenv("CRAFTLAND_DIAG_DETAIL") != "" {
				byPath := map[string][]byte{}
				for _, f := range files {
					byPath[f.Path] = f.Bytes
				}
				samples := map[string]int{}
				for _, d := range diags {
					if samples[d.Message] >= 3 {
						continue
					}
					samples[d.Message]++
					sp := d.Span
					line := ""
					if data, ok := byPath[sp.Path]; ok && sp.StartLine > 0 {
						lines := strings.Split(string(data), "\n")
						if sp.StartLine-1 < len(lines) {
							line = strings.TrimSpace(lines[sp.StartLine-1])
						}
					}
					t.Logf("  detail msg=%q span=%s:%d:%d :: %s", d.Message, sp.Path, sp.StartLine, sp.StartCol, line)
				}
			}
			for i, d := range diags {
				if i >= 5 {
					break
				}
				t.Logf("  first: %s %s", d.Rule, d.Message)
			}
			if diags == nil || len(diags) == 0 {
				res2 := session.Compile(req)
				if len(res2.Bundle.Files) != len(res.Bundle.Files) {
					t.Fatalf("nondeterministic bundle size %d vs %d", len(res.Bundle.Files), len(res2.Bundle.Files))
				}
				for name, data := range res.Bundle.Files {
					if string(res2.Bundle.Files[name]) != string(data) {
						t.Fatalf("nondeterministic bundle file %s", name)
					}
				}
				t.Logf("%s: deterministic across two compiles", proj.key)
			}
		})
	}
}

type retOracle struct {
	builtin  map[uint64]string
	declared map[string]string
}

func (o retOracle) BuiltinReturnClass(op uint64) (string, bool) {
	v, ok := o.builtin[op]
	return v, ok
}

func (o retOracle) DeclaredReturnClass(fileKey, name string) (string, bool) {
	v, ok := o.declared[fileKey+"\x00"+name]
	return v, ok
}

// buildRetOracle mirrors session.Compile's registry
// construction to harvest return-class tables for parity
// witness binding (Phase 8 D2). Class keys are
// allocator-independent semantic strings, so a second
// registry built here agrees with the compile's own.
func buildRetOracle(t *testing.T, gen *toolchain.Generation, ed *toolchain.EditorSnapshot, files []source.File) retOracle {
	t.Helper()
	parse := func(srcs []source.File) []*ast.File {
		bag := &contract.Bag{}
		out := make([]*ast.File, 0, len(srcs))
		for i, f := range srcs {
			f.ID = contract.FileID(i + 1)
			if p := parser.ParseFile(f, bag); p != nil {
				out = append(out, p)
			}
		}
		return out
	}
	reg := sema.Build(parse(files), parse(gen.Libs), parse(gen.EditorLibs), ed)
	reg.AttachMirror(gen.Mirror)
	declared := map[string]string{}
	for k, v := range reg.DeclaredReturnClasses() {
		path, name, _ := strings.Cut(k, "\x00")
		declared[assembly.DisplayPath(path)+"\x00"+name] = v
	}
	return retOracle{builtin: reg.BuiltinReturnClasses(), declared: declared}
}

func TestRealProjectStockCompare(t *testing.T) {
	root := os.Getenv("CRAFTLAND_PROJECTS_ROOT")
	if root == "" {
		t.Skip("CRAFTLAND_PROJECTS_ROOT unset")
	}
	for _, proj := range realProjects {
		stockOut := os.Getenv(proj.stockEnv)
		if stockOut == "" {
			continue
		}
		t.Run(proj.key, func(t *testing.T) {
			projectRoot := filepath.Join(root, proj.dir)
			gen, ed := loadGeneration(t, projectRoot)
			files := loadProjectFiles(t, projectRoot)
			req := session.Request{Generation: gen, Files: files, Mode: session.ModeFull, Manifest: true}
			if ed != nil {
				req.Gate.Enforce = ed.Contract.EnforcePlatform
			}
			res := session.Compile(req)
			if res.Diags.HasErrors() {
				t.Skipf("candidate compile has %d diags; stock compare needs a bundle (first: %v)", len(res.Diags.Items()), res.Diags.Items()[0].Message)
			}
			stockFiles := map[string][]byte{}
			entries, err := os.ReadDir(stockOut)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				data, err := os.ReadFile(filepath.Join(stockOut, e.Name()))
				if err != nil {
					t.Fatal(err)
				}
				stockFiles[e.Name()] = data
			}
			// Schema gate (Phase 8R Inc10): stock fields the
			// wire schemas do not claim are infrastructure
			// drift, hard-fail here rather than logging as
			// semantic diffs.
			if gaps := parity.UnknownFields(stockFiles); len(gaps) > 0 {
				for _, g := range gaps {
					t.Errorf("stock schema gap: %s", g)
				}
			}
			oracle := buildRetOracle(t, gen, ed, files)
			rep := parity.Compare(stockFiles, res.Bundle.Files, ed, oracle)
			t.Logf("%s vs stock: %s", proj.key, rep.Summary())
			for _, d := range rep.AssemblyDiffs {
				if len(d) > 220 {
					d = d[:220]
				}
				t.Logf("  assembly diff: %s", d)
			}
			for _, d := range rep.GraphDiffs {
				if len(d) > 220 {
					d = d[:220]
				}
				t.Logf("  graph diff: %s", d)
			}
			for _, d := range rep.ManifestDiffs {
				if len(d) > 220 {
					d = d[:220]
				}
				t.Logf("  manifest diff: %s", d)
			}
		})
	}
}
