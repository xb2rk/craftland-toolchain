package studiowrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/backend"
	"craftland/compiler/contract"
)

type compareFunc func(backend.ParityRequest) (backend.ParityReport, error)

func (h *harness) configWithCompare(comp Compiler, runner StockRunner, compare compareFunc) Config {
	cfg := h.config(comp, runner)
	cfg.Compare = compare
	return cfg
}

func (h *harness) shadowEvents(t *testing.T) []shadowEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(h.cacheRoot, "shadow.jsonl"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	var out []shadowEvent
	for _, line := range bytes.Split(bytes.TrimSpace(raw), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event shadowEvent
		if err := json.Unmarshal(line, &event); err != nil {
			t.Fatalf("shadow line %q: %v", line, err)
		}
		out = append(out, event)
	}
	return out
}

func (h *harness) writeStockOutput(t *testing.T, files map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(h.outAbs(), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(h.outAbs(), name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestShadowModeEqualDiffAndCache(t *testing.T) {
	t.Run("equal", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		var requests []backend.ParityRequest
		compare := func(req backend.ParityRequest) (backend.ParityReport, error) {
			requests = append(requests, req)
			return backend.ParityReport{StockFiles: 2, EmitterFiles: len(req.EmitterFiles)}, nil
		}
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, comp.files)
			return 0
		}}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("shadow equal exit = %d", exit)
		}
		if len(requests) != 1 {
			t.Fatalf("compare requests = %d, want 1", len(requests))
		}
		req := requests[0]
		if req.AssetsDir != h.assets || req.EditorGenDir != h.egen ||
			req.CompilerPath != h.stock || req.ToolchainDir != filepath.Dir(h.stock) ||
			req.StockDir != h.outAbs() || len(req.EmitterFiles) != 2 {
			t.Fatalf("compare request = %+v", req)
		}
		events := h.events(t)
		if len(events) != 1 {
			t.Fatalf("telemetry = %d", len(events))
		}
		ev := events[0]
		if ev.Route != "shadow-stock" || ev.Reason != "shadow-equal" || ev.ShadowStatus != "equal" ||
			!ev.ShadowEqual || ev.ShadowDiff != 0 || ev.Mode != "shadow" || ev.Exit != 0 {
			t.Fatalf("shadow telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)
		if len(shadow) != 1 || shadow[0].Status != "equal" || shadow[0].Diff == nil ||
			shadow[0].Diff.StockFiles != 2 || shadow[0].Diff.EmitterFiles != 2 ||
			shadow[0].Diff.AssemblyDiffCount != 0 {
			t.Fatalf("shadow log = %+v", shadow)
		}
		// A second shadow build must use the verified L3 entry without
		// recompiling, while still keeping stock output authoritative.
		comp2 := newFakeCompiler()
		comp2.compileErr = errors.New("shadow cache hit must not compile")
		if exit := Run(context.Background(), h.configWithCompare(comp2, runner, compare)); exit != 0 {
			t.Fatalf("second shadow exit = %d", exit)
		}
		if _, compiles := comp2.counts(); compiles != 0 {
			t.Fatalf("shadow cache hit compiled %d times", compiles)
		}
		if len(requests) != 2 {
			t.Fatalf("compare requests = %d, want 2", len(requests))
		}
		events = h.events(t)
		if len(events) != 2 || !events[1].CacheHit || events[1].Reason != "shadow-equal" || !events[1].ShadowEqual {
			t.Fatalf("second shadow telemetry = %+v", events)
		}
	})

	t.Run("diff", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, map[string][]byte{
				"ScriptManifest.json": []byte("stock-manifest"),
				"extra-stock.bin":     []byte("stock-only"),
			})
			return 0
		}}
		compare := func(req backend.ParityRequest) (backend.ParityReport, error) {
			return backend.ParityReport{
				StockFiles:    2,
				EmitterFiles:  len(req.EmitterFiles),
				MissingStock:  []string{"AAAA.fccb"},
				AssemblyDiffs: []string{"Main.fcg"},
			}, nil
		}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("shadow diff exit = %d", exit)
		}
		ev := h.events(t)[0]
		if ev.Route != "shadow-stock" || ev.Reason != "shadow-diff" || ev.ShadowStatus != "diff" ||
			ev.ShadowEqual || ev.ShadowDiff != 2 {
			t.Fatalf("shadow diff telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)
		if len(shadow) != 1 || shadow[0].Status != "diff" || shadow[0].Diff == nil ||
			shadow[0].Diff.MissingStockCount != 1 || shadow[0].Diff.AssemblyDiffCount != 1 ||
			len(shadow[0].Diff.MissingStock) != 1 || shadow[0].Diff.MissingStock[0] != "AAAA.fccb" ||
			shadow[0].Diff.AssemblyDiffs[0] != "Main.fcg" {
			t.Fatalf("shadow diff log = %+v", shadow)
		}
		// Stock output is authoritative and must not be replaced.
		got, err := os.ReadFile(filepath.Join(h.outAbs(), "ScriptManifest.json"))
		if err != nil || string(got) != "stock-manifest" {
			t.Fatalf("stock output changed: %q (err %v)", got, err)
		}
		if _, err := os.Stat(filepath.Join(h.outAbs(), "AAAA.fccb")); !os.IsNotExist(err) {
			t.Fatalf("emitter file leaked into stock output: %v", err)
		}
	})

	t.Run("diff sample bounded", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, comp.files)
			return 0
		}}
		diffs := make([]string, 40)
		for i := range diffs {
			diffs[i] = fmt.Sprintf("Scripts/Graph%02d.fcg", i)
		}
		compare := func(req backend.ParityRequest) (backend.ParityReport, error) {
			return backend.ParityReport{
				StockFiles:   2,
				EmitterFiles: len(req.EmitterFiles),
				GraphDiffs:   diffs,
			}, nil
		}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("shadow sample exit = %d", exit)
		}
		ev := h.events(t)[0]
		if ev.ShadowDiff != 40 || ev.Reason != "shadow-diff" {
			t.Fatalf("sample telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)[0]
		if shadow.Diff == nil || shadow.Diff.GraphDiffCount != 40 ||
			len(shadow.Diff.GraphDiffs) != shadowDiffListLimit {
			t.Fatalf("sample shadow log = %+v", shadow.Diff)
		}
	})
}

func TestShadowModeErrorsAndStockFailure(t *testing.T) {
	t.Run("generation changed with an L3 hit", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		changed := false
		comp.loadFn = func(_ context.Context, opts backend.LoadOptions) (contract.PreparedInputs, error) {
			in := fakeInputs(opts)
			if changed {
				in.EditorGenFiles[0].SHA256 = "changed-editor-generation"
			}
			return in, nil
		}
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, comp.files)
			return 0
		}}
		compare := func(backend.ParityRequest) (backend.ParityReport, error) {
			return backend.ParityReport{}, nil
		}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("cold shadow: %d", exit)
		}
		drifting := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			changed = true
			h.writeStockOutput(t, comp.files)
			return 0
		}}
		if exit := Run(context.Background(), h.configWithCompare(comp, drifting, compare)); exit != 0 {
			t.Fatalf("shadow must return the stock exit: %d", exit)
		}
		ev := h.events(t)[1]
		if !ev.CacheHit || ev.ShadowEqual || ev.Reason != "shadow-compare-error" {
			t.Fatalf("drifting shadow telemetry = %+v", ev)
		}
		if _, compiles := comp.counts(); compiles != 1 {
			t.Fatalf("compiles = %d, want only the cold build", compiles)
		}
	})

	t.Run("emitter error", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		comp.compileErr = errors.New("emitter boom")
		comp.diagnostics = []contract.Diagnostic{{Severity: "error", Code: "E_TEST", Message: "boom"}}
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, map[string][]byte{"ScriptManifest.json": []byte("stock")})
			return 0
		}}
		compare := compareFunc(func(backend.ParityRequest) (backend.ParityReport, error) {
			t.Fatal("compare must not run after emitter error")
			return backend.ParityReport{}, nil
		})
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("shadow emitter error exit = %d", exit)
		}
		ev := h.events(t)[0]
		if ev.Route != "shadow-stock" || ev.Reason != "shadow-emitter-error" ||
			ev.ShadowStatus != "emitter-error" || ev.Diagnostics != 1 {
			t.Fatalf("shadow error telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)
		if len(shadow) != 1 || shadow[0].Status != "emitter-error" || shadow[0].Error == "" || shadow[0].Diff != nil {
			t.Fatalf("shadow error log = %+v", shadow)
		}
		got, err := os.ReadFile(filepath.Join(h.outAbs(), "ScriptManifest.json"))
		if err != nil || string(got) != "stock" {
			t.Fatalf("stock output changed on emitter error: %q (err %v)", got, err)
		}
	})

	t.Run("compare error", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		runner := &fakeRunner{fn: func(_ context.Context, _ string, _ []string, _ string) int {
			h.writeStockOutput(t, comp.files)
			return 0
		}}
		compare := compareFunc(func(backend.ParityRequest) (backend.ParityReport, error) {
			return backend.ParityReport{}, errors.New("compare boom")
		})
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 0 {
			t.Fatalf("compare error exit = %d, want stock 0", exit)
		}
		ev := h.events(t)[0]
		if ev.Route != "shadow-stock" || ev.Reason != "shadow-compare-error" ||
			ev.ShadowStatus != "compare-error" || ev.ShadowDiff != 0 {
			t.Fatalf("compare error telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)
		if len(shadow) != 1 || shadow[0].Status != "compare-error" || shadow[0].Error == "" || shadow[0].Diff != nil {
			t.Fatalf("compare error log = %+v", shadow)
		}
	})

	t.Run("stock failure", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "shadow"
		comp := newFakeCompiler()
		runner := &fakeRunner{code: 9}
		compare := compareFunc(func(backend.ParityRequest) (backend.ParityReport, error) {
			t.Fatal("compare must not run after stock failure")
			return backend.ParityReport{}, nil
		})
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, compare)); exit != 9 {
			t.Fatalf("shadow stock failure exit = %d, want 9", exit)
		}
		if loads, compiles := comp.counts(); loads != 1 || compiles != 0 {
			t.Fatalf("stock failure must only capture initial inputs: %d/%d", loads, compiles)
		}
		ev := h.events(t)[0]
		if ev.Route != "shadow-stock" || ev.Reason != "stock-failed" || ev.ShadowStatus != "stock-failed" || ev.Exit != 9 {
			t.Fatalf("stock failure telemetry = %+v", ev)
		}
		shadow := h.shadowEvents(t)
		if len(shadow) != 1 || shadow[0].Status != "stock-failed" || shadow[0].ExitCode != 9 {
			t.Fatalf("stock failure log = %+v", shadow)
		}
	})
}

func TestModesOffRollbackAndAllowlist(t *testing.T) {
	noCompare := compareFunc(func(backend.ParityRequest) (backend.ParityReport, error) {
		t.Fatal("canonical compare must not run on stock-direct routes")
		return backend.ParityReport{}, nil
	})

	t.Run("mode off", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "off"
		comp := newFakeCompiler()
		runner := &fakeRunner{code: 5}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, noCompare)); exit != 5 {
			t.Fatalf("off exit = %d", exit)
		}
		if loads, compiles := comp.counts(); loads != 0 || compiles != 0 {
			t.Fatalf("emitter called in off mode: %d/%d", loads, compiles)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-direct" || ev.Reason != "mode-off" || ev.Mode != "off" || ev.Exit != 5 {
			t.Fatalf("off telemetry = %+v", ev)
		}
	})

	t.Run("rollback pin wins over allowlist", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_MODE"] = "serve"
		h.env["FC_WRAPPER_ROLLBACK"] = "1"
		h.env["FC_WRAPPER_ALLOWLIST"] = "*"
		comp := newFakeCompiler()
		runner := &fakeRunner{code: 6}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, noCompare)); exit != 6 {
			t.Fatalf("rollback exit = %d", exit)
		}
		if loads, compiles := comp.counts(); loads != 0 || compiles != 0 {
			t.Fatalf("emitter called during rollback: %d/%d", loads, compiles)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-direct" || ev.Reason != "rollback" || ev.Exit != 6 {
			t.Fatalf("rollback telemetry = %+v", ev)
		}
	})

	t.Run("allowlist pilot", func(t *testing.T) {
		h := newHarness(t)
		h.env["FC_WRAPPER_ALLOWLIST"] = "SomeOtherProject"
		comp := newFakeCompiler()
		runner := &fakeRunner{code: 4}
		if exit := Run(context.Background(), h.configWithCompare(comp, runner, noCompare)); exit != 4 {
			t.Fatalf("not allowlisted exit = %d", exit)
		}
		if loads, compiles := comp.counts(); loads != 0 || compiles != 0 {
			t.Fatalf("emitter called outside allowlist: %d/%d", loads, compiles)
		}
		ev := h.events(t)[0]
		if ev.Route != "stock-direct" || ev.Reason != "not-allowlisted" {
			t.Fatalf("allowlist telemetry = %+v", ev)
		}

		h2 := newHarness(t)
		h2.env["FC_WRAPPER_ALLOWLIST"] = filepath.Base(h2.root)
		comp2 := newFakeCompiler()
		runner2 := &fakeRunner{code: 7}
		if exit := Run(context.Background(), h2.configWithCompare(comp2, runner2, noCompare)); exit != 0 {
			t.Fatalf("allowlisted exit = %d", exit)
		}
		if _, compiles := comp2.counts(); compiles != 1 {
			t.Fatalf("allowlisted compiles = %d", compiles)
		}
		if calls := runner2.recorded(); len(calls) != 0 {
			t.Fatalf("stock called for allowlisted project: %+v", calls)
		}
	})
}
