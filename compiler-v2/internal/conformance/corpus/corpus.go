package corpus

import (
	"os"
	"path/filepath"
)

// Fixture describes one conformance fixture.
type Fixture struct {
	Name      string
	AssetsDir string
}

// FindFixture returns the v1 corpus fixture by name if it exists in the repo.
// This lets M4a reuse existing small fixtures without copying them.
func FindFixture(repoRoot, name string) (Fixture, bool) {
	assets := filepath.Join(repoRoot, "compiler", "testdata", "fixtures", name, "Assets")
	if st, err := os.Stat(assets); err != nil || !st.IsDir() {
		return Fixture{}, false
	}
	return Fixture{Name: name, AssetsDir: assets}, true
}

// DefaultMini returns the conventional small fixture used for M4a smoke.
func DefaultMini(repoRoot string) (Fixture, bool) {
	return FindFixture(repoRoot, "mini")
}
