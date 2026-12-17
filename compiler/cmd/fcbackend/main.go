// Command fcbackend is the standalone CLI entry point of the craftland
// compiler backend. It loads a project snapshot, compiles it with the
// deterministic emitter, validates the result independently and writes
// the Studio-visible output tree plus a proof JSON report.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"craftland/compiler/contract"
	"craftland/compiler/internal/compiler"
	"craftland/compiler/internal/snapshot"
)

func main() {
	var (
		root       = flag.String("root", "", "project root (defaults to parent of -assets)")
		assets     = flag.String("assets", "", "Assets source directory (default <root>/Assets)")
		editorGen  = flag.String("editorGen", "", "EditorGen snapshot directory")
		compilerIn = flag.String("compiler", "", "pinned stock compiler executable used only for toolchain identity/libraries")
		toolchain  = flag.String("toolchain", "", "toolchain library directory (default directory of -compiler)")
		out        = flag.String("out", "", "output directory for emitted files")
		workers    = flag.Int("workers", 1, "maximum source parse workers")
		debug      = flag.Bool("debug", false, "emit debug graphs")
		parseCache = flag.String("parseCache", "", "optional L1 parse cache directory")
		proofPath  = flag.String("proof", "", "optional path to write the proof JSON")
		invocation = flag.String("kind", string(contract.InvocationPreview), "invocation kind: preview or publish")
	)
	flag.Parse()
	if *assets == "" || *editorGen == "" || *compilerIn == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	projectRoot := *root
	if projectRoot == "" {
		projectRoot = filepath.Dir(filepath.Clean(*assets))
	}
	in, err := snapshot.Load(snapshot.LoadOptions{
		ProjectID: filepath.Base(projectRoot), Kind: contract.InvocationKind(*invocation),
		Root: projectRoot, AssetsDir: *assets, EditorGenDir: *editorGen,
		CompilerPath: *compilerIn, ToolchainDir: *toolchain, Debug: *debug,
	})
	if err != nil {
		fail(err)
	}
	backend := compiler.NewBackend()
	bundle, err := backend.Compile(context.Background(), in, contract.CompileOptions{Workers: *workers, ParseCacheDir: *parseCache})
	if err != nil {
		if len(bundle.Files) == 0 {
			fail(err)
		}
		// Emit diagnostics even when validation failed.
		report, _ := json.MarshalIndent(struct {
			Error       string                    `json:"error"`
			Diagnostics []contract.Diagnostic     `json:"diagnostics,omitempty"`
			Validation  contract.ValidationResult `json:"validation"`
		}{err.Error(), bundle.Diagnostics, bundle.Validation}, "", "  ")
		fmt.Fprintln(os.Stderr, string(report))
		os.Exit(1)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		fail(err)
	}
	for name, data := range bundle.Files {
		if err := os.WriteFile(filepath.Join(*out, name), data, 0o644); err != nil {
			fail(err)
		}
	}
	report, err := json.MarshalIndent(struct {
		Identity contract.BundleIdentity `json:"identity"`
		Proof    contract.Proof          `json:"proof"`
		Files    int                     `json:"files"`
	}{bundle.Identity, bundle.Proof, len(bundle.Files)}, "", "  ")
	if err != nil {
		fail(err)
	}
	if *proofPath != "" {
		if err := os.WriteFile(*proofPath, append(report, '\n'), 0o644); err != nil {
			fail(err)
		}
	}
	fmt.Println(string(report))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
