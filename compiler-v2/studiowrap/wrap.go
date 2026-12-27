package studiowrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/blobstore"
	"craftland/compiler-v2/config"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/session"
	"craftland/compiler-v2/source"
	"craftland/compiler-v2/toolchain"
)

// Route is a typed routing decision, never a free-form reason string.
type Route uint8

const (
	RouteEmitter Route = iota + 1
	RouteStockDirect
	RouteDelegate
)

func (r Route) String() string {
	switch r {
	case RouteEmitter:
		return "emitter-compile"
	case RouteStockDirect:
		return "stock-direct"
	case RouteDelegate:
		return "delegate"
	default:
		return "route(?)"
	}
}

// Request is the parsed Studio slot invocation (V1 studiowrap/args.go parity).
type Request struct {
	InputDir   string
	OutputDir  string
	EditorDir  string
	SymbolFile string
	Boundary   string
	Debug      bool
	Generate   bool
	BuildKind  string // "", "preview", "editor", "publish", "build"
	Extra      []string
}

var valueFlags = map[string]bool{"-i": true, "-o": true, "-e": true, "-s": true, "-bnd": true}
var delegateFlags = map[string]bool{
	"-c": true, "-k": true, "-m": true, "-beta": true,
	"-h": true, "--help": true, "-help": true,
	"-ver": true, "-version": true, "--version": true,
	"-agent": true, "-session": true, "-elog": true,
}

// ParseArgs parses canonical Studio flags. Unknown/help/version flags route to
// RouteDelegate untouched (Studio slot contract).
func ParseArgs(args []string) (Request, Route) {
	var req Request
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			req.Extra = append(req.Extra, args[i+1:]...)
			break
		}
		name, val, hasEq := strings.Cut(a, "=")
		if valueFlags[name] {
			if !hasEq {
				if i+1 >= len(args) {
					return req, RouteDelegate
				}
				i++
				val = args[i]
			}
			switch name {
			case "-i":
				req.InputDir = val
			case "-o":
				req.OutputDir = val
			case "-e":
				req.EditorDir = val
			case "-s":
				req.SymbolFile = val
			case "-bnd":
				req.Boundary = val
			}
			continue
		}
		if name == "-g" {
			req.Generate = true
			continue
		}
		if name == "-d" {
			req.Debug = true
			continue
		}
		if delegateFlags[name] {
			return req, RouteDelegate
		}
		return req, RouteDelegate
	}
	if req.InputDir == "" || req.OutputDir == "" || req.EditorDir == "" || req.SymbolFile == "" {
		return req, RouteDelegate
	}
	if strings.Contains(req.InputDir, ";") {
		return req, RouteDelegate
	}
	return req, RouteEmitter
}

// ResolveRoute applies the compile kind gate: publish/build always stock-direct.
func ResolveRoute(kind string, parsed Route) Route {
	if parsed != RouteEmitter {
		return parsed
	}
	switch kind {
	case "", "preview", "editor":
		return RouteEmitter
	default:
		return RouteStockDirect
	}
}

// Run executes one emitter slot invocation with atomic output swap and typed
// telemetry. Stock execution itself is delegated to the caller/slot (never to
// this binary) to prevent self-delegation loops.
func Run(ctx context.Context, cfg config.Config, args []string, cacheRoot string) (Route, error) {
	req, parsed := ParseArgs(args)
	route := ResolveRoute(cfg.BuildKind, parsed)
	if route != RouteEmitter {
		return route, nil
	}
	cfg.ApplyDefaults()
	mgr, err := source.Load(ctx, source.Options{
		AssetsDir: req.InputDir, EditorGenDir: req.EditorDir, Workers: cfg.Workers,
	})
	if err != nil {
		return RouteStockDirect, err
	}
	gen, err := toolchain.Load(ctx, cfg, mgr)
	if err != nil {
		return RouteStockDirect, err
	}
	var store *blobstore.Store
	if cacheRoot != "" {
		store, err = blobstore.Open(blobstore.DefaultPolicy(cacheRoot))
		if err != nil {
			return RouteStockDirect, err
		}
	}
	bundle, diags := session.Compile(ctx, gen, session.Options{Cache: store, Debug: cfg.Debug || req.Debug})
	if len(diags) != 0 || bundle == nil {
		return RouteStockDirect, fmt.Errorf("emitter compile rejected: %v", diags)
	}
	if err := writeBundleAtomic(req.OutputDir, bundle.Artifacts); err != nil {
		return RouteStockDirect, err
	}
	if store != nil {
		_ = store.AppendLog("telemetry.jsonl", []byte(fmt.Sprintf(`{"route":%q,"artifacts":%d}`, route.String(), len(bundle.Artifacts))))
	}
	return route, nil
}

// writeBundleAtomic stages a sibling directory and swaps it into place,
// preserving the previous output on any failure (V1 studiowrap/output.go parity).
func writeBundleAtomic(outDir string, artifacts []contract.Artifact) error {
	for _, a := range artifacts {
		if filepath.Base(a.Path) != a.Path || strings.Contains(a.Path, "..") {
			return fmt.Errorf("studiowrap: unsafe artifact path %q", a.Path)
		}
	}
	parent := filepath.Dir(outDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".stage-*")
	if err != nil {
		return err
	}
	for _, a := range artifacts {
		if err := os.WriteFile(filepath.Join(stage, a.Path), a.Bytes, 0o644); err != nil {
			_ = os.RemoveAll(stage)
			return err
		}
	}
	backup := outDir + ".old"
	_ = os.RemoveAll(backup)
	if _, err := os.Stat(outDir); err == nil {
		if err := os.Rename(outDir, backup); err != nil {
			_ = os.RemoveAll(stage)
			return err
		}
	}
	if err := os.Rename(stage, outDir); err != nil {
		_ = os.Rename(backup, outDir)
		_ = os.RemoveAll(stage)
		return err
	}
	_ = os.RemoveAll(backup)
	return nil
}
