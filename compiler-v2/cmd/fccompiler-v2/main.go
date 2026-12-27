// Command fccompiler-v2 is the clean-room Studio slot compiler (Hướng 2).
// Publish/build invocations are always stock-direct; canonical preview flags
// run the emitter with atomic output swap and bounded telemetry.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/studiowrap"
)

func main() {
	buildKind := os.Getenv("FCC_BUILD_KIND")
	cacheRoot := os.Getenv("FC_CACHE_DIR")
	if cacheRoot == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cacheRoot = filepath.Join(home, "AppData", "Local", "craftland-toolchain", "cache")
		}
	}
	cfg := config.Config{BuildKind: buildKind, Workers: runtime.NumCPU()}
	route, err := studiowrap.Run(context.Background(), cfg, os.Args[1:], cacheRoot)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fccompiler-v2:", err)
		os.Exit(1)
	}
	fmt.Printf("fccompiler-v2: %s\n", route.String())
}
