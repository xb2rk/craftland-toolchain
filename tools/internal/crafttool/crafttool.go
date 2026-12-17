// Package crafttool implements the repo-local developer CLI.
//
// The package is stdlib-only. All commands operate on the repository root,
// discovered by walking up from the current working directory until go.work
// is found. Command behavior is exposed through Run so tests can drive it
// in-process without compiling a temporary binary.
package crafttool

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const versionLine = "crafttool dev"

// Run executes a crafttool subcommand and returns a process exit code.
//
// Exit codes:
//
//	0 - success
//	1 - verification or environment failure
//	2 - usage error (unknown command or flag)
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}

	root, err := findRoot(".")
	if err != nil {
		fmt.Fprintf(stderr, "crafttool: %v\n", err)
		return 1
	}

	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	case "version":
		return cmdVersion(root, stdout)
	case "doctor":
		return cmdDoctor(root, stdout, stderr)
	case "bootstrap":
		return cmdBootstrap(root, stdout, stderr)
	case "verify":
		return cmdVerify(root, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "crafttool: unknown command %q\n\n", args[0])
		printUsage(stderr)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `crafttool - repo-local entrypoint for craftland-toolchain

Usage:
  crafttool <command> [flags]

Commands:
  bootstrap          Check required tools and install npm dependencies (npm ci)
  doctor             Print toolchain versions and required files
  help               Show this help
  verify [--skip-format]
                     Run gofmt, go vet, go test and prettier check
  version            Print the repository version from VERSION

The CLI only orchestrates units. Domain logic belongs in compiler/, wrapper/,
asar/ or their own modules, never in crafttool.
`)
}

// findRoot walks up from start looking for go.work, the workspace marker.
func findRoot(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.work not found; run crafttool from inside the repository")
		}
		dir = parent
	}
}

func readVersion(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		return "", errors.New("VERSION is empty")
	}
	return v, nil
}

func cmdVersion(root string, stdout io.Writer) int {
	v, err := readVersion(root)
	if err != nil {
		fmt.Fprintf(stdout, "%s (VERSION unavailable: %v)\n", versionLine, err)
		return 1
	}
	fmt.Fprintf(stdout, "%s (repo %s)\n", versionLine, v)
	return 0
}

func cmdDoctor(root string, stdout, stderr io.Writer) int {
	fmt.Fprintf(stdout, "repo root: %s\n", root)

	requiredTools := []struct {
		name string
		args []string
	}{
		{"go", []string{"version"}},
		{"node", []string{"--version"}},
		{"npm", []string{"--version"}},
		{"git", []string{"--version"}},
	}

	failed := false
	for _, tool := range requiredTools {
		out, err := capture("", tool.name, tool.args...)
		if err != nil {
			fmt.Fprintf(stdout, "[missing] %-4s (%v)\n", tool.name, err)
			failed = true
			continue
		}
		fmt.Fprintf(stdout, "[ok]      %-4s %s\n", tool.name, out)
	}

	requiredFiles := []string{
		"go.work",
		"package.json",
		"package-lock.json",
		"VERSION",
		filepath.Join(".agents", "plan", "MASTER-PLAN.md"),
	}
	for _, rel := range requiredFiles {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			fmt.Fprintf(stdout, "[missing] %s\n", rel)
			failed = true
		} else {
			fmt.Fprintf(stdout, "[ok]      %s\n", rel)
		}
	}

	if !prettierInstalled(root) {
		fmt.Fprintln(stdout, "[warn]    node_modules/prettier missing; run `crafttool bootstrap`")
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules")); err != nil {
		fmt.Fprintln(stdout, "[warn]    node_modules missing; run `crafttool bootstrap`")
	}

	if failed {
		fmt.Fprintln(stderr, "doctor: required toolchain or files missing")
		return 1
	}
	fmt.Fprintln(stdout, "doctor: OK")
	return 0
}

func cmdBootstrap(root string, stdout, stderr io.Writer) int {
	// Tool checks are required before touching npm.
	for _, tool := range []string{"go", "node", "npm"} {
		if !toolAvailable(tool) {
			fmt.Fprintf(stderr, "bootstrap: required tool %q not found\n", tool)
			return 1
		}
	}

	lock := filepath.Join(root, "package-lock.json")
	if _, err := os.Stat(lock); err != nil {
		fmt.Fprintf(stderr, "bootstrap: %s missing; run `npm install` once and commit the lockfile\n", lock)
		return 1
	}

	if prettierInstalled(root) {
		fmt.Fprintln(stdout, "[bootstrap] npm dependencies already installed; skipping npm ci")
	} else {
		fmt.Fprintln(stdout, "[bootstrap] installing npm dependencies (npm ci)...")
		if err := runNPM(root, stdout, stderr, "ci"); err != nil {
			fmt.Fprintf(stderr, "bootstrap: npm ci failed: %v\n", err)
			return 1
		}
	}

	modules, err := workspaceModules(root)
	if err != nil {
		fmt.Fprintf(stderr, "bootstrap: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "[bootstrap] Go workspace modules: %s\n", strings.Join(modules, ", "))
	fmt.Fprintln(stdout, "[bootstrap] OK; next: go run ./tools/cmd/crafttool verify")
	return 0
}

func cmdVerify(root string, args []string, stdout, stderr io.Writer) int {
	skipFormat := false
	for _, arg := range args {
		switch arg {
		case "--skip-format":
			skipFormat = true
		case "-h", "--help":
			fmt.Fprintln(stdout, "usage: crafttool verify [--skip-format]")
			return 0
		default:
			fmt.Fprintf(stderr, "verify: unknown flag %q\n", arg)
			return 2
		}
	}

	modules, err := workspaceModules(root)
	if err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}

	fmt.Fprintln(stdout, "[verify] gofmt")
	if err := checkGofmt(root, modules, stdout, stderr); err != nil {
		fmt.Fprintf(stderr, "verify: gofmt: %v\n", err)
		return 1
	}

	for _, mod := range modules {
		dir := filepath.Join(root, mod)

		fmt.Fprintf(stdout, "[verify] go vet ./... (%s)\n", mod)
		if err := run("go", dir, stdout, stderr, "vet", "./..."); err != nil {
			fmt.Fprintf(stderr, "verify: go vet failed in %s: %v\n", mod, err)
			return 1
		}

		fmt.Fprintf(stdout, "[verify] go test ./... (%s)\n", mod)
		if err := run("go", dir, stdout, stderr, "test", "./..."); err != nil {
			fmt.Fprintf(stderr, "verify: go test failed in %s: %v\n", mod, err)
			return 1
		}
	}

	if skipFormat {
		fmt.Fprintln(stdout, "[verify] prettier check skipped (--skip-format)")
	} else {
		if !prettierInstalled(root) {
			fmt.Fprintln(stderr, "verify: prettier not installed; run `crafttool bootstrap` first")
			return 1
		}
		fmt.Fprintln(stdout, "[verify] prettier check")
		if err := runNPM(root, stdout, stderr, "run", "format:check"); err != nil {
			fmt.Fprintf(stderr, "verify: prettier check failed: %v\n", err)
			return 1
		}
	}

	fmt.Fprintln(stdout, "[verify] OK")
	return 0
}

func checkGofmt(root string, modules []string, stdout, stderr io.Writer) error {
	if len(modules) == 0 {
		return errors.New("no Go modules found in go.work")
	}
	args := append([]string{"-l"}, modules...)
	cmd := exec.Command("gofmt", args...)
	cmd.Dir = root
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		fmt.Fprint(stderr, errOut.String())
		return err
	}
	unformatted := strings.TrimSpace(out.String())
	if unformatted != "" {
		fmt.Fprintf(stdout, "gofmt would change:\n%s\n", unformatted)
		return errors.New("unformatted Go files; run `gofmt -w` on the paths above")
	}
	return nil
}

// workspaceModules parses go.work and returns module directories (as written,
// with "./" removed and forward slashes normalized for display/tests).
func workspaceModules(root string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(root, "go.work"))
	if err != nil {
		return nil, err
	}
	return parseGoWork(string(b))
}

func parseGoWork(content string) ([]string, error) {
	var modules []string
	sc := bufio.NewScanner(strings.NewReader(content))
	inBlock := false
	for sc.Scan() {
		line := sc.Text()
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case inBlock:
			if line == ")" {
				inBlock = false
				continue
			}
			modules = append(modules, cleanModulePath(line))
		case line == "use (":
			inBlock = true
		case strings.HasPrefix(line, "use ("):
			rest := strings.TrimSpace(strings.TrimPrefix(line, "use ("))
			if rest != "" && rest != ")" {
				modules = append(modules, cleanModulePath(strings.TrimSuffix(rest, ")")))
			}
			if !strings.HasSuffix(rest, ")") {
				inBlock = true
			}
		case strings.HasPrefix(line, "use "):
			modules = append(modules, cleanModulePath(strings.TrimSpace(strings.TrimPrefix(line, "use "))))
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(modules) == 0 {
		return nil, errors.New("go.work has no use directives")
	}
	return modules, nil
}

func cleanModulePath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"`)
	p = strings.TrimPrefix(p, "./")
	return filepath.ToSlash(p)
}

func capture(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// toolAvailable reports whether a required CLI tool can print its version.
// go uses a subcommand ("go version") while node/npm/git use "--version".
func toolAvailable(name string) bool {
	args := []string{"--version"}
	if name == "go" {
		args = []string{"version"}
	}
	_, err := capture("", name, args...)
	return err == nil
}

func run(name, dir string, stdout, stderr io.Writer, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	return cmd.Run()
}

func prettierInstalled(root string) bool {
	names := []string{"prettier"}
	if runtime.GOOS == "windows" {
		names = []string{"prettier.cmd", "prettier"}
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(root, "node_modules", ".bin", name)); err == nil {
			return true
		}
	}
	return false
}

// runNPM invokes npm. On Windows npm is a .cmd shim, so route through cmd.exe
// to avoid CreateProcess failing on a script file.
func runNPM(dir string, stdout, stderr io.Writer, args ...string) error {
	if runtime.GOOS == "windows" {
		cmdArgs := append([]string{"/d", "/c", "npm"}, args...)
		return run("cmd.exe", dir, stdout, stderr, cmdArgs...)
	}
	return run("npm", dir, stdout, stderr, args...)
}
