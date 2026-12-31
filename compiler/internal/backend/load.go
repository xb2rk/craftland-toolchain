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
	// ReleaseHints are additional candidate release dirs consulted
	// in order after the explicit/env values and before the
	// standard install roots; each candidate counts only when it
	// actually holds BuiltinSymbol.json. The Studio slot wrapper
	// passes its own exe dir: an installed slot binary lives in
	// the release dir itself, whatever the machine's install
	// root (per-user LocalAppData, Program Files, or custom).
	ReleaseHints []string
	EditorDir    string // editorGen dir holding EditorGenSymbol.json

	MirrorSHA string // optional expected SHA-256 pins
	EditorSHA string
}

// LoadInputs scans a project/toolchain from disk and returns
// the immutable prepared inputs: the pinned generation plus the
// sorted project sources with their digest. This is the one
// loader owner: cmd used to inline this glue, and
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

	release, err := resolveRelease(opts.ReleaseDir, opts.ReleaseHints)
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
	volatile := ""
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err == nil {
		var loadErr error
		ed, stable, volatile, _, loadErr = toolchain.LoadEditorSnapshot(os.DirFS(editorDir), "EditorGenSymbol.json", opts.EditorSHA, toolchain.DefaultEditorContract())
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
	gen.EditorVolatile = volatile

	paths, err := collectProjectPaths(absAssets, projectRoot)
	if err != nil {
		return PreparedInputs{}, err
	}
	// Single-read through source.Snapshot: each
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

// resolveRelease picks the stock release directory. Precedence:
// explicit flag/config, then $CRAFTLAND_STOCK_RELEASE (both
// trusted as-is), then existence-checked candidates in order:
// the $CRAFTLAND_STUDIO_DIR-derived release path, caller hints
// (the slot wrapper's own exe dir — the binary lives in the
// release dir whatever the install root), and the standard
// install roots (per-user LocalAppData, Program Files,
// Program Files (x86)). A candidate counts only when it holds
// BuiltinSymbol.json, so discovery never depends on guessing
// which root a machine used. When nothing exists the error
// lists every tried candidate.
func resolveRelease(flagVal string, hints []string) (string, error) {
	if flagVal != "" {
		return flagVal, nil
	}
	if env := os.Getenv("CRAFTLAND_STOCK_RELEASE"); env != "" {
		return env, nil
	}
	candidates := []string{}
	if studio := os.Getenv("CRAFTLAND_STUDIO_DIR"); studio != "" {
		candidates = append(candidates, releaseDirUnder(studio))
	}
	candidates = append(candidates, hints...)
	candidates = append(candidates, standardReleaseDirs()...)
	tried := []string{}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		tried = append(tried, c)
		if hasBuiltinSymbol(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("stock release not found (tried: %s); pass -release or set CRAFTLAND_STOCK_RELEASE", strings.Join(tried, "; "))
}

// releaseDirUnder maps a Craftland Studio install root to its
// stock release directory.
func releaseDirUnder(studioRoot string) string {
	return filepath.Join(studioRoot, "resources", "LocalData", "Utilities", "UGCLanguage", "release")
}

// standardReleaseDirs lists the stock release dir under each
// standard Studio install root: per-user (%LOCALAPPDATA%\Programs)
// and machine-wide Program Files (both bitnesses). Existence is
// the caller's check; this list only names the candidates.
func standardReleaseDirs() []string {
	dirs := []string{}
	seen := map[string]bool{}
	add := func(d string) {
		key := strings.ToLower(filepath.Clean(d))
		if d != "" && !seen[key] {
			seen[key] = true
			dirs = append(dirs, d)
		}
	}
	if cache, err := os.UserCacheDir(); err == nil {
		add(filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release"))
	}
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(env); root != "" {
			add(releaseDirUnder(filepath.Join(root, "Craftland Studio")))
		}
	}
	return dirs
}

// hasBuiltinSymbol reports whether dir looks like a stock
// release dir (holds the builtin mirror file).
func hasBuiltinSymbol(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "BuiltinSymbol.json"))
	return err == nil && !st.IsDir()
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
