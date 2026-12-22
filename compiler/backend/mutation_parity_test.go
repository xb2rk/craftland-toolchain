package backend

// Mutation-based differential parity: apply deterministic source mutations to
// corpus fixtures and require stock and emitter to agree on accept/reject.
// When both accept, canonical output parity must hold; when both reject, the
// emitter must produce typed diagnostics. The generator is intentionally
// grammar-agnostic so new fixtures can be added without new mutation code.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"craftland/compiler/contract"
	engine "craftland/compiler/internal/compiler"
	"craftland/compiler/internal/testenv"
)

type sourceMutation struct {
	name  string
	apply func(string) (string, bool)
}

func replaceFirst(src, old, new string) (string, bool) {
	i := strings.Index(src, old)
	if i < 0 {
		return src, false
	}
	return src[:i] + new + src[i+len(old):], true
}

func mutationCatalog() []sourceMutation {
	return []sourceMutation{
		{"append-comment", func(s string) (string, bool) { return s + "\n// mutation comment\n", true }},
		{"append-garbage", func(s string) (string, bool) { return s + "\n@#$\n", true }},
		{"truncate-half", func(s string) (string, bool) {
			if len(s) < 16 {
				return s, false
			}
			return s[:len(s)/2], true
		}},
		{"drop-last-brace", func(s string) (string, bool) {
			i := strings.LastIndex(s, "}")
			if i < 0 {
				return s, false
			}
			return s[:i] + s[i+1:], true
		}},
		{"duplicate-last-line", func(s string) (string, bool) {
			trimmed := strings.TrimRight(s, "\r\n")
			if i := strings.LastIndexAny(trimmed, "\r\n"); i >= 0 {
				return s + trimmed[i+1:] + "\n", true
			}
			return s, false
		}},
		{"unknown-type", func(s string) (string, bool) { return replaceFirst(s, " int ", " MissingMutationType ") }},
		{"unterminated-comment", func(s string) (string, bool) { return s + "\n/*\n", true }},
		{"swap-assign", func(s string) (string, bool) { return replaceFirst(s, " = ", " == ") }},
		{"unknown-call", func(s string) (string, bool) { return replaceFirst(s, "(", "(MissingMutationCall(") }},
	}
}

func parityFixtureRoot(t *testing.T, name string) string {
	t.Helper()
	if name == "mini" {
		return testenv.FixtureRoot(t, name)
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "testdata", "corpus", name))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "Assets")); err != nil {
		t.Fatalf("corpus fixture %s: %v", name, err)
	}
	return root
}

func firstSourceRel(t *testing.T, root string) string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(filepath.Join(root, "Assets"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".fcg", ".fcc", ".fcgt":
			rel, err := filepath.Rel(filepath.Join(root, "Assets"), path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatalf("fixture %s has no source files", root)
	}
	slices.Sort(files)
	return files[0]
}

func mutationFixtures() []string {
	fixtures := []string{"mini", "control"}
	if os.Getenv("FC_TEST_MUTATION_FULL") != "" {
		fixtures = append(fixtures, "bodyir", "generation", "collections", "tuplefields")
	}
	return fixtures
}

func TestParityMutationsWithStock(t *testing.T) {
	compilerPath, toolchainDir := testenv.TestToolchain(t)
	editorGen := testenv.RealEditorGen(t)
	for _, fixture := range mutationFixtures() {
		fixture := fixture
		root := parityFixtureRoot(t, fixture)
		rel := firstSourceRel(t, root)
		original, err := os.ReadFile(filepath.Join(root, "Assets", filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		for _, mutation := range mutationCatalog() {
			mutation := mutation
			t.Run(fixture+"/"+mutation.name, func(t *testing.T) {
				mutated, changed := mutation.apply(string(original))
				if !changed {
					t.Skip("mutation not applicable")
				}
				work := testenv.AssembleParityWorkspaceRoot(t, root, editorGen)
				if err := os.WriteFile(filepath.Join(work, "Assets", filepath.FromSlash(rel)), []byte(mutated), 0o644); err != nil {
					t.Fatal(err)
				}
				stockOut, stockErr := testenv.RunStockCompiler(t, work, compilerPath)
				in := testenv.LoadInputsAt(t, work, filepath.Join(work, "EditorGen"), compilerPath, toolchainDir)
				bundle, emitErr := New().Compile(context.Background(), in, contract.CompileOptions{Workers: 2})
				switch {
				case stockErr == nil && emitErr == nil:
					report, err := CompareOutputs(ParityRequest{
						AssetsDir:    filepath.Join(work, "Assets"),
						EditorGenDir: filepath.Join(work, "EditorGen"),
						CompilerPath: compilerPath,
						ToolchainDir: toolchainDir,
						StockDir:     filepath.Join(work, "compiled"),
						EmitterFiles: bundle.Files,
					})
					if err != nil {
						t.Fatalf("canonical compare: %v", err)
					}
					if !report.Equal() {
						t.Fatalf("accept/accept parity diff: %s", report.Summary())
					}
				case stockErr == nil:
					t.Fatalf("emitter rejected source stock accepted: %v", emitErr)
				case emitErr == nil:
					t.Fatalf("emitter accepted source stock rejected:\n%s", stockOut)
				default:
					var compileErr *engine.CompileError
					if !errors.As(emitErr, &compileErr) || len(compileErr.Diagnostics) == 0 {
						t.Fatalf("emitter rejection lacks diagnostics: %T %v", emitErr, emitErr)
					}
					if bundle.Validation.Valid {
						t.Fatal("rejected compile reported a valid bundle")
					}
				}
			})
		}
	}
}
