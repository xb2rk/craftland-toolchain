// Command fccompile is the compiler binary entry point.
//
// Phase 0 skeleton (branch refactor/v1): the real pipeline lands
// package by package per docs/ROADMAP.md. Until internal/session
// exists this binary only reports that fact and exits nonzero, so a
// stray invocation can never be mistaken for a successful compile.
package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "fccompile: skeleton (refactor/v1 phase 0); see docs/ROADMAP.md")
	os.Exit(2)
}
