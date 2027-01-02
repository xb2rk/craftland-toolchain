package backend

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/internal/editorgen"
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

	// EditorGen generation (headless fallback): when no
	// on-disk snapshot exists and the project carries
	// ProjectSettings, LoadInputs generates the tier in
	// memory via editorgen (embedded stock description by
	// default). NoEditorGen opts out (nil tier, the
	// historical behavior). A set EditorSHA pin refuses
	// generation rather than silently ignoring the pin.
	NoEditorGen     bool
	DescriptionECAD string // explicit description.ecad path (default: embedded)
	StockConfigDir  string // stock Config dir (default: derived/embedded)
	StockLibDir     string // stock StreamingAssets webgl root (default: derived)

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

	// Project snapshot first: editorGen generation (when
	// needed below) consumes the same single-read files.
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
			absDir, _ := filepath.Abs(editorDir)
			return PreparedInputs{}, editorLoadError(loadErr, filepath.Join(absDir, "EditorGenSymbol.json"))
		}
		editorLibs, err = toolchain.LoadEditorSources(os.DirFS(editorDir), ".", nil)
		if err != nil {
			return PreparedInputs{}, err
		}
	} else if opts.shouldGenerateEditorGen(projectRoot) {
		ed, editorLibs, stable, volatile, err = generateEditorTier(opts, projectRoot, files)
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

// editorLoadError formats on-disk snapshot load failures
// in stock shape (REA probes 2027-01-02): unparsable
// documents present Error_InvalidSymbolFile with the file
// path and the empty map dump; duplicated symbol entries
// present Error_SymbolIdentifierDuplicate with both
// entry sites. Other failures (pin drift, schema type
// drift — stock panics there) pass through unchanged.
func editorLoadError(err error, symbolAbsPath string) error {
	var dup *toolchain.SymbolDuplicateError
	if errors.As(err, &dup) {
		slashPath := filepath.ToSlash(symbolAbsPath)
		return fmt.Errorf("[Error_SymbolIdentifierDuplicate] Duplicate symbol: %s\n\t%s %s (ID=%s) in %s [%s[%d]]; FCC declaration unavailable\n\t%s %s (ID=%s) in %s [%s[%d]]; FCC declaration unavailable",
			dup.Name,
			dup.KindSingular, dup.Name, dup.IDText, slashPath, dup.FieldPlural, dup.Index,
			dup.KindSingular, dup.Name, dup.IDText, slashPath, dup.FieldPlural, dup.PrevIndex)
	}
	if errors.Is(err, toolchain.ErrEditorSnapshotInvalid) {
		return fmt.Errorf("[Error_InvalidSymbolFile] The symbol file parsing failed: %s:\nmap[]", symbolAbsPath)
	}
	return err
}

// shouldGenerateEditorGen reports whether a missing
// on-disk snapshot should be generated headlessly: only
// for real-shaped projects (ProjectSettings present),
// never when opted out, and never under an EditorSHA pin
// (a pin demands the exact on-disk bytes).
func (opts LoadOptions) shouldGenerateEditorGen(projectRoot string) bool {
	if opts.NoEditorGen || opts.EditorSHA != "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(projectRoot, "ProjectSettings", "ECATypeSetting.asset")); err != nil {
		return false
	}
	return true
}

// generateEditorTier runs the headless generator over the
// already-read snapshot files and adapts its in-memory
// output through the toolchain parser owners (no disk
// writes: the project tree stays untouched, and every
// load without a snapshot regenerates, mirroring stock's
// delete-and-regenerate compile cadence).
func generateEditorTier(opts LoadOptions, projectRoot string, files []source.File) (*toolchain.EditorSnapshot, []source.File, string, string, error) {
	res, err := editorgen.Generate(editorgen.Options{
		ProjectRoot: projectRoot,
		Description: opts.DescriptionECAD,
		Files:       files,
		StockConfig: opts.StockConfigDir,
		StockLib:    opts.StockLibDir,
	})
	if err != nil {
		return nil, nil, "", "", fmt.Errorf("backend: generate editorGen: %w", err)
	}
	ed, stable, volatile, _, err := toolchain.LoadEditorSnapshotBytes([]byte(res.SymbolJSON), "", toolchain.DefaultEditorContract())
	if err != nil {
		return nil, nil, "", "", fmt.Errorf("backend: parse generated editorGen: %w", err)
	}
	contents := map[string]string{"EditorGenLib.fcc": res.HeaderFile}
	for name, content := range res.Files {
		contents[name] = content
	}
	editorLibs, err := toolchain.EditorSourcesFromMemory(contents, nil)
	if err != nil {
		return nil, nil, "", "", err
	}
	return ed, editorLibs, stable, volatile, nil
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
		candidates = append(candidates, toolchain.ReleaseDirUnder(studio))
	}
	candidates = append(candidates, hints...)
	candidates = append(candidates, toolchain.StandardReleaseDirs()...)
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

// hasBuiltinSymbol reports whether dir looks like a stock
// release dir (holds the builtin mirror file).
func hasBuiltinSymbol(dir string) bool {
	st, err := os.Stat(filepath.Join(dir, "BuiltinSymbol.json"))
	return err == nil && !st.IsDir()
}

// collectProjectPaths lists every .fcg/.fcc under the Assets
// dir as slash paths relative to the project root, sorted.
// Reading the bytes themselves is source.ReadSnapshot's job
// (single-read owner).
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
		// .fct test files ride the same pipeline (stock
		// compiles them to graph blobs fctest.exe runs).
		if ext != ".fcg" && ext != ".fcc" && ext != ".fct" {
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
