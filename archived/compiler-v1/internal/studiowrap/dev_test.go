package studiowrap

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/testenv"
)

func mapEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestParseConfigFlagPrecedenceOverEnvAndDefaults(t *testing.T) {
	env := mapEnv(map[string]string{
		"FC_BACKEND_ROOT":      "/env/root",
		"FC_BACKEND_ASSETS":    "/env/Assets",
		"FC_BACKEND_EDITORGEN": "/env/editorGen",
		"FC_BACKEND_COMPILER":  "/env/fccompile.exe",
		"FC_BACKEND_TOOLCHAIN": "/env/toolchain",
		"FC_BACKEND_OUT":       "/env/out",
		"FC_BACKEND_CACHE":     "/env/cache",
		"FC_BACKEND_PROOF":     "/env/proof.json",
		"FC_BACKEND_WORKERS":   "many",
		"FC_BACKEND_DEBUG":     "1",
		"FC_BACKEND_OPTIMIZE":  "true",
		"FC_BACKEND_KIND":      "publish",
		"FC_BACKEND_PROFILES":  "/env/profiles.json",
		"FC_BACKEND_DIALECT":   "env-dialect",
	})
	args := []string{
		"-assets", "/flag/Assets",
		"-editorGen", "/flag/editorGen",
		"-compiler", "/flag/fccompile.exe",
		"-out", "/flag/out",
		"-cache", "/flag/cache",
		"-workers", "3",
		"-debug=false",
		"-kind", "preview",
		"-profiles", "/flag/profiles.json",
		"-dialect", "flag-dialect",
	}
	cfg, err := parseDevConfig(args, env, io.Discard)
	if err != nil {
		t.Fatalf("parseConfig: %v", err)
	}
	if cfg.assets != "/flag/Assets" || cfg.editorGen != "/flag/editorGen" ||
		cfg.compilerPath != "/flag/fccompile.exe" || cfg.out != "/flag/out" ||
		cfg.cache != "/flag/cache" || cfg.workers != 3 ||
		cfg.profiles != "/flag/profiles.json" || cfg.dialect != "flag-dialect" ||
		cfg.kind != contract.InvocationPreview {
		t.Fatalf("flag values did not win: %+v", cfg)
	}
	if cfg.root != "/env/root" || cfg.toolchain != "/env/toolchain" ||
		cfg.proof != "/env/proof.json" || !cfg.optimize || cfg.debug {
		t.Fatalf("env/default resolution wrong: %+v", cfg)
	}

	// Defaults derive root from assets and toolchain from compiler.
	projectRoot := t.TempDir()
	assets := filepath.Join(projectRoot, "Assets")
	compilerPath := filepath.Join(t.TempDir(), "tools", "fccompile.exe")
	defaults, err := parseDevConfig([]string{
		"-assets", assets, "-editorGen", filepath.Join(projectRoot, "editorGen"),
		"-compiler", compilerPath, "-out", filepath.Join(projectRoot, "out"),
	}, mapEnv(nil), io.Discard)
	if err != nil {
		t.Fatalf("defaults parse: %v", err)
	}
	if defaults.root != projectRoot || defaults.toolchain != filepath.Dir(compilerPath) ||
		defaults.workers != parallel.DefaultWorkers() || defaults.kind != contract.InvocationPreview ||
		defaults.cache != "" || defaults.debug || defaults.optimize {
		t.Fatalf("defaults = %+v (want workers=%d)", defaults, parallel.DefaultWorkers())
	}

	legacy, err := parseDevConfig([]string{
		"-assets", "/p/Assets", "-editorGen", "/p/eg", "-compiler", "/p/fc", "-out", "/p/out",
	}, mapEnv(map[string]string{"FC_BACKEND_PARSE_CACHE": "/legacy/cache"}), io.Discard)
	if err != nil || legacy.cache != "/legacy/cache" {
		t.Fatalf("legacy parse cache env = %+v, %v", legacy, err)
	}
	flagLegacy, err := parseDevConfig([]string{
		"-assets", "/p/Assets", "-editorGen", "/p/eg", "-compiler", "/p/fc", "-out", "/p/out",
		"-parseCache", "/flag/cache",
	}, mapEnv(nil), io.Discard)
	if err != nil || flagLegacy.cache != "/flag/cache" {
		t.Fatalf("legacy parse cache flag = %+v, %v", flagLegacy, err)
	}
}

func TestParseConfigRejectsInvalidValues(t *testing.T) {
	base := []string{
		"-assets", "/p/Assets", "-editorGen", "/p/eg", "-compiler", "/p/fc", "-out", "/p/out",
	}
	cases := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"missing required", []string{"-assets", "/p/Assets"}, nil},
		{"unexpected arg", append(append([]string{}, base...), "extra"), nil},
		{"bad worker flag", append(append([]string{}, base...), "-workers", "0"), nil},
		{"bad worker env", base, map[string]string{"FC_BACKEND_WORKERS": "many"}},
		{"bad kind flag", append(append([]string{}, base...), "-kind", "bogus"), nil},
		{"bad kind env", base, map[string]string{"FC_BACKEND_KIND": "bogus"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseDevConfig(tc.args, mapEnv(tc.env), io.Discard); err == nil {
				t.Fatal("expected parse error")
			}
		})
	}
}

func TestRunDevWarnsOnPublishKind(t *testing.T) {
	var stdout, stderr bytes.Buffer
	args := []string{
		"-assets", "assets", "-editorGen", "egen", "-compiler", "compiler.exe",
		"-out", "out", "-kind", "publish",
	}
	code := RunDev(args, mapEnv(nil), &stdout, &stderr)
	if code == 0 {
		t.Fatalf("RunDev with publish kind on nonexistent inputs = %d, want failure after warning", code)
	}
	if !strings.Contains(stderr.String(), "kind=publish") {
		t.Fatalf("stderr must warn that dev kind=publish still uses the toolchain emitter, got: %s", stderr.String())
	}
}

func TestRunHelpAndUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := RunDev([]string{"-h"}, mapEnv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("run(-h) = %d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunDev(nil, mapEnv(nil), &stdout, &stderr); code != 2 {
		t.Fatalf("run(no args) = %d, want 2", code)
	}
}

func TestRunHermeticCompileWithAlternateProfiles(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(tc.Registry.All())
	if err != nil {
		t.Fatal(err)
	}
	profiles := filepath.Join(t.TempDir(), "profiles.json")
	if err := os.WriteFile(profiles, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "compiler", "testdata", "fixtures", "mini")
	out := t.TempDir()
	cacheDir := filepath.Join(t.TempDir(), "cache")
	proofPath := filepath.Join(t.TempDir(), "proof.json")
	args := []string{
		"-root", project,
		"-assets", filepath.Join(project, "Assets"),
		"-editorGen", editorGen,
		"-compiler", tc.CompilerPath,
		"-toolchain", tc.Dir,
		"-out", out,
		"-cache", cacheDir,
		"-workers", "2",
		"-profiles", profiles,
		"-dialect", "hermetic-test-1.0",
		"-proof", proofPath,
	}
	var stdout, stderr bytes.Buffer
	if code := RunDev(args, mapEnv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("run exit %d, stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(out, "ScriptManifest.json")); err != nil {
		t.Fatalf("compiled output missing manifest: %v", err)
	}
	report, err := os.ReadFile(proofPath)
	if err != nil {
		t.Fatalf("proof file: %v", err)
	}
	var decoded struct {
		Identity contract.BundleIdentity `json:"identity"`
		Proof    contract.Proof          `json:"proof"`
		Files    int                     `json:"files"`
	}
	if err := json.Unmarshal(report, &decoded); err != nil {
		t.Fatalf("proof decode: %v", err)
	}
	if decoded.Identity.DialectID != "hermetic-test-1.0" || decoded.Files == 0 || decoded.Proof.Identity != decoded.Identity {
		t.Fatalf("proof report = %+v", decoded)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr on success: %q", stderr.String())
	}
}
