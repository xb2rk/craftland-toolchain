package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"craftland/compiler/contract"
)

func sampleBundle(t *testing.T, tag string) contract.VerifiedBundle {
	t.Helper()
	tagHash := sha256.Sum256([]byte(tag))
	in := contract.PreparedInputs{
		ProjectID:      "demo-" + tag,
		Kind:           contract.InvocationPreview,
		DialectID:      "ob56-1.14.0",
		CompilerHash:   strings.Repeat("a", 64),
		LibrariesHash:  strings.Repeat("b", 64),
		MirrorHash:     strings.Repeat("c", 64),
		ProfileHash:    "profile",
		RegistryHash:   "registry",
		EditorStable:   "stable:" + strings.Repeat("d", 64),
		EditorVolatile: "generation:" + strings.Repeat("e", 64),
		Seed:           100017,
		EffectiveSeed:  100017,
		Sources:        []contract.SourceFile{{Path: "Main-" + tag + ".fcg", SHA256: hex.EncodeToString(tagHash[:]), Size: 12}},
		EditorGenFiles: []contract.SourceFile{{Path: "EditorGenSymbol.json", SHA256: strings.Repeat("2", 64), Size: 34}},
	}
	id := in.Identity(contract.GeneratorName, contract.GeneratorVersion, contract.ValidatorVersion)
	files := map[string][]byte{
		"ScriptManifest.json": []byte(`{"GraphID2Path":{}}` + "\n"),
		"AAAA.fccb":           []byte("assembly-" + tag),
		"BBBB":                []byte("graph-" + tag),
	}
	return contract.VerifiedBundle{
		Identity:        id,
		Producer:        contract.GeneratorName,
		ProducerVersion: contract.GeneratorVersion,
		Files:           files,
		Proof:           contract.ProofFor(id, files),
		Validation:      contract.ValidationResult{Valid: true},
	}
}

func newStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "cache")
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestStatsAndClean(t *testing.T) {
	s, root := newStore(t)
	empty, err := s.Stats()
	if err != nil || empty.Entries != 0 || empty.Bytes != 0 || !empty.Oldest.IsZero() {
		t.Fatalf("empty stats = %+v, %v", empty, err)
	}
	if removed, freed, err := s.Clean(); err != nil || removed != 0 || freed != 0 {
		t.Fatalf("empty clean = %d/%d, %v", removed, freed, err)
	}
	first := sampleBundle(t, "stats1")
	second := sampleBundle(t, "stats2")
	if err := s.Put(first); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(second); err != nil {
		t.Fatal(err)
	}
	// Unrelated cache layers/telemetry must survive Clean.
	telemetry := filepath.Join(root, "telemetry.jsonl")
	l1 := filepath.Join(root, "l1", "entry.bin")
	if err := os.MkdirAll(filepath.Dir(l1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(telemetry, []byte("log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(l1, []byte("l1"), 0o644); err != nil {
		t.Fatal(err)
	}
	stats, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Entries != 2 || stats.Bytes <= 0 || stats.Oldest.IsZero() || stats.Newest.IsZero() || stats.Oldest.After(stats.Newest) {
		t.Fatalf("stats = %+v", stats)
	}
	removed, freed, err := s.Clean()
	if err != nil {
		t.Fatal(err)
	}
	if removed != 2 || freed != stats.Bytes {
		t.Fatalf("clean = removed %d freed %d, want 2/%d", removed, freed, stats.Bytes)
	}
	if after, err := s.Stats(); err != nil || after.Entries != 0 || after.Bytes != 0 {
		t.Fatalf("stats after clean = %+v, %v", after, err)
	}
	for _, id := range []contract.BundleIdentity{first.Identity, second.Identity} {
		if _, hit, err := s.Get(id); err != nil || hit {
			t.Fatalf("entry survived clean: hit=%v err=%v", hit, err)
		}
	}
	for _, path := range []string{telemetry, l1} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("clean removed unrelated %s: %v", path, err)
		}
	}
	if err := s.Put(first); err != nil {
		t.Fatalf("Put after clean: %v", err)
	}
	if _, hit, err := s.Get(first.Identity); err != nil || !hit {
		t.Fatalf("Get after clean rebuild: hit=%v err=%v", hit, err)
	}
}

func TestPutGetRoundTrip(t *testing.T) {
	s, _ := newStore(t)
	want := sampleBundle(t, "roundtrip")
	if err := s.Put(want); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, hit, err := s.Get(want.Identity)
	if err != nil || !hit {
		t.Fatalf("Get = hit %v err %v", hit, err)
	}
	if got.Identity != want.Identity || got.Producer != want.Producer || got.ProducerVersion != want.ProducerVersion {
		t.Fatalf("metadata mismatch: %+v", got)
	}
	if !got.Validation.Valid {
		t.Fatal("validation lost on restore")
	}
	for name, data := range want.Files {
		if !bytes.Equal(got.Files[name], data) {
			t.Fatalf("file %s mismatch", name)
		}
	}
	if err := contract.VerifyProof(got.Proof, got.Files); err != nil {
		t.Fatalf("restored proof: %v", err)
	}
	if err := s.Put(want); err != nil {
		t.Fatalf("idempotent Put: %v", err)
	}
	// No staging directories left behind.
	parent := filepath.Dir(mustEntryDir(t, s, want.Identity))
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		t.Fatalf("unexpected cache parent contents: %v", entries)
	}
}

func mustEntryDir(t *testing.T, s *Store, id contract.BundleIdentity) string {
	t.Helper()
	dir, err := s.entryDir(id)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestMissingEntryIsMiss(t *testing.T) {
	s, _ := newStore(t)
	_, hit, err := s.Get(sampleBundle(t, "missing").Identity)
	if err != nil || hit {
		t.Fatalf("Get = hit %v err %v, want miss", hit, err)
	}
}

func TestProducerNamespaceIsolation(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "ns")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	// The cache must not serve the emitter entry for a different producer.
	in := contract.PreparedInputs{
		ProjectID: "demo-ns", Kind: contract.InvocationPreview, DialectID: "ob56-1.14.0",
		CompilerHash: strings.Repeat("a", 64), LibrariesHash: strings.Repeat("b", 64),
		MirrorHash: strings.Repeat("c", 64), ProfileHash: "profile", RegistryHash: "registry",
		EditorStable: "stable:" + strings.Repeat("d", 64), EditorVolatile: "generation:" + strings.Repeat("e", 64),
		Seed: 100017, EffectiveSeed: 100017,
		Sources:        []contract.SourceFile{{Path: "Main-ns.fcg", SHA256: strings.Repeat("1", 64), Size: 12}},
		EditorGenFiles: []contract.SourceFile{{Path: "EditorGenSymbol.json", SHA256: strings.Repeat("2", 64), Size: 34}},
	}
	stock := in.Identity("stock", "1.14.0", contract.ValidatorVersion)
	if _, hit, err := s.Get(stock); err != nil || hit {
		t.Fatalf("stock lookup = hit %v err %v, want miss", hit, err)
	}
	// Metadata claiming the wrong producer is rejected and removed.
	dir := mustEntryDir(t, s, b.Identity)
	metaPath := filepath.Join(dir, metadataName)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(raw, []byte(`"producer": "craftland-emitter"`), []byte(`"producer": "stock"`), 1)
	if bytes.Equal(raw, tampered) {
		t.Fatal("test tamper did not change metadata")
	}
	if err := os.WriteFile(metaPath, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err == nil || hit {
		t.Fatalf("tampered producer = hit %v err %v, want corrupt error", hit, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("corrupt entry was not removed: %v", err)
	}
}

func TestTamperedFileIsRejectedAndRemoved(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "tamper")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir := mustEntryDir(t, s, b.Identity)
	if err := os.WriteFile(filepath.Join(dir, filesDirName, "BBBB"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, hit, err := s.Get(b.Identity); err == nil || hit {
		t.Fatalf("tampered file = hit %v err %v, want corrupt error", hit, err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("corrupt entry was not removed: %v", err)
	}
	// Rebuild succeeds after corruption removal.
	if err := s.Put(b); err != nil {
		t.Fatalf("rebuild Put: %v", err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("rebuilt Get = hit %v err %v", hit, err)
	}
}

func TestTamperMetadataMissingExtraAndStale(t *testing.T) {
	t.Run("extra file", func(t *testing.T) {
		s, _ := newStore(t)
		b := sampleBundle(t, "extra")
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
		dir := mustEntryDir(t, s, b.Identity)
		if err := os.WriteFile(filepath.Join(dir, filesDirName, "extra"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, hit, err := s.Get(b.Identity); err == nil || hit {
			t.Fatalf("extra file = hit %v err %v", hit, err)
		}
	})
	t.Run("missing file", func(t *testing.T) {
		s, _ := newStore(t)
		b := sampleBundle(t, "missingfile")
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
		dir := mustEntryDir(t, s, b.Identity)
		if err := os.Remove(filepath.Join(dir, filesDirName, "BBBB")); err != nil {
			t.Fatal(err)
		}
		if _, hit, err := s.Get(b.Identity); err == nil || hit {
			t.Fatalf("missing file = hit %v err %v", hit, err)
		}
	})
	t.Run("stale identity metadata", func(t *testing.T) {
		s, _ := newStore(t)
		b := sampleBundle(t, "stale")
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
		other := sampleBundle(t, "other")
		dir := mustEntryDir(t, s, b.Identity)
		destroyed := mustEntryDir(t, s, other.Identity)
		if err := os.MkdirAll(filepath.Dir(destroyed), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(dir, destroyed); err != nil {
			t.Fatal(err)
		}
		if _, hit, err := s.Get(other.Identity); err == nil || hit {
			t.Fatalf("stale metadata = hit %v err %v", hit, err)
		}
	})
	t.Run("trailing metadata", func(t *testing.T) {
		s, _ := newStore(t)
		b := sampleBundle(t, "trailing")
		if err := s.Put(b); err != nil {
			t.Fatal(err)
		}
		dir := mustEntryDir(t, s, b.Identity)
		metaPath := filepath.Join(dir, metadataName)
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(metaPath, append(raw, []byte("{}")...), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, hit, err := s.Get(b.Identity); err == nil || hit {
			t.Fatalf("trailing metadata = hit %v err %v", hit, err)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("trailing entry was not removed: %v", err)
		}
	})
}

func TestPutRefusesUnsafeOrInvalidBundles(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*contract.VerifiedBundle)
	}{
		{"unvalidated", func(b *contract.VerifiedBundle) { b.Validation.Valid = false }},
		{"producer mismatch", func(b *contract.VerifiedBundle) { b.Producer = "other" }},
		{"missing manifest", func(b *contract.VerifiedBundle) {
			delete(b.Files, "ScriptManifest.json")
			b.Proof = contract.ProofFor(b.Identity, b.Files)
		}},
		{"bad proof", func(b *contract.VerifiedBundle) { b.Proof.TotalBytes++ }},
		{"string collection", func(b *contract.VerifiedBundle) {
			b.Files["StringCollection.json"] = []byte("{}")
			b.Proof = contract.ProofFor(b.Identity, b.Files)
		}},
		{"path traversal", func(b *contract.VerifiedBundle) {
			b.Files["../evil"] = []byte("x")
			b.Proof = contract.ProofFor(b.Identity, b.Files)
		}},
		{"absolute path", func(b *contract.VerifiedBundle) {
			b.Files[filepath.Join(t.TempDir(), "evil")] = []byte("x")
			b.Proof = contract.ProofFor(b.Identity, b.Files)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newStore(t)
			b := sampleBundle(t, "invalid")
			tc.mutate(&b)
			if err := s.Put(b); err == nil {
				t.Fatal("invalid bundle accepted")
			}
		})
	}
}

func TestPruneRemovesOldestEntries(t *testing.T) {
	s, root := newStore(t)
	a := sampleBundle(t, "prune-old")
	b := sampleBundle(t, "prune-new")
	if err := s.Put(a); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dirA := mustEntryDir(t, s, a.Identity)
	dirB := mustEntryDir(t, s, b.Identity)
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dirA, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dirB, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	sizeA, err := dirSize(dirA)
	if err != nil {
		t.Fatal(err)
	}
	sizeB, err := dirSize(dirB)
	if err != nil {
		t.Fatal(err)
	}
	// Budget exactly one entry: oldest (A) must be removed first even though
	// directory walk order is unspecified.
	removed, freed, err := s.Prune(sizeB)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 || freed < sizeA {
		t.Fatalf("Prune = removed %d freed %d (sizeA=%d sizeB=%d)", removed, freed, sizeA, sizeB)
	}
	if _, hit, err := s.Get(a.Identity); err != nil || hit {
		t.Fatalf("old entry still present: hit %v err %v", hit, err)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("new entry missing: hit %v err %v", hit, err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal(err)
	}
}

func TestPruneProtectsRecentlyUsedEntries(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "recent")
	if err := s.Put(b); err != nil {
		t.Fatal(err)
	}
	dir := mustEntryDir(t, s, b.Identity)
	// A successful restore refreshes the entry's last-use timestamp.
	time.Sleep(10 * time.Millisecond)
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("Get = hit %v err %v", hit, err)
	}
	removed, freed, err := s.Prune(0)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 0 || freed != 0 {
		t.Fatalf("Prune(0) removed recent entry: removed=%d freed=%d", removed, freed)
	}
	if _, hit, err := s.Get(b.Identity); err != nil || !hit {
		t.Fatalf("recent entry vanished: hit %v err %v", hit, err)
	}
	old := time.Now().Add(-2 * recentUseGrace)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	removed, _, err = s.Prune(0)
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("Prune(0) after grace removed %d entries, want 1", removed)
	}
}

func TestConcurrentPutGet(t *testing.T) {
	s, _ := newStore(t)
	b := sampleBundle(t, "concurrent")
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			writer, err := Open(s.Root())
			if err != nil {
				errs <- err
				return
			}
			if err := writer.Put(b); err != nil {
				errs <- err
				return
			}
			if got, hit, err := s.Get(b.Identity); err != nil || !hit || got.Identity != b.Identity {
				errs <- fmt.Errorf("Get after Put: hit=%t, err=%v", hit, err)
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent cache access: %v", err)
		}
	}
}
