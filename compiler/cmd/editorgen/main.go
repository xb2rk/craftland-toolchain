// Command editorgen regenerates the editorGen snapshot
// (EditorGenLib.fcc + EditorGenSymbol.json) headlessly
// from a project's on-disk inputs (see internal/editorgen
// package doc and docs/EDITOR-FLOW-MAP.md §7.1). Output is
// semantically equivalent to the Studio-generated
// snapshot except the per-session random IDs (Res graph
// ID, resource enum IDs in stock).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/internal/editorgen"
	"craftland/compiler/internal/source"
)

func main() {
	project := flag.String("project", "", "project root (ProjectSettings/*.asset + main.gproj)")
	release := flag.String("release", "", "extracted app.asar assets root (contains ECA/description.ecad; NOT the UGCLanguage release dir, which ships flat .fcc only)")
	desc := flag.String("description", "", "path to description.ecad (overrides -release)")
	config := flag.String("config", "", "stock Config dir (csv/sound/WorkshopAudio.csv; default derived from -description)")
	lib := flag.String("lib", "", "stock StreamingAssets webgl root (textures/ library index; default derived)")
	out := flag.String("out", "", "output dir (default <project>/Temp/UGCLanguage/editorGen)")
	facts := flag.String("facts", "", "write grammar-facts.json to this path and exit (no -project needed; description resolution as below, embedded copy by default)")
	tokensPath := flag.String("tokens", "", "lex this one source file and write a token dump JSON to stdout and exit (differential fixtures for other implementations)")
	flag.Parse()
	if *tokensPath != "" {
		if err := dumpTokens(*tokensPath, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "editorgen:", err)
			os.Exit(1)
		}
		return
	}
	descPath := *desc
	if descPath == "" && *release != "" {
		descPath = filepath.Join(*release, "ECA", "description.ecad")
	}
	if descPath == "" {
		if v := os.Getenv("CRAFTLAND_ECA_DESCRIPTION"); v != "" {
			descPath = v
		}
	}
	// descPath may stay empty: editorgen then uses its
	// vendored embedded description (assets/).
	if *facts != "" {
		if descPath != "" {
			if _, err := os.Stat(descPath); err != nil {
				fmt.Fprintf(os.Stderr, "editorgen: description not found: %s (%v)\n", descPath, err)
				os.Exit(1)
			}
		}
		doc, err := editorgen.GrammarFactsJSON(descPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, "editorgen:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(*facts, []byte(doc), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "editorgen:", err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "editorgen: wrote grammar facts (%d bytes) to %s\n", len(doc), *facts)
		return
	}
	if *project == "" {
		fmt.Fprintln(os.Stderr, "editorgen: -project is required (or pass -facts)")
		os.Exit(2)
	}
	if descPath != "" {
		if _, err := os.Stat(descPath); err != nil {
			fmt.Fprintf(os.Stderr, "editorgen: description not found: %s (%v)\n", descPath, err)
			fmt.Fprintln(os.Stderr, "editorgen: description.ecad ships inside app.asar (resources/ECA/); extract the asar or pass -description to an existing copy (or omit it to use the embedded stock copy)")
			os.Exit(1)
		}
	}
	outDir := *out
	if outDir == "" {
		outDir = filepath.Join(*project, "Temp", "UGCLanguage", "editorGen")
	}
	files, err := collectFccFiles(filepath.Join(*project, "Assets"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "editorgen:", err)
		os.Exit(1)
	}
	res, err := editorgen.Generate(editorgen.Options{
		ProjectRoot: *project,
		Description: descPath,
		Files:       files,
		StockConfig: *config,
		StockLib:    *lib,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "editorgen:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "editorgen:", err)
		os.Exit(1)
	}
	// The output dir is generator-owned (stock deletes and
	// rewrites it wholesale): drop stale package files so
	// removed libraries do not linger as phantom inputs.
	keep := map[string]bool{"EditorGenLib.fcc": true, "EditorGenSymbol.json": true}
	for name := range res.Files {
		keep[name] = true
	}
	if entries, rerr := os.ReadDir(outDir); rerr == nil {
		for _, e := range entries {
			if e.IsDir() || keep[e.Name()] || !strings.HasSuffix(e.Name(), ".fcc") {
				continue
			}
			_ = os.Remove(filepath.Join(outDir, e.Name()))
		}
	}
	if err := os.WriteFile(filepath.Join(outDir, "EditorGenLib.fcc"), []byte(res.HeaderFile), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "editorgen:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(outDir, "EditorGenSymbol.json"), []byte(res.SymbolJSON), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "editorgen:", err)
		os.Exit(1)
	}
	pkgNames := make([]string, 0, len(res.Files))
	for name := range res.Files {
		pkgNames = append(pkgNames, name)
	}
	sort.Strings(pkgNames)
	for _, name := range pkgNames {
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(res.Files[name]), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "editorgen:", err)
			os.Exit(1)
		}
	}
	sections := make([]string, 0, len(res.Hits))
	for s := range res.Hits {
		sections = append(sections, s)
	}
	sort.Strings(sections)
	fmt.Fprintf(os.Stderr, "editorgen: wrote EditorGenLib.fcc + EditorGenSymbol.json to %s\n", outDir)
	deferredAny := false
	for _, s := range sections {
		h := res.Hits[s]
		fmt.Fprintf(os.Stderr, "  %-16s generated=%d deferred=%d\n", s, h.Generated, h.Deferred)
		if h.Deferred > 0 {
			deferredAny = true
		}
	}
	if deferredAny {
		fmt.Fprintln(os.Stderr, "editorgen: WARNING deferred sections above — check -description/-release/-config/-lib derivation (resources Config + StreamingAssets must sit beside the extracted description)")
	}
}

func collectFccFiles(assetsDir string) ([]source.File, error) {
	var files []source.File
	err := filepath.WalkDir(assetsDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !strings.HasSuffix(path, ".fcc") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(assetsDir), path)
		if err != nil {
			return err
		}
		files = append(files, source.File{Path: filepath.ToSlash(rel), Bytes: data})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}
