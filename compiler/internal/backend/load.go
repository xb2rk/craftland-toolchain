package backend

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

// LoadOptions describes one project snapshot to load for
// compilation. Empty ReleaseDir/EditorDir resolve to the
// standard locations (flag/env/default install, and
// <project>/Temp/UGCLanguage/editorGen when present).
type LoadOptions struct {
	ProjectID string
	Kind      InvocationKind
	AssetsDir string // required: the project Assets directory

	ReleaseDir string // stock release dir (BuiltinSymbol.json + *.fcc libs)
	EditorDir  string // editorGen dir holding EditorGenSymbol.json

	MirrorSHA string // optional expected SHA-256 pins
	EditorSHA string
}

// LoadInputs scans a project/toolchain from disk and returns
// the immutable prepared inputs: the pinned generation plus the
// sorted project sources with their digest. This is the one
// loader owner (Phase 9.4): cmd used to inline this glue, and
// the session real-project test harness duplicated it.
func LoadInputs(opts LoadOptions) (PreparedInputs, error) {
	if opts.AssetsDir == "" {
		return PreparedInputs{}, fmt.Errorf("backend: AssetsDir is required")
	}
	absAssets, err := filepath.Abs(opts.AssetsDir)
	if err != nil {
		return PreparedInputs{}, err
	}
	projectRoot := filepath.Dir(absAssets)

	release, err := resolveRelease(opts.ReleaseDir)
	if err != nil {
		return PreparedInputs{}, err
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		return PreparedInputs{}, fmt.Errorf("stock release not found at %s (pass -release or set CRAFTLAND_STOCK_RELEASE): %w", release, err)
	}
	releaseFS := os.DirFS(release)
	mirror, _, err := toolchain.LoadMirror(releaseFS, "BuiltinSymbol.json", opts.MirrorSHA)
	if err != nil {
		return PreparedInputs{}, err
	}
	libs, err := toolchain.LoadLibSources(releaseFS, ".", nil)
	if err != nil {
		return PreparedInputs{}, err
	}

	editorDir := opts.EditorDir
	if editorDir == "" {
		editorDir = filepath.Join(projectRoot, "Temp", "UGCLanguage", "editorGen")
	}
	var ed *toolchain.EditorSnapshot
	var editorLibs []source.File
	stable := ""
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err == nil {
		var loadErr error
		ed, stable, _, _, loadErr = toolchain.LoadEditorSnapshot(os.DirFS(editorDir), "EditorGenSymbol.json", opts.EditorSHA, toolchain.DefaultEditorContract())
		if loadErr != nil {
			return PreparedInputs{}, loadErr
		}
		editorLibs, err = toolchain.LoadEditorSources(os.DirFS(editorDir), ".", nil)
		if err != nil {
			return PreparedInputs{}, err
		}
	}

	projectID := opts.ProjectID
	if projectID == "" {
		projectID = filepath.Base(projectRoot)
	}
	gen := toolchain.NewGenerationFull(projectID, mirror, libs, editorLibs, stable, ed)

	paths, err := collectProjectPaths(absAssets, projectRoot)
	if err != nil {
		return PreparedInputs{}, err
	}
	// Single-read through source.Snapshot (Phase 10.2): each
	// source file is read exactly once, paths normalized and
	// sorted by the snapshot owner, per-file digests computed
	// there. Files() hands session deep copies.
	snap, err := source.ReadSnapshot(os.DirFS(projectRoot), paths)
	if err != nil {
		return PreparedInputs{}, err
	}
	files := snap.Files()
	return PreparedInputs{
		ProjectID:     projectID,
		Kind:          opts.Kind,
		Root:          projectRoot,
		AssetsDir:     absAssets,
		Generation:    gen,
		Files:         files,
		Snapshot:      snap,
		SourcesDigest: source.DigestFiles(files),
		SourceCount:   len(files),
	}, nil
}

// resolveRelease picks the stock release directory: explicit
// flag first, then $CRAFTLAND_STOCK_RELEASE, then the standard
// per-user Craftland Studio install location.
func resolveRelease(flagVal string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("CRAFTLAND_STOCK_RELEASE"); env != "" {
		return env, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release"), nil
}

// collectProjectPaths lists every .fcg/.fcc under the Assets
// dir as slash paths relative to the project root, sorted.
// Reading the bytes themselves is source.ReadSnapshot's job
// (single-read owner, Phase 10.2).
func collectProjectPaths(assetsDir, root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(assetsDir, func(p string, d fs.DirEntry, err error) error {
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
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}
