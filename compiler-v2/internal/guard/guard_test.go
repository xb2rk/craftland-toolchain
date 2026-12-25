package guard_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestImportBoundaries enforces the compiler-v2 architecture DAG.
//
// Why a test (not a doc): boundaries rot quietly. A failing test makes a wrong
// dependency visible at the moment it is introduced, which is the whole point of
// "big-bang by layer, small interfaces".
//
// Rules (M0):
//   - no imports of v1 / compiler2 modules (reboot is clean-room)
//   - package dependency direction follows the DAG:
//     syntax -> {source, ir, diag}
//     sema   -> {source, ir, diag, alloc}
//     lowering -> {ir, diag, model, alloc}
//     backend/ob56 -> {ir, diag, model, alloc}
//     validate -> {diag, model}                (independent of emit/bind)
//     driver -> may wire the layers (orchestrator)
//     diag/source/ir/model/alloc/cache/conformance stay low / leaf-ish
func TestImportBoundaries(t *testing.T) {
	root := moduleRoot(t)

	type rule struct {
		// allowed is the set of internal packages (suffixes under internal/) that
		// this package may import. nil means "no internal imports allowed".
		allowed map[string]bool
		// allowAnyInternal lets the orchestrator wire layers without listing every
		// one here. Use sparingly; most packages must be explicit.
		allowAnyInternal bool
	}

	internal := func(names ...string) map[string]bool {
		m := make(map[string]bool, len(names))
		for _, n := range names {
			m[n] = true
		}
		return m
	}

	rules := map[string]rule{
		"diag":        {allowed: internal()},
		"source":      {allowed: internal("diag")},
		"ir":          {allowed: internal("diag")},
		"model":       {allowed: internal()},
		"wire":        {allowed: internal("model")},
		"alloc":       {allowed: internal("ir")},
		"cache":       {allowed: internal()},
		"conformance": {allowed: internal()},
		"conformance/oracle": {allowed: internal()},
		"conformance/facts":  {allowed: internal()},
		"conformance/compare":{allowed: internal("model", "wire")},
		"conformance/corpus": {allowed: internal()},
		"compwire":    {allowed: internal()},
		"syntax":      {allowed: internal("source", "ir", "diag")},
		"sema":        {allowed: internal("source", "ir", "diag", "alloc")},
		"lowering":    {allowed: internal("ir", "diag", "model", "alloc")},
		"backend/ob56": {allowed: internal("ir", "diag", "compwire", "wire")},
		"validate":    {allowed: internal("diag", "model", "wire", "compwire")},
		// driver is the composition root; it may depend on internal packages.
		// It still must not import v1/compiler2 (checked separately below).
		"driver": {allowAnyInternal: true},
		"guard":  {allowAnyInternal: true}, // test-only; scans files, no prod deps
	}

	var violations []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			// Skip VCS/build junk; the module is small so a full walk is cheap.
			name := d.Name()
			if name == ".git" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		// Enforce production boundaries only. Tests are harnesses that may compose
		// layers (e.g. sema tests parse fixtures via syntax) without making prod code
		// depend across forbidden edges.
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)

		pkg, ok := packageKey(rel)

		imports, err := parseImports(path)
		if err != nil {
			return err
		}

		for _, imp := range imports {
			// Hard ban: never depend on the old compiler modules.
			// This applies everywhere in compiler-v2, including cmd/.
			if strings.Contains(imp, "craftland/compiler/") || strings.Contains(imp, "craftland/compiler2") {
				violations = append(violations, rel+": forbidden import of old module: "+imp)
				continue
			}

			if !ok {
				// Outside governed internal packages (e.g. cmd/): only the old-module ban applies.
				continue
			}

			// Only police internal compiler-v2 dependencies here; stdlib and third-party
			// (none today) are outside this DAG.
			const selfPrefix = "craftland/compiler-v2/internal/"
			if !strings.HasPrefix(imp, selfPrefix) {
				continue
			}
			dep := strings.TrimPrefix(imp, selfPrefix)

			r, governed := rules[pkg]
			if !governed {
				// Unknown internal package: force the author to declare its place in the DAG.
				violations = append(violations, rel+": package "+pkg+" has no boundary rule (add it to guard_test.go)")
				continue
			}
			if r.allowAnyInternal {
				continue
			}
			if !r.allowed[dep] {
				violations = append(violations, rel+": "+pkg+" may not import "+dep)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}

	sort.Strings(violations)
	if len(violations) > 0 {
		t.Fatalf("import boundary violations (%d):\n- %s", len(violations), strings.Join(violations, "\n- "))
	}
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	// Walk up from this test file's working dir until we find compiler-v2/go.mod.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("wd: %v", err)
	}
	dir := wd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			// Make sure it's the compiler-v2 module, not the repo root.
			b, readErr := os.ReadFile(filepath.Join(dir, "go.mod"))
			if readErr == nil && strings.Contains(string(b), "craftland/compiler-v2") {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not locate compiler-v2/go.mod from " + wd)
		}
		dir = parent
	}
}

// packageKey maps a repo-relative file path to the boundary key used in rules.
// It only governs compiler-v2/internal/* and compiler-v2/cmd/*.
func packageKey(relSlash string) (string, bool) {
	const prefix = "internal/"
	if !strings.HasPrefix(relSlash, prefix) {
		// cmd is allowed to import driver etc; we don't police cmd beyond the old-module ban,
		// which is handled before this function returns for internal-only rules.
		if strings.HasPrefix(relSlash, "cmd/") {
			return "cmd", false
		}
		return "", false
	}
	rest := strings.TrimPrefix(relSlash, prefix)
	// The package key is the directory of the file relative to internal/.
	dir := pathDir(rest)
	// Normalize to slash form.
	dir = filepath.ToSlash(dir)
	if dir == "." || dir == "" {
		return "", false
	}
	return dir, true
}

func pathDir(slashPath string) string {
	i := strings.LastIndex(slashPath, "/")
	if i < 0 {
		return "."
	}
	return slashPath[:i]
}

func parseImports(path string) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(f.Imports))
	for _, im := range f.Imports {
		// import path literal includes quotes
		p := strings.Trim(im.Path.Value, "\"")
		out = append(out, p)
	}
	return out, nil
}
