// Command fccompiler is the stock-compatible compiler binary. Dropped
// into the Studio fccompile slot it routes Preview builds through the
// emitter plus caches and delegates or falls back to the stock
// compiler exactly as the former fcwrap adapter did.
package main

import (
	"os"

	"craftland/compiler/internal/studiowrap"
)

// version is stamped at build time by crafttool bundle
// (-ldflags -X main.version=...); source builds report "dev".
var version = "dev"

func main() {
	os.Exit(studiowrap.Main(os.Args[1:], os.Stdout, os.Stderr))
}
