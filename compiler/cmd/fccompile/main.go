// Command fccompile is the compiler binary entry point.
//
// D0 wiring (Audit-1 A-ENTRY): builds the pinned Generation from
// the stock release and the project's editorGen snapshot, runs
// session.Compile over the Assets tree, and materializes the
// verified bundle under -o. This is the plain compile path; the
// Studio wrapper (project lock, serve/shadow modes) stays the
// deferred seam-studiowrap row in FEATURE-MATRIX.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/internal/session"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

var errCompileFailed = errors.New("compile failed")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("fccompile", flag.ContinueOnError)
	flags.SetOutput(stderr)
	assetsDir := flags.String("i", "", "project Assets directory (required)")
	outDir := flags.String("o", "", "output directory for the compiled bundle (required)")
	releaseDir := flags.String("release", "", "stock release dir holding BuiltinSymbol.json and *.fcc libs (default $CRAFTLAND_STOCK_RELEASE or the standard Craftland Studio install)")
	editorDir := flags.String("editor", "", "editorGen dir (default <project>/Temp/UGCLanguage/editorGen when present)")
	mirrorSHA := flags.String("mirror-sha", "", "expected SHA-256 of BuiltinSymbol.json (optional pin)")
	editorSHA := flags.String("editor-sha", "", "expected SHA-256 of EditorGenSymbol.json (optional pin)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if *assetsDir == "" || *outDir == "" {
		fmt.Fprintln(stderr, "fccompile: -i and -o are required")
		flags.Usage()
		return 2
	}
	err := compileAll(*assetsDir, *outDir, *releaseDir, *editorDir, *mirrorSHA, *editorSHA, stdout, stderr)
	if err == nil {
		return 0
	}
	if !errors.Is(err, errCompileFailed) {
		fmt.Fprintln(stderr, "fccompile:", err)
	}
	return 1
}

// compileAll builds the generation from disk, compiles the Assets
// tree, and writes the bundle. Diagnostics are printed to stderr;
// errCompileFailed distinguishes a rejected compile from I/O or
// wiring failures.
func compileAll(assetsDir, outDir, releaseFlag, editorFlag, mirrorSHA, editorSHA string, stdout, stderr io.Writer) error {
	absAssets, err := filepath.Abs(assetsDir)
	if err != nil {
		return err
	}
	projectRoot := filepath.Dir(absAssets)

	release, err := resolveRelease(releaseFlag)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(release, "BuiltinSymbol.json")); err != nil {
		return fmt.Errorf("stock release not found at %s (pass -release or set CRAFTLAND_STOCK_RELEASE): %w", release, err)
	}
	releaseFS := os.DirFS(release)
	mirror, _, err := toolchain.LoadMirror(releaseFS, "BuiltinSymbol.json", mirrorSHA)
	if err != nil {
		return err
	}
	libs, err := toolchain.LoadLibSources(releaseFS, ".", nil)
	if err != nil {
		return err
	}

	editorDir := editorFlag
	if editorDir == "" {
		editorDir = filepath.Join(projectRoot, "Temp", "UGCLanguage", "editorGen")
	}
	var ed *toolchain.EditorSnapshot
	var editorLibs []source.File
	stable := ""
	if _, err := os.Stat(filepath.Join(editorDir, "EditorGenSymbol.json")); err == nil {
		var loadErr error
		ed, stable, _, _, loadErr = toolchain.LoadEditorSnapshot(os.DirFS(editorDir), "EditorGenSymbol.json", editorSHA, toolchain.DefaultEditorContract())
		if loadErr != nil {
			return loadErr
		}
		editorLibs, err = toolchain.LoadEditorSources(os.DirFS(editorDir), ".", nil)
		if err != nil {
			return err
		}
	}

	gen := toolchain.NewGenerationFull(filepath.Base(projectRoot), mirror, libs, editorLibs, stable, ed)

	files, err := walkProject(absAssets, projectRoot)
	if err != nil {
		return err
	}

	req := session.Request{Generation: gen, Files: files, Mode: session.ModeFull, Manifest: true}
	if ed != nil {
		req.Gate.Enforce = ed.Contract.EnforcePlatform
	}
	res := session.Compile(req)
	if res.Diags.HasErrors() {
		for _, d := range res.Diags.Items() {
			fmt.Fprintf(stderr, "%s: %s\n", d.Rule, d.Message)
		}
		return errCompileFailed
	}

	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	for name, data := range res.Bundle.Files {
		target := filepath.Join(absOut, filepath.FromSlash(name))
		if target != absOut && !strings.HasPrefix(target, absOut+string(filepath.Separator)) {
			return fmt.Errorf("bundle path %q escapes output dir", name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "fccompile: wrote %d files to %s\n", len(res.Bundle.Files), outDir)
	return nil
}

// resolveRelease picks the stock release directory: flag first,
// then $CRAFTLAND_STOCK_RELEASE, then the standard per-user
// Craftland Studio install location (the same resolution the
// session real-project tests use).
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

// walkProject reads every .fcg/.fcc under the Assets dir with
// paths relative to the project root, in sorted order — the same
// input shape the session harness builds.
func walkProject(assetsDir, root string) ([]source.File, error) {
	var files []source.File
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
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		files = append(files, source.File{Path: filepath.ToSlash(rel), Bytes: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}
