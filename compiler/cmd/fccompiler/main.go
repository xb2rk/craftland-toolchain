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
// -ver/-h delegation. Explicit dev flags (--assets/--compiler/...)
// override the name rule: Studio never sends them, so an operator
// can still drive the installed binary in dev mode. The dev binary
// is named fccompiler (no underscore), which never matches.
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
// devFlagNames are tokens that only dev mode defines; seeing any
// of them selects dev mode regardless of the binary name.
var devFlagNames = map[string]bool{
	"-assets": true, "--assets": true,
	"-editorGen": true, "--editorGen": true,
	"-compiler": true, "--compiler": true,
	"-out": true, "--out": true,
	"-root": true, "--root": true,
	"-toolchain": true, "--toolchain": true,
	"-proof": true, "--proof": true,
	"-profiles": true, "--profiles": true,
	"-dialect": true, "--dialect": true,
	"-kind": true, "--kind": true,
	"-optimize": true, "--optimize": true,
}

func isSlotInvocation(argv0 string, args []string) bool {
	for _, a := range args {
		if a == "--" {
			break
		}
		key := a
		if eq := strings.IndexByte(a, '='); eq >= 0 {
			key = a[:eq]
		}
		if devFlagNames[key] {
			return false
		}
	}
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
