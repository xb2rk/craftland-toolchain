// Command fcwrap is the Studio slot wrapper (Phase 9.6): it
// sits where Studio expects the stock fccompile.exe and routes
// each invocation by kind and configured mode — stock
// passthrough, shadow comparison, or our compiler for
// preview/editor builds. Publish/build stay stock-owned unless
// the dangerous mode is doubly unlocked. Configuration comes
// from .fcwrap.json (project or beside this binary), dev flags
// (-fcwrap-*), and the rollback env kill-switch; see
// internal/studiowrap.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"

	"craftland/compiler/internal/studiowrap"
)

// execStockRunner is the production StockRunner: process
// execution belongs to the binary layer (archguard core purity
// keeps os/exec out of internal packages).
type execStockRunner struct{}

func (execStockRunner) Run(exe string, args []string, dir string, stdout, stderr io.Writer) int {
	cmd := exec.Command(exe, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = os.Environ()
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode()
		}
		fmt.Fprintf(stderr, "fcwrap: stock run: %v\n", err)
		return 1
	}
	return 0
}

func main() {
	own, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fcwrap:", err)
		os.Exit(1)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fcwrap:", err)
		os.Exit(1)
	}
	os.Exit(studiowrap.Run(os.Args[1:], own, cwd, os.Stdout, os.Stderr, execStockRunner{}))
}
