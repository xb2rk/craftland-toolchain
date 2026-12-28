package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"craftland/compiler-v3/internal/session"
)

const (
	version          = "1.14.1"
	msgInputEmpty    = "The input path cannot be empty."
	exitOK           = 0
	exitErr          = 1
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fccompile", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		i       = fs.String("i", "", "input path,example: -i ./Assets;./Other/AssetsFolder1;./Other/AssetsFolder2")
		o       = fs.String("o", "./Temp/UGCLanguage/compiled", "compile output path")
		e       = fs.String("e", "./Temp/UGCLanguage//editorGen", "editor gen lib file path")
		s       = fs.String("s", "./Temp/UGCLanguage/editorGen/EditorGenSymbol.json", "symbol file path,example: -s symbolA.json")
		g       = fs.Bool("g", false, "generate additional compilation data")
		d       = fs.Bool("d", false, "compile in debug mode")
		k       = fs.Bool("k", false, "set bytes name same with fcg file")
		m       = fs.Bool("m", false, "compile to metadata")
		c       = fs.Bool("c", false, "collect string")
		beta    = fs.Bool("beta", false, "compile in beta mode")
		bnd     = fs.String("bnd", "", "log split string")
		agent   = fs.String("agent", "", "caller marker in the form <agent>[_<model>], implies -elog")
		sess    = fs.String("session", "", "caller session id, used as an aggregation key in compile events")
		elog    = fs.Bool("elog", false, "record compile events to a local jsonl file")
		ver     = fs.Bool("ver", false, "show version code")
	)

	if err := fs.Parse(args); err != nil {
		// flag package already printed error + usage to stderr for ContinueOnError.
		// Stock behavior (observed): also prints input-empty and exits 1.
		fmt.Fprintln(stderr, msgInputEmpty)
		return exitErr
	}

	if *ver {
		fmt.Fprintln(stdout, version)
		return exitOK
	}

	input := strings.TrimSpace(*i)
	if input == "" {
		fmt.Fprintln(stderr, msgInputEmpty)
		return exitErr
	}

	roots := splitInputs(input)
	displayRoots := append([]string(nil), roots...)
	elogEnabled := *elog || strings.TrimSpace(*agent) != ""
	_ = beta
	_ = c
	_ = bnd
	_ = sess
	_ = elogEnabled

	// TEMPORARY (Inc7): -k/-m output shape not fully proven/byte-identical.
	// Delegate to stock fccompile to keep tests usable until REA/Ghidra evidence lands.
	if *k || *m {
		return delegateStock(args, stdout, stderr)
	}

	res, err := session.Compile(context.Background(), session.Options{
		InputDirs:    roots,
		DisplayRoots: displayRoots,
		OutputDir:    *o,
		EditorGenDir: *e,
		SymbolPath:   *s,
		Debug:        *d,
		Generate:     *g,
		Metadata:     *m,
		KeepName:     *k,
		Collect:      *c,
		Beta:         *beta,
		ELog:         elogEnabled,
		Agent:        *agent,
		Session:      *sess,
		Bound:        *bnd,
	})
	if err != nil {
		fmt.Fprintln(stderr, err.Error())
		return exitErr
	}
	for _, d := range res.Diagnostics {
		fmt.Fprintln(stderr, d.Message)
	}
	if len(res.Diagnostics) > 0 {
		return exitErr
	}
	if err := session.WriteBundle(*o, res.Bundle); err != nil {
		fmt.Fprintln(stderr, err.Error())
		return exitErr
	}
	return exitOK
}

func splitInputs(s string) []string {
	parts := strings.Split(s, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, p)
	}
	return out
}

func delegateStock(args []string, stdout, stderr io.Writer) int {
	exe := stockExe()
	if exe == "" {
		fmt.Fprintln(stderr, "fccompile: stock delegate unavailable for -k/-m")
		return exitErr
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		fmt.Fprintln(stderr, err.Error())
		return exitErr
	}
	return exitOK
}

func stockExe() string {
	if v := os.Getenv("FC_STOCK_EXE"); v != "" {
		return v
	}
	root := os.Getenv("FC_RELEASE_ROOT")
	if root == "" {
		local := os.Getenv("LOCALAPPDATA")
		if local != "" {
			root = filepath.Join(local, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
		}
	}
	if root == "" {
		return ""
	}
	p := filepath.Join(root, "fccompile.exe")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
