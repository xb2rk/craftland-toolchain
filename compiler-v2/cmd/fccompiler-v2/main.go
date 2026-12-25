package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"craftland/compiler-v2/internal/backend/ob56"
	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/driver"
)

func main() {
	var (
		outDir     string
		workers    int
		schema     string
		idMode     string
		idSeqStart uint64
	)
	flag.StringVar(&outDir, "out", "", "output directory for emitted artifacts")
	flag.IntVar(&workers, "workers", 0, "parallel workers (0 = NumCPU)")
	flag.StringVar(&schema, "schema", "stock-ob56", "schema name (stock-ob56)")
	flag.StringVar(&idMode, "id-mode", "hash", "id allocator: hash|stock-seq")
	flag.Uint64Var(&idSeqStart, "id-seq-start", 0, "stock-seq pre-allocation counter")
	flag.Parse()

	files := flag.Args()
	if len(files) == 0 {
		fmt.Fprintln(os.Stderr, "fccompiler-v2: no input .fcg files")
		os.Exit(2)
	}

	reg, err := selectSchema(schema)
	if err != nil {
		fmt.Fprintln(os.Stderr, "fccompiler-v2:", err)
		os.Exit(2)
	}

	// Stable input order regardless of shell glob/order.
	sort.Strings(files)

	var alloc *ob56.IDAlloc
	if idMode == "stock-seq" {
		alloc = &ob56.IDAlloc{Mode: ob56.IDModeStockSeq, Counter: idSeqStart}
	}
	s := driver.New(driver.Options{Workers: workers, Schema: reg, IDAlloc: alloc})
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fccompiler-v2:", err)
			os.Exit(1)
		}
		s.AddSource(filepath.Base(name), b)
	}

	res := s.Run()
	if res.Diagnostics.HasError() {
		for _, d := range res.Diagnostics {
			fmt.Fprintln(os.Stderr, d.Error())
		}
		os.Exit(1)
	}

	if outDir == "" {
		// No -out: just report success (useful for smoke checks).
		fmt.Printf("fccompiler-v2: ok (%d artifact(s))\n", len(res.Artifacts))
		return
	}

	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "fccompiler-v2:", err)
		os.Exit(1)
	}
	for _, a := range res.Artifacts {
		path := filepath.Join(outDir, a.Name)
		if err := os.WriteFile(path, a.Bytes, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fccompiler-v2:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("fccompiler-v2: wrote %d artifact(s) to %s\n", len(res.Artifacts), outDir)
}

func selectSchema(name string) (compwire.Schema, error) {
	switch name {
	case "stock-ob56", "synthetic-ob56-m2", "":
		// synthetic-ob56-m2 kept as alias for backward compat; emits real stock schema now.
		return compwire.StockOB56Schema(), nil
	default:
		return nil, fmt.Errorf("unknown schema %q (supported: stock-ob56)", name)
	}
}
