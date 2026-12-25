package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler-v2/internal/cache"
	"craftland/compiler-v2/internal/compwire"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "synthetic", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSessionEndToEndSynthetic(t *testing.T) {
	s := New(Options{Workers: 2, Schema: compwire.StockOB56Schema()})
	s.AddSource("mini_graph.fcg", fixture(t, "mini_graph.fcg"))

	res := s.Run()
	if res.Diagnostics.HasError() {
		t.Fatalf("unexpected diagnostics: %v", res.Diagnostics)
	}
	// Expect stock-style graph blob + manifest.
	if len(res.Artifacts) < 1 {
		t.Fatalf("artifacts=%d", len(res.Artifacts))
	}
	var graph *Artifact
	for i := range res.Artifacts {
		if res.Artifacts[i].Name != "ScriptManifest.json" {
			graph = &res.Artifacts[i]
		}
	}
	if graph == nil { t.Fatal("missing graph artifact") }
	if len(graph.Bytes) == 0 { t.Fatal("empty artifact") }

	// Real OB56 graph blob (stock schema). Golden is byte-stable.
	golden := filepath.Join("..", "..", "testdata", "golden", "mini_graph.ob56.bin")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(golden, res.Artifacts[0].Bytes, 0o644); err != nil { t.Fatal(err) }
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(graph.Bytes, want) {
		t.Fatalf("output != golden: got %d want %d", len(graph.Bytes), len(want))
	}
	// Also sanity-check it decodes as real Graph.
	inner := compwire.UnwrapBlob(graph.Bytes)
	msg, err := compwire.Decode(inner, "Graph", compwire.StockOB56Schema())
	if err != nil { t.Fatalf("decode: %v", err) }
	if msg.GetStr(5) != "Lib" { t.Fatalf("name=%q", msg.GetStr(5)) }
}

func TestSessionDeterministicAcrossWorkerCounts(t *testing.T) {
	src := fixture(t, "mini_graph.fcg")

	run := func(workers int) []byte {
		s := New(Options{Workers: workers, Schema: compwire.StockOB56Schema()})
		s.AddSource("mini_graph.fcg", src)
		res := s.Run()
		if res.Diagnostics.HasError() {
			t.Fatalf("workers=%d: %v", workers, res.Diagnostics)
		}
			// pick graph artifact (non-manifest)
		var g []byte
		for i := range res.Artifacts {
			if res.Artifacts[i].Name != "ScriptManifest.json" { g = res.Artifacts[i].Bytes }
		}
		if len(g) == 0 { t.Fatalf("workers=%d: no graph", workers) }
		return g
	}

	b1 := run(1)
	b2 := run(2)
	b4 := run(4)

	if !bytes.Equal(b1, b2) || !bytes.Equal(b1, b4) {
		t.Fatalf("non-deterministic across workers: 1=%dB 2=%dB 4=%dB", len(b1), len(b2), len(b4))
	}
}

func TestSessionCacheHitPreservesByteIdenticalOutput(t *testing.T) {
	src := fixture(t, "mini_graph.fcg")
	mem := cache.NewMemory()

	// First run: cold cache.
	s1 := New(Options{Workers: 2, Schema: compwire.StockOB56Schema(), Cache: mem})
	s1.AddSource("mini_graph.fcg", src)
	r1 := s1.Run()
	if r1.Diagnostics.HasError() {
		t.Fatalf("cold: %v", r1.Diagnostics)
	}

	coldEntries := mem.Stats()
	if coldEntries == 0 {
		t.Fatal("expected cache entries after cold run")
	}

	// Second run: warm cache, same session config.
	s2 := New(Options{Workers: 2, Schema: compwire.StockOB56Schema(), Cache: mem})
	s2.AddSource("mini_graph.fcg", src)
	r2 := s2.Run()
	if r2.Diagnostics.HasError() {
		t.Fatalf("warm: %v", r2.Diagnostics)
	}

	// Third run: no cache (reference).
	s3 := New(Options{Workers: 1, Schema: compwire.StockOB56Schema()})
	s3.AddSource("mini_graph.fcg", src)
	r3 := s3.Run()
	if r3.Diagnostics.HasError() {
		t.Fatalf("nocache: %v", r3.Diagnostics)
	}

	pick := func(r Result) []byte {
		for i := range r.Artifacts { if r.Artifacts[i].Name != "ScriptManifest.json" { return r.Artifacts[i].Bytes } }
		return nil
	}
	bCold := pick(r1); bWarm := pick(r2); bNoCache := pick(r3)
	if len(bCold)==0 || len(bWarm)==0 || len(bNoCache)==0 { t.Fatalf("missing graph artifacts") }

	if !bytes.Equal(bCold, bNoCache) {
		t.Fatalf("cold != nocache: %d vs %d", len(bCold), len(bNoCache))
	}
	if !bytes.Equal(bWarm, bNoCache) {
		t.Fatalf("warm(cache hit) != nocache: %d vs %d", len(bWarm), len(bNoCache))
	}

	// Cache should not have grown (hits, no new keys).
	if mem.Stats() != coldEntries {
		t.Fatalf("cache entries changed on warm run: %d -> %d", coldEntries, mem.Stats())
	}
}

func TestSessionUnsupportedFailsClosed(t *testing.T) {
	s := New(Options{Workers: 1})
	s.AddSource("bad.fcg", fixture(t, "unknown_top_level.fcg"))
	res := s.Run()
	if !res.Diagnostics.HasError() {
		t.Fatal("expected diagnostics")
	}
}
