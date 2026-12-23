// Command fccompiler is the compiler2 binary: Studio slot adapter
// plus dev CLI in one executable, mirroring the v1 binary's roles.
// The compile engine lands in later V milestones; this entry point
// is intentionally inert until then.
package main

import (
	"fmt"
	"os"
)

const version = "0.1.0-dev"

func main() {
	for _, a := range os.Args[1:] {
		if a == "-version" || a == "--version" || a == "-ver" {
			fmt.Println("fccompiler2 " + version)
			return
		}
	}
	fmt.Fprintln(os.Stderr, "fccompiler2: engine not yet implemented (V0 foundation)")
	os.Exit(2)
}
