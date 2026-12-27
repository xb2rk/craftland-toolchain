package toolchain

import (
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"craftland/compiler-v2/config"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/source"
)

type countingOpener struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *countingOpener) open(path string) (io.ReadCloser, error) {
	c.mu.Lock()
	c.counts[filepath.Clean(path)]++
	c.mu.Unlock()
	return os.Open(path)
}

func (c *countingOpener) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[filepath.Clean(path)]
}

func hermeticSetup(t *testing.T) (config.Config, dialect.Descriptor) {
	t.Helper()
	dir := t.TempDir()
	compiler := filepath.Join(dir, "fccompile.exe")
	if err := os.WriteFile(compiler, []byte("fake-compiler"), 0o644); err != nil {
		t.Fatal(err)
	}
	libs := []string{"Math.fcc", "StdLibrary.fcc"}
	libHashes := make([]string, 0, len(libs))
	for _, name := range libs {
		body := []byte("library " + name)
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
		libHashes = append(libHashes, hashHex(body))
	}
	mirror := []byte(`{"types":{}}`)
	if err := os.WriteFile(filepath.Join(dir, "BuiltinSymbol.json"), mirror, 0o644); err != nil {
		t.Fatal(err)
	}
	meta := []byte("meta")
	if err := os.WriteFile(filepath.Join(dir, "UGCMetaTypeMap.bytes"), meta, 0o644); err != nil {
		t.Fatal(err)
	}
	libFiles := make([]source.File, len(libs))
	for i, name := range libs {
		body := []byte("library " + name)
		libFiles[i] = source.File{Path: name, Bytes: body, Digest: sha256.Sum256(body)}
	}
	libDigest := LibrariesDigest(libFiles)
	_ = libHashes
	desc := dialect.Descriptor{
		ID:              "hermetic",
		CompilerVersion: "test",
		Pins: dialect.ToolchainPins{
			Compiler:    hashHex([]byte("fake-compiler")),
			Libraries:   libDigest,
			Mirror:      hashHex(mirror),
			MetaTypeMap: hashHex(meta),
		},
		ImplicitEnumsSha: strings.Repeat("0", 64),
		Opcodes:          []dialect.OpcodeEntry{{Name: "Add", Code: 1, Carrier: 1}},
		Carriers:         []dialect.CarrierSpec{{ID: 1, Name: "int", ZeroLiteral: "0", Kind: 1}},
		WireSchemas:      []dialect.WireSchemaDef{{Kind: dialect.SchemaGraph, ID: 7, Name: "Graph", FieldCount: 20}},
	}
	cfg := config.Config{
		ToolchainDir: dir,
		CompilerPath: compiler,
		CacheRoot:    t.TempDir(),
		Workers:      2,
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	return cfg, desc
}

func TestHarvestOpensEachLibraryOnce(t *testing.T) {
	cfg, desc := hermeticSetup(t)
	mgr, err := source.Load(context.Background(), source.Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	co := &countingOpener{counts: map[string]int{}}
	gen, err := load(context.Background(), cfg, mgr, co.open, desc)
	if err != nil {
		t.Fatal(err)
	}
	if co.count(filepath.Join(cfg.ToolchainDir, "StdLibrary.fcc")) != 1 ||
		co.count(filepath.Join(cfg.ToolchainDir, "Math.fcc")) != 1 {
		t.Fatalf("library opened more than once: %+v", co.counts)
	}
	if co.count(filepath.Join(cfg.ToolchainDir, "BuiltinSymbol.json")) != 1 ||
		co.count(filepath.Join(cfg.ToolchainDir, "UGCMetaTypeMap.bytes")) != 1 {
		t.Fatalf("mirror/meta opened more than once: %+v", co.counts)
	}
	if len(gen.Libraries) != 2 || gen.Libraries[0].Path != "Math.fcc" {
		t.Fatalf("unexpected libraries: %+v", gen.Libraries)
	}
}

func TestGenerationPinnedBytesAfterDiskMutation(t *testing.T) {
	cfg, desc := hermeticSetup(t)
	mgr, err := source.Load(context.Background(), source.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	gen, err := load(context.Background(), cfg, mgr, openFile, desc)
	if err != nil {
		t.Fatal(err)
	}
	beforeMirror := string(gen.Mirror)
	beforeLib := string(gen.Libraries[0].Bytes)
	if err := os.WriteFile(filepath.Join(cfg.ToolchainDir, "BuiltinSymbol.json"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.ToolchainDir, "Math.fcc"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	if string(gen.Mirror) != beforeMirror || string(gen.Libraries[0].Bytes) != beforeLib {
		t.Fatal("Generation bytes changed after disk mutation")
	}
}

func TestLoadFailsOnCompilerPinDrift(t *testing.T) {
	cfg, desc := hermeticSetup(t)
	desc.Pins.Compiler = strings.Repeat("0", 64)
	mgr, err := source.Load(context.Background(), source.Options{Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := load(context.Background(), cfg, mgr, openFile, desc); err == nil {
		t.Fatal("compiler pin drift accepted")
	}
	if _, err := Load(context.Background(), cfg, nil); err == nil {
		t.Fatal("nil source manager accepted")
	}
}

func TestGenerationSemanticDigestStableAcrossNoOpEditorRegen(t *testing.T) {
	cfg, desc := hermeticSetup(t)
	editor := filepath.Join(cfg.CacheRoot, "editorGen")
	sym := filepath.Join(editor, "EditorGenSymbol.json")
	if err := os.MkdirAll(editor, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sym, []byte(`{"id":"EDITOR_GEN_RESOURCE_REGISTERATION_ID111"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loadGen := func() *Generation {
		mgr, err := source.Load(context.Background(), source.Options{EditorGenDir: editor, Workers: 1})
		if err != nil {
			t.Fatal(err)
		}
		g, err := load(context.Background(), cfg, mgr, openFile, desc)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g1 := loadGen()
	if err := os.WriteFile(sym, []byte(`{"id":"EDITOR_GEN_RESOURCE_REGISTERATION_ID999"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g2 := loadGen()
	if g1.SemanticDigest != g2.SemanticDigest {
		t.Fatal("no-op Studio registration ID regen busted SemanticDigest (cache miss regression)")
	}
	if g1.RawDigest == g2.RawDigest {
		t.Fatal("RawDigest must still record actual byte change for audit")
	}
	if err := os.WriteFile(sym, []byte(`{"id":"EDITOR_GEN_RESOURCE_REGISTERATION_ID999","type":"NewType"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	g3 := loadGen()
	if g2.SemanticDigest == g3.SemanticDigest {
		t.Fatal("semantic EditorGen change hidden from SemanticDigest (false positive equality)")
	}
}

func TestEditorGenComesFromManagerNotDisk(t *testing.T) {
	cfg, desc := hermeticSetup(t)
	editor := filepath.Join(cfg.CacheRoot, "editorGen")
	if err := os.MkdirAll(editor, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(editor, "EditorGenSymbol.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	mgr, err := source.Load(context.Background(), source.Options{EditorGenDir: editor, Workers: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(editor); err != nil {
		t.Fatal(err)
	}
	gen, err := load(context.Background(), cfg, mgr, openFile, desc)
	if err != nil {
		t.Fatalf("load re-read EditorGen from disk: %v", err)
	}
	if _, ok := gen.Sources.Get("EditorGenSymbol.json"); !ok {
		t.Fatal("EditorGen bytes missing from Generation")
	}
	if gen.SemanticDigest == (contract.Hash256{}) {
		t.Fatal("SemanticDigest not computed")
	}
}
