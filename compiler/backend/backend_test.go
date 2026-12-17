package backend

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/contract"
	"craftland/compiler/internal/testenv"
)

func TestLoadInputsWithAlternateReviewedProfiles(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tc, err := testenv.NewToolchain(root)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "compiler", "testdata", "fixtures", "mini")
	editorGen := t.TempDir()
	if err := testenv.WriteEditorGen(editorGen); err != nil {
		t.Fatal(err)
	}
	all := tc.Registry.All()
	all[0].ID = "hermetic-alt-1.0"
	raw, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	profilesPath := filepath.Join(t.TempDir(), "profiles-alt.json")
	if err := os.WriteFile(profilesPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	opts := LoadOptions{
		ProjectID:           "mini",
		Kind:                contract.InvocationPreview,
		Root:                project,
		AssetsDir:           filepath.Join(project, "Assets"),
		EditorGenDir:        editorGen,
		CompilerPath:        tc.CompilerPath,
		ToolchainDir:        tc.Dir,
		DialectID:           "hermetic-alt-1.0",
		DialectProfilesPath: profilesPath,
	}
	in, err := LoadInputs(context.Background(), opts)
	if err != nil {
		t.Fatalf("LoadInputs alternate profiles: %v", err)
	}
	if in.DialectID != "hermetic-alt-1.0" || in.DialectProfilesPath != profilesPath {
		t.Fatalf("prepared inputs = dialect %q path %q", in.DialectID, in.DialectProfilesPath)
	}
	bundle, err := New().Compile(context.Background(), in, contract.CompileOptions{Workers: 2, ParseCacheDir: t.TempDir()})
	if err != nil {
		t.Fatalf("Compile alternate profiles: %v", err)
	}
	if !bundle.Validation.Valid || bundle.Identity.DialectID != "hermetic-alt-1.0" {
		t.Fatalf("bundle validation=%+v dialect=%q", bundle.Validation, bundle.Identity.DialectID)
	}

	badID := opts
	badID.DialectID = "missing-dialect"
	if _, err := LoadInputs(context.Background(), badID); err == nil {
		t.Fatal("unknown DialectID must fail closed")
	}
	badPath := opts
	badPath.DialectProfilesPath = profilesPath + ".missing"
	if _, err := LoadInputs(context.Background(), badPath); err == nil {
		t.Fatal("missing DialectProfilesPath must fail closed")
	}
}
