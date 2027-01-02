package backend_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"craftland/compiler/internal/backend"
	"craftland/compiler/internal/source"
)

// TestLoadInputsCollectsFctFiles: .fct test files are part
// of the project snapshot like .fcg sources (stock compiles
// them to their own blobs; fctest.exe consumes those).
func TestLoadInputsCollectsFctFiles(t *testing.T) {
	root := t.TempDir()
	release, proj := writeReleaseFixture(t, root)
	if err := os.WriteFile(filepath.Join(release, "Lib.fcc"), []byte(libSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	unittests := filepath.Join(proj, "Assets", "UnitTests")
	if err := os.MkdirAll(unittests, 0o755); err != nil {
		t.Fatal(err)
	}
	// A graph file needs at least one import (stock rule
	// enforced at the session boundary), like real .fct.
	testSrc := `import "Lib.fcc" as Lib

graph Helper_test {
  func Test_Ok(out var isPass bool, out var tip string) {
    tip = ""
    isPass = true
  }
}
`
	if err := os.WriteFile(filepath.Join(unittests, "Helper_test.fct"), []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	in, err := backend.LoadInputs(backend.LoadOptions{
		AssetsDir: filepath.Join(proj, "Assets"), ReleaseDir: release,
	})
	if err != nil {
		t.Fatalf("LoadInputs: %v", err)
	}
	found := false
	for _, f := range in.Files {
		if strings.HasSuffix(f.Path, "Helper_test.fct") {
			found = true
		}
	}
	if !found {
		t.Fatalf(".fct not collected: %v", in.Files)
	}
	// Compilation runs through fakeInputs (LoadInputs'
	// fixture mirror carries no editor snapshot for the
	// materialize stage); the .fct rides the same file set.
	vb, err := backend.New().Compile(fakeInputs([]source.File{
		{Path: "Assets/Main.fcg", Bytes: []byte(mainSrc)},
		{Path: "Assets/UnitTests/Helper_test.fct", Bytes: []byte(testSrc)},
	}), backend.CompileOptions{Manifest: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	blobFound := false
	for name := range vb.Files {
		if strings.Contains(name, "Helper_test") {
			blobFound = true
		}
		// Stock blob names are base64 of ./<relpath>; decode
		// is overkill here — the manifest records paths.
		if b, ok := vb.Files["ScriptManifest.json"]; ok && strings.Contains(string(b), "Helper_test.fct") {
			blobFound = true
		}
	}
	if !blobFound {
		t.Fatalf("no .fct blob/manifest entry; files=%v", keysOf(vb.Files))
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
