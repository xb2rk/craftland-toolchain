// Command fccompiler is the stock-compatible compiler binary: one
// executable for both roles. Dropped into the Studio fccompile slot
// (any Studio argv flag present) it routes Preview builds through
// the emitter plus caches and delegates or falls back to the stock
// compiler exactly as the former fcwrap adapter did. Without Studio
// flags it is the direct dev CLI (the former fcbackend): load inputs,
// compile, validate, write the output tree plus a proof report.
package main

import (
	"io"
	"os"
	"strings"

	"craftland/compiler/internal/studiowrap"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if isSlotInvocation(args) {
		return studiowrap.Main(args, stdout, stderr)
	}
	return studiowrap.RunDev(args, os.Getenv, stdout, stderr)
}

// isSlotInvocation reports whether argv carries any Studio compiler
// flag, which selects slot (adapter) mode over dev mode.
func isSlotInvocation(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		for _, f := range []string{"-i", "-o", "-e", "-s", "-g", "-bnd"} {
			if a == f || strings.HasPrefix(a, f+"=") {
				return true
			}
		}
	}
	return false
}
