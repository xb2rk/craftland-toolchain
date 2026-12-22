// Command fccompiler is the stock-compatible compiler binary: one
// executable for both roles. Dropped into the Studio fccompile slot
// it routes Preview builds through the emitter plus caches and
// delegates or falls back to the stock compiler exactly as the former
// fcwrap adapter did. Without Studio flags it is the direct dev CLI
// (the former fcbackend): load inputs, compile, validate, write the
// output tree plus a proof report.
//
// Slot mode is selected when argv carries any Studio flag
// (-i/-o/-e/-s/-g/-bnd) or when the binary itself carries a slot
// file name (fccompile.exe / fccompile_external*): an installed
// slot binary must be indistinguishable from stock, including
// -ver/-h delegation. The dev binary is named fccompiler (no
// underscore), which never matches the slot rule.
package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/studiowrap"
)

func main() {
	os.Exit(run(os.Args[0], os.Args[1:], os.Stdout, os.Stderr))
}

func run(argv0 string, args []string, stdout, stderr io.Writer) int {
	if isSlotInvocation(argv0, args) {
		return studiowrap.Main(args, stdout, stderr)
	}
	return studiowrap.RunDev(args, os.Getenv, stdout, stderr)
}

// isSlotInvocation reports whether this invocation targets the Studio
// slot: the executable carries the slot file name, or argv contains
// any Studio compiler flag (as a bare token or -flag=value form).
func isSlotInvocation(argv0 string, args []string) bool {
	base := filepath.Base(argv0)
	if base == "fccompile.exe" || strings.HasPrefix(base, "fccompile_") {
		return true
	}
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
