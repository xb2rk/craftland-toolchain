// Package testenv builds the hermetic toolchain/EditorGen fixture used by
// T1 tests. It never reads the stock compiler or a Studio installation.
package testenv

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
	"craftland/compiler/internal/snapshot"
)

// Toolchain is a pinned fixture toolchain plus the matching dialect registry.
type Toolchain struct {
	CompilerPath string
	Dir          string
	Registry     *dialect.Registry
}

// NewToolchain loads compiler/testdata/toolchain and derives a test-only
// profile from its exact file hashes.
func NewToolchain(repoRoot string) (Toolchain, error) {
	dir := filepath.Join(repoRoot, "compiler", "testdata", "toolchain")
	compilerPath := filepath.Join(dir, "fccompile_test.bin")
	tc, _, _, err := generation.ReadToolchain(compilerPath)
	if err != nil {
		return Toolchain{}, fmt.Errorf("read hermetic toolchain: %w", err)
	}
	profile := generation.Compatibility{
		Toolchain: tc,
		Version:   "hermetic-test-1.0",
		Schema:    "hermetic-test-schema",
		Adapter:   "fcc-v1",
		Floor:     100000,
		Roles: map[string]generation.OperandRole{
			"DispatchEvent": {Space: "event", Position: 0},
		},
		Opcodes: hermeticOpcodes(),
	}
	descriptor := dialect.Descriptor{
		ID:              "hermetic-test-1.0",
		CompilerVersion: "hermetic-test-1.0",
		GrammarVersion:  "cc12-antlr4.9.3",
		Profile:         profile,
		Features:        dialect.Features{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true},
		WireSchema:      "ob56-wire-1",
		Opcodes:         hermeticOpcodes(),
		CarrierPins:     hermeticCarrierPins(),
		ImplicitEnumValues: map[string]dialect.EnumValue{
			"VFXType.FrozenGrenade": {Name: "FrozenGrenade", String: "UGC_T_37_WZY_WS_VFX4", IsString: true, LocalType: 380},
			"VFXType.Thunder":       {Name: "Thunder", String: "WS_VFX_THUNDER", IsString: true, LocalType: 380},
		},
	}
	registry, err := dialect.NewRegistry([]dialect.Descriptor{descriptor})
	if err != nil {
		return Toolchain{}, fmt.Errorf("build hermetic dialect registry: %w", err)
	}
	return Toolchain{CompilerPath: compilerPath, Dir: dir, Registry: registry}, nil
}

// hermeticOpcodes returns the opcode table for the hermetic fixture
// (identical numbers to the reviewed OB56 table; the fixture mirror
// and wire shape mirror OB56 by construction).
func hermeticOpcodes() map[string]uint64 {
	return map[string]uint64{
		"SetLocalVarByIndex": 94, "GetLocalVarByIndex": 95, "BitwiseCommon": 117,
		"ProcessCtlIf": 1001, "ProcessCtlReturn": 1006, "CodeBlock": 1011,
		"InvokeLocalFunc": 1014, "Compare": 1060, "Arithmetic": 1061, "Not": 1065,
		"DefLocalVar": 2004, "SetSelfGraphProperty": 2013, "GetSelfGraphProperty": 2014,
		"InvokeFunctionValue": 55, "StartFunctionValue": 56,
		"ProcessCtlForIndex": 1002, "ProcessCtlBreak": 1004, "ProcessCtlContinue": 1005,
		"ProcessCtlWhile": 1007, "InvokeGraphFunc": 1012, "StartGraphFunc": 1013,
		"InvokeLocalFuncAsync": 1015, "ProcessCtlForRange": 1020,
		"SetGraphField": 2002, "GetGraphField": 2003, "ThisEntity": 10000, "GlobalEntity": 10002,
	}
}

func hermeticCarrierPins() map[string]uint64 {
	return map[string]uint64{
		"object": 0, "bool": 2, "int": 3, "float": 4, "string": 5, "Vector3": 6,
		"Color": 87, "Vector2": 159, "int64": 108, "Type": 1027,
		"Component": 164, "EventID": 358, "Property": 180,
	}
}

// WriteEditorGen writes a minimal deterministic EditorGen snapshot.
func WriteEditorGen(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	symbol := `{"NameSpace":{"Name":"AAAA","UIDSeed":100017},"FileSpaces":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "EditorGenSymbol.json"), []byte(symbol), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "EditorGenLib.fcc"), nil, 0o644)
}

// Load prepares one hermetic fixture with the matching generation context.
func Load(repoRoot, fixture, editorGen string, tc Toolchain) (contract.PreparedInputs, *generation.Context, error) {
	root := filepath.Join(repoRoot, "compiler", "testdata", "fixtures", fixture)
	return LoadProject(root, editorGen, tc)
}

// LoadProject prepares an arbitrary project root with the hermetic
// toolchain. ProjectID is the root directory name so repeated loads of the
// same tree remain stable.
func LoadProject(root, editorGen string, tc Toolchain) (contract.PreparedInputs, *generation.Context, error) {
	in, ctx, err := snapshot.LoadWithContext(snapshot.LoadOptions{
		ProjectID: filepath.Base(root), Kind: contract.InvocationPreview,
		Root: root, AssetsDir: filepath.Join(root, "Assets"),
		EditorGenDir: editorGen, CompilerPath: tc.CompilerPath,
		ToolchainDir: tc.Dir, Registry: tc.Registry,
	})
	if err != nil {
		return contract.PreparedInputs{}, nil, err
	}
	return in, ctx, nil
}

// Test helpers shared by the compiler and backend test suites. They
// live here (not in package compiler tests) so the parity tests can
// move to compiler/backend without an import cycle.

// RepoRoot finds the repository root by walking up to go.work.
func RepoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(abs, "go.work")); err == nil {
			return abs
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			t.Fatal("go.work not found walking up from test dir")
		}
		abs = parent
	}
}

// CorpusRoot returns the testdata/corpus directory.
func CorpusRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(RepoRoot(t), "compiler", "testdata", "corpus")
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// FixtureRoot returns the testdata/fixtures/<name> directory.
func FixtureRoot(t *testing.T, name string) string {
	t.Helper()
	root := filepath.Join(RepoRoot(t), "compiler", "testdata", "fixtures", name)
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestToolchain resolves the stock compiler path for parity tests
// (FC_TEST_COMPILER override, else the installed Studio OB56 binary;
// skipped unless FC_REQUIRE_STOCK_PARITY=1).
func TestToolchain(t *testing.T) (compilerPath, toolchainDir string) {
	t.Helper()
	if env := os.Getenv("FC_TEST_COMPILER"); env != "" {
		if _, err := os.Stat(env); err != nil {
			t.Fatalf("FC_TEST_COMPILER=%q: %v", env, err)
		}
		return env, filepath.Dir(env)
	}
	releaseDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio",
		"resources", "LocalData", "Utilities", "UGCLanguage", "release")
	candidate := filepath.Join(releaseDir, "fccompile_external_OB56.exe")
	// After crafttool install the slot names carry our fccompiler;
	// the stock binary then lives at fccompile_external.real.exe.
	// Tests need the real stock compiler, so prefer the backup when
	// present (toolchain pinning downstream still verifies its hash).
	if real := filepath.Join(releaseDir, "fccompile_external.real.exe"); fileExists(real) {
		candidate = real
	}
	if _, err := os.Stat(candidate); err != nil {
		if os.Getenv("FC_REQUIRE_STOCK_PARITY") == "1" {
			t.Fatalf("stock toolchain unavailable: set FC_TEST_COMPILER or pass crafttool parity --compiler: %v", err)
		}
		t.Skip("stock toolchain not available; set FC_TEST_COMPILER")
	}
	return candidate, filepath.Dir(candidate)
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// RealEditorGen resolves a real EditorGen snapshot (FC_TEST_EDITORGEN
// override, else the local PlantsVsZombiesFCC project), skipping when
// unavailable.
func RealEditorGen(t *testing.T) string {
	t.Helper()
	if env := os.Getenv("FC_TEST_EDITORGEN"); env != "" {
		if _, err := os.Stat(filepath.Join(env, "EditorGenSymbol.json")); err != nil {
			t.Fatalf("FC_TEST_EDITORGEN=%q: %v", env, err)
		}
		return env
	}
	candidates := []string{
		filepath.Join(os.Getenv("USERPROFILE"), "Documents", "Craftland Studio", "Projects",
			"PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(filepath.Join(candidate, "EditorGenSymbol.json")); err == nil {
			return candidate
		}
	}
	t.Skip("real EditorGen snapshot not available; set FC_TEST_EDITORGEN")
	return ""
}

// LoadInputsAt loads prepared inputs for a fixture root via snapshot.
func LoadInputsAt(t *testing.T, root, editorGen, compilerPath, toolchainDir string) contract.PreparedInputs {
	t.Helper()
	in, err := snapshot.Load(snapshot.LoadOptions{
		ProjectID:    filepath.Base(root),
		Kind:         contract.InvocationPreview,
		Root:         root,
		AssetsDir:    filepath.Join(root, "Assets"),
		EditorGenDir: editorGen,
		CompilerPath: compilerPath,
		ToolchainDir: toolchainDir,
	})
	if err != nil {
		t.Fatalf("snapshot.Load: %v", err)
	}
	return in
}

// CopyDir recursively copies src to dst.
func CopyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// RunStockCompiler runs the stock compiler over a parity workspace.
func RunStockCompiler(t *testing.T, work, compilerPath string) ([]byte, error) {
	t.Helper()
	return RunStockCompilerMode(work, compilerPath, "compiled", false)
}

// RunStockCompilerMode runs the stock compiler with an output mode.
func RunStockCompilerMode(work, compilerPath, output string, debug bool) ([]byte, error) {
	args := []string{
		"-i", "Assets", "-o", output,
		"-e", "EditorGen", "-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g", "-bnd", "-----------boundary-----------",
	}
	if debug {
		args = append(args, "-d")
	}
	cmd := exec.Command(compilerPath, args...)
	cmd.Dir = work
	return cmd.CombinedOutput()
}

// StageProjectSources copies project sources (.fcc/.fcg/.fcgt) from
// assets plus the EditorGen dir into a fresh parity workspace.
func StageProjectSources(t *testing.T, assets, editorGen string) string {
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
	if err := CopyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}

// MustReadFile reads path or fails the test.
func MustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// AssembleParityWorkspace copies a fixture Assets tree plus the given
// EditorGen dir into a fresh parity workspace.
func AssembleParityWorkspace(t *testing.T, fixture, editorGen string) string {
	t.Helper()
	return AssembleParityWorkspaceRoot(t, FixtureRoot(t, fixture), editorGen)
}

// AssembleParityWorkspaceRoot is AssembleParityWorkspace from an
// explicit fixture root.
func AssembleParityWorkspaceRoot(t *testing.T, root, editorGen string) string {
	t.Helper()
	work := t.TempDir()
	if err := CopyDir(filepath.Join(root, "Assets"), filepath.Join(work, "Assets")); err != nil {
		t.Fatal(err)
	}
	if err := CopyDir(editorGen, filepath.Join(work, "EditorGen")); err != nil {
		t.Fatal(err)
	}
	return work
}
