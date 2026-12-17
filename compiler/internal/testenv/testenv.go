// Package testenv builds the hermetic toolchain/EditorGen fixture used by
// T1 tests. It never reads the stock compiler or a Studio installation.
package testenv

import (
	"fmt"
	"os"
	"path/filepath"

	"craftland/compiler/internal/contract"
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
	}
	descriptor := dialect.Descriptor{
		ID:              "hermetic-test-1.0",
		CompilerVersion: "hermetic-test-1.0",
		GrammarVersion:  "cc12-antlr4.9.3",
		Profile:         profile,
		Features:        dialect.Features{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true},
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
