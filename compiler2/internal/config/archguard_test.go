package config_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"craftland/compiler2/internal/testenv"
)

// Architecture guards for compiler2 (plan section 2 DAG law). These
// tests are the enforcement mechanism: a new cross-package edge, a
// new ambient-environment read in the core, or a disk read outside
// the designated IO packages fails the suite instead of a review
// comment. Tightening is expected as milestones land; loosening
// requires amending AGENTS.md/plan first.

var importRe = regexp.MustCompile(`"craftland/compiler2/([^"]+)"`)

var allowedEdges = map[string]map[string]bool{
	"internal/contract": {},
	"internal/config":   {"internal/contract": true},
	"internal/dialect":  {},
	"internal/source":   {},
	"internal/lexer":    {"internal/contract": true},
	"internal/ast":      {"internal/contract": true},
	"internal/parser":   {"internal/ast": true, "internal/contract": true, "internal/lexer": true},
	"internal/resolve":  {"internal/ast": true},
	"internal/alloc":    {},
	"internal/diag":     {"internal/contract": true},
	"internal/ir":       {"internal/contract": true},
	"internal/bind": {
		"internal/alloc": true, "internal/ast": true, "internal/cliteral": true, "internal/contract": true,
		"internal/dialect": true, "internal/diag": true, "internal/ir": true, "internal/parser": true,
		"internal/resolve": true, "internal/toolchain": true,
	},
	"internal/cliteral":  {},
	"internal/compwire":  {},
	"internal/parity":    {"internal/compwire": true},
	"internal/toolchain": {"internal/ast": true, "internal/compwire": true, "internal/config": true, "internal/contract": true, "internal/dialect": true, "internal/parser": true, "internal/source": true},
	// emit is a pure encoder over bound IR: it may depend on the
	// wire codec, the span vocabulary and the IR, nothing else.
	"internal/emit": {"internal/cliteral": true, "internal/compwire": true, "internal/contract": true, "internal/ir": true},
	// testenv is shared test infrastructure, never imported by
	// production code; it may assemble real generations (source →
	// toolchain → parser) and locate the host stock toolchain.
	"internal/testenv": {
		"internal/ast": true, "internal/compwire": true, "internal/config": true,
		"internal/dialect": true, "internal/parser": true, "internal/source": true,
		"internal/toolchain": true,
	},
	"cmd/fccompiler": {},
}

func compiler2Root(t *testing.T) string {
	t.Helper()
	return filepath.Join(testenv.RepoRoot(t), "compiler2")
}

func walkGoFiles(t *testing.T, root string, testOnly bool) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		isTest := strings.HasSuffix(d.Name(), "_test.go")
		if isTest != testOnly {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func relPkg(root, path string) string {
	rel, err := filepath.Rel(root, filepath.Dir(path))
	if err != nil {
		return ""
	}
	return filepath.ToSlash(rel)
}

func TestArchGuardImportDAG(t *testing.T) {
	root := compiler2Root(t)
	seenPkg := map[string]bool{}
	for _, f := range walkGoFiles(t, root, false) {
		pkg := relPkg(root, f)
		seenPkg[pkg] = true
		allowed, known := allowedEdges[pkg]
		if !known {
			t.Errorf("%s: package %q missing from DAG allowlist", f, pkg)
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range importRe.FindAllStringSubmatch(string(raw), -1) {
			if !allowed[m[1]] {
				t.Errorf("%s: import %q not allowed for %s (DAG law)", f, m[1], pkg)
			}
		}
	}
	_ = seenPkg
}

// TestArchGuardNoAmbientEnvInCore: only adapters (cmd) may read the
// process environment. Core packages receive config as data.
func TestArchGuardNoAmbientEnvInCore(t *testing.T) {
	root := compiler2Root(t)
	for _, f := range walkGoFiles(t, root, false) {
		pkg := relPkg(root, f)
		if pkg == "cmd/fccompiler" || strings.HasPrefix(pkg, "cmd/") {
			continue
		}
		// testenv resolves host test inputs (env-selected stock
		// toolchain paths) by design; it is not production code.
		if pkg == "internal/testenv" {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if strings.Contains(src, "os.Getenv") || strings.Contains(src, "os.Environ(") {
			t.Errorf("%s: core package must not read process environment (adapter builds config.Config)", f)
		}
	}
}

// TestArchGuardDiskReadsOnlyAtEdges: os.ReadFile/os.Open may appear
// only in source, toolchain, dialect (descriptor file loader) and
// testenv. Pure stages consume already-loaded bytes.
func TestArchGuardDiskReadsOnlyAtEdges(t *testing.T) {
	root := compiler2Root(t)
	allowed := map[string]bool{
		"internal/source":    true,
		"internal/toolchain": true,
		"internal/dialect":   true,
		"internal/testenv":   true,
		// parity reads stock output directories by design (it is a
		// test/tooling package, never on the compile hot path).
		"internal/parity": true,
		"cmd/fccompiler":  true,
	}
	for _, f := range walkGoFiles(t, root, false) {
		pkg := relPkg(root, f)
		if allowed[pkg] {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(raw)
		if strings.Contains(src, "os.ReadFile") || strings.Contains(src, "os.Open(") {
			t.Errorf("%s: disk reads belong in source/toolchain/dialect only", f)
		}
	}
}

// TestArchGuardNoANTLR: compiler2 production code must never import
// the ANTLR runtime/generated parser (oracle lives in lab/).
func TestArchGuardNoANTLR(t *testing.T) {
	root := compiler2Root(t)
	for _, f := range walkGoFiles(t, root, false) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "antlr") {
			t.Errorf("%s: ANTLR must not enter compiler2 production code", f)
		}
	}
}

// TestArchGuardNoArchaeology: production code must not carry
// provenance/history commentary (the debt register in
// .agents/plan/COMPILER-V2-DEBT-REGISTER.md is the single home for
// such notes). Word-boundary patterns avoid matching ordinary words
// like "imported" or "reported".
var archaeologyRe = regexp.MustCompile(`(?i)\blegacy\b|\bported\b|\bcopied from\b|\bformer fcwrap\b|\btranscribed from\b`)

func TestArchGuardNoArchaeology(t *testing.T) {
	root := compiler2Root(t)
	for _, f := range walkGoFiles(t, root, false) {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := archaeologyRe.FindString(string(raw)); m != "" {
			t.Errorf("%s: archaeology/provenance reference %q (see debt register)", f, m)
		}
	}
}

// TestArchGuardNoHardcodedIntrinsicNames: wire intrinsic API
// names are descriptor data (dialect.Intrinsics), resolved to IDs
// through the mirror at Session build. Bind/emit production code
// must not spell them as literals.
func TestArchGuardNoHardcodedIntrinsicNames(t *testing.T) {
	root := compiler2Root(t)
	banned := []string{
		`"ListGetElement"`, `"ListSetElement"`, `"MapGetValue"`, `"SetElement"`,
		`"GetReplicationData"`, `"SetReplicationData"`, `"Connect"`,
	}
	for _, pkg := range []string{"internal/bind", "internal/emit"} {
		for _, f := range walkGoFiles(t, filepath.Join(root, filepath.FromSlash(pkg)), false) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			src := string(raw)
			for _, b := range banned {
				if strings.Contains(src, b) {
					t.Errorf("%s: hardcoded intrinsic name %s (use descriptor Intrinsics)", f, b)
				}
			}
		}
	}
}

func TestArchGuardNoSharedUtilDirs(t *testing.T) {
	root := compiler2Root(t)
	for _, p := range []string{"shared", "util", "internal/shared", "internal/util"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			t.Errorf("compiler2/%s must not exist; shared test infra is internal/testenv only", p)
		}
	}
}
