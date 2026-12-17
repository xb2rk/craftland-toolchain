// Command crafttool is the single repo-local entrypoint for bootstrap,
// verification and (later) pinning/release operations.
//
// It is intentionally stdlib-only so a fresh checkout only needs Go, Node and
// npm. The main package is a thin wrapper around internal/crafttool so command
// behavior is unit-testable without spawning a process.
package main

import (
	"os"

	"craftland/tools/internal/crafttool"
)

func main() {
	os.Exit(crafttool.Run(os.Args[1:], os.Stdout, os.Stderr))
}
