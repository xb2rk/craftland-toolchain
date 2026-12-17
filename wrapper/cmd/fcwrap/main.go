// Command fcwrap is the thin Studio compiler adapter. It parses Studio's
// invocation, locks the project, routes eligible Preview builds through the
// emitter plus L3 bundle cache, and falls back to the stock compiler direct
// for Publish, delegated flags and any emitter failure.
package main

import (
	"os"

	"craftland/wrapper/internal/fcwrap"
)

func main() {
	os.Exit(fcwrap.Main(os.Args[1:], os.Stdout, os.Stderr))
}
