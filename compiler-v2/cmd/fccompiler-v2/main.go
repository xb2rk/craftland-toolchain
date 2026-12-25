package main

import (
	"fmt"
	"os"

	"craftland/compiler-v2/internal/driver"
)

func main() {
	// M0 stub: the value here is that the command compiles and the driver/session
	// boundary is wired. Real flag parsing and the compile pipeline land in M1-M3.
	s := driver.New(driver.Options{})
	result := s.Run()

	if result.Diagnostics.HasError() {
		for _, d := range result.Diagnostics {
			fmt.Fprintln(os.Stderr, d.Error())
		}
		os.Exit(1)
	}

	fmt.Println("fccompiler-v2: M0 scaffold ok (no pipeline stages wired yet)")
}
