package oracle

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// StockRun is the observed result of one stock-compiler execution.
// We keep it as data so tests and fact records can cite exactly what ran.
type StockRun struct {
	CompilerPath string        `json:"compilerPath"`
	CompilerSHA  string        `json:"compilerSha256,omitempty"`
	Workspace    string        `json:"workspace"`
	OutputDir    string        `json:"outputDir"`
	Args         []string      `json:"args"`
	Stdout       string        `json:"stdout,omitempty"`
	Stderr       string        `json:"stderr,omitempty"`
	ExitCode     int           `json:"exitCode"`
	Duration     time.Duration `json:"duration"`
}

// FindStockCompiler resolves the stock compiler path.
// Order: FC_TEST_COMPILER env (must exist) -> Studio install candidates.
// It returns ("", nil) when not found so callers can skip; callers that
// require stock must turn that into a hard error.
func FindStockCompiler() (string, error) {
	if env := os.Getenv("FC_TEST_COMPILER"); env != "" {
		if _, err := os.Stat(env); err != nil {
			return "", fmt.Errorf("FC_TEST_COMPILER=%q: %w", env, err)
		}
		return env, nil
	}

	releaseDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Craftland Studio",
		"resources", "LocalData", "Utilities", "UGCLanguage", "release")

	// Prefer the real backup if our fccompiler was installed into the slot.
	candidates := []string{
		filepath.Join(releaseDir, "fccompile_external.real.exe"),
		filepath.Join(releaseDir, "fccompile_external_OB56.exe"),
		filepath.Join(releaseDir, "fccompile_external.exe"),
		filepath.Join(releaseDir, "fccompile.exe"),
	}
	for _, c := range candidates {
		if fileExists(c) {
			return c, nil
		}
	}
	return "", nil
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// FindEditorGen resolves a real EditorGen snapshot for stock parity runs.
// Order: FC_TEST_EDITORGEN env (must exist) -> known local project paths.
func FindEditorGen() (string, error) {
	if env := os.Getenv("FC_TEST_EDITORGEN"); env != "" {
		if _, err := os.Stat(filepath.Join(env, "EditorGenSymbol.json")); err != nil {
			return "", fmt.Errorf("FC_TEST_EDITORGEN=%q: %w", env, err)
		}
		return env, nil
	}
	candidates := []string{
		filepath.Join(`D:\Craftland Projects`, "PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen"),
		filepath.Join(os.Getenv("USERPROFILE"), "Documents", "Craftland Studio", "Projects",
			"PlantsVsZombiesFCC", "Temp", "UGCLanguage", "editorGen"),
	}
	for _, c := range candidates {
		if fileExists(filepath.Join(c, "EditorGenSymbol.json")) {
			return c, nil
		}
	}
	return "", nil
}


// StageWorkspace copies a fixture Assets tree and an EditorGen snapshot into a
// fresh workspace. Stock runs mutate outputs, so each run gets its own copy.
func StageWorkspace(workDir, assetsDir, editorGenDir string) error {
	if err := copyTree(assetsDir, filepath.Join(workDir, "Assets")); err != nil {
		return fmt.Errorf("stage assets: %w", err)
	}
	if err := copyTree(editorGenDir, filepath.Join(workDir, "EditorGen")); err != nil {
		return fmt.Errorf("stage editorgen: %w", err)
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// StockArgs returns the standard stock invocation args for a staged workspace.
func StockArgs() []string {
	return []string{
		"-i", "Assets",
		"-o", "compiled",
		"-e", "EditorGen",
		"-s", filepath.Join("EditorGen", "EditorGenSymbol.json"),
		"-g",
		"-bnd", "-----------boundary-----------",
	}
}

// RunStock executes the stock compiler in workDir and returns the run record.
// A non-zero exit is reported in StockRun (not as a Go error) so callers can
// assert reject/accept behavior; a Go error means we could not run it at all.
func RunStock(ctx context.Context, compilerPath, workDir string) (StockRun, error) {
	args := StockArgs()
	cmd := exec.CommandContext(ctx, compilerPath, args...)
	cmd.Dir = workDir

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	start := time.Now()
	runErr := cmd.Run()
	dur := time.Since(start)

	res := StockRun{
		CompilerPath: compilerPath,
		Workspace:    workDir,
		OutputDir:    filepath.Join(workDir, "compiled"),
		Args:         args,
		Stdout:       stdout.String(),
		Stderr:       stderr.String(),
		Duration:     dur,
	}

	if runErr == nil {
		res.ExitCode = 0
		return res, nil
	}
	if ee, ok := runErr.(*exec.ExitError); ok {
		res.ExitCode = ee.ExitCode()
		return res, nil
	}
	return res, fmt.Errorf("run stock compiler: %w", runErr)
}
