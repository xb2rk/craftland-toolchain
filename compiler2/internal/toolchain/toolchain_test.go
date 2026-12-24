package toolchain

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"craftland/compiler2/internal/config"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/source"
)

// --- synthetic fixture builder -------------------------------------
// Builds a complete pinned toolchain + EditorGen on disk whose
// descriptor is derived from the embedded OB56 descriptor with hashes
// recomputed for the synthetic files. This mirrors how a future
// generation would be reviewed: descriptor data + matching files.

type fixtureOptions struct {
	intPinOverride  *uint64
	volatileGraphID string
	eresEnumID      int64
	seedToken       string // raw JSON token for UIDSeed
}

func defaultFixtureOptions() fixtureOptions {
	return fixtureOptions{
		volatileGraphID: "EDITOR_GEN_RESOURCE_REGISTERATION_IDmf00j1zx8",
		eresEnumID:      -328034,
		seedToken:       `"100741"`,
	}
}

type fixture struct {
	root         string
	toolchainDir string
	assetsDir    string
	egenDir      string
	exePath      string
	cfg          config.Config
	registry     *dialect.Registry
	hashes       dialect.ToolchainHashes
	dispatchID   uint64
}

func shaHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func librariesHashFor(files map[string][]byte) string {
	// Independent reimplementation of the documented canonical
	// encoding: version tag, count, then sorted (path, digest, size)
	// as length-prefixed fields. Written out here so the test pins
	// the format instead of calling the code under test.
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var sb strings.Builder
	write := func(s string) {
		sb.WriteString(strconv.Itoa(len(s)))
		sb.WriteByte(':')
		sb.WriteString(s)
		sb.WriteByte(0)
	}
	write("compiler2/toolchain-libraries/v1")
	// Count and sizes use the plain-decimal num encoding (no length
	// prefix), matching digestBuilder.num in the implementation.
	sb.WriteString(strconv.Itoa(len(paths)))
	sb.WriteByte(0)
	for _, p := range paths {
		write(p)
		write(shaHex(files[p]))
		sb.WriteString(strconv.FormatUint(uint64(len(files[p])), 10))
		sb.WriteByte(0)
	}
	return shaHex([]byte(sb.String()))
}

func newFixture(t testing.TB, opts fixtureOptions) *fixture {
	t.Helper()
	root := t.TempDir()
	toolchainDir := filepath.Join(root, "toolchain")
	assetsDir := filepath.Join(root, "project", "Assets")
	egenDir := filepath.Join(root, "project", "Temp", "editorGen")
	for _, d := range []string{toolchainDir, assetsDir, egenDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Descriptor base: embedded OB56.
	defReg, err := dialect.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	desc := defReg.All()[0]

	exeBytes := []byte("fake-stock-compiler-binary-for-tests")
	libFiles := map[string][]byte{
		"StdLibrary.fcc": []byte("define int : object\ndefine string : object\n"),
		"Math.fcc":       []byte("define float : object\n"),
	}
	metaBytes := []byte{1, 2, 3, 4}

	// Mirror JSON: every carrier pin as a component (so pin
	// validation passes), plus Entity with aliased props, APIs for
	// every reviewed role, one event, one enum with items.
	components := []any{}
	pinNames := make([]string, 0, len(desc.CarrierPins))
	for name := range desc.CarrierPins {
		pinNames = append(pinNames, name)
	}
	sort.Strings(pinNames)
	for _, name := range pinNames {
		id := desc.CarrierPins[name]
		if name == "int" && opts.intPinOverride != nil {
			id = *opts.intPinOverride
		}
		components = append(components, map[string]any{"ID": id, "Name": name, "Props": nil})
	}
	components = append(components, map[string]any{
		"ID": 10, "Name": "Entity",
		"Props": []any{
			map[string]any{"ID": -10000, "Name": "Enable_Deprecated"},
			map[string]any{"ID": -10001, "Name": "Tags"},
			map[string]any{"ID": -10001, "Name": "TagsList"},
		},
	})
	roleNames := make([]string, 0, len(desc.Profile.Roles))
	for name := range desc.Profile.Roles {
		roleNames = append(roleNames, name)
	}
	sort.Strings(roleNames)
	apis := []any{map[string]any{"ID": 1, "Name": "GetAllPlayers"}}
	var dispatchID uint64
	for i, name := range roleNames {
		id := uint64(2000 + i)
		if name == "DispatchEvent" {
			id = 1019
			dispatchID = id
		}
		apis = append(apis, map[string]any{"ID": id, "Name": name})
	}
	mirrorDoc := map[string]any{
		"FileSpaces": []any{
			map[string]any{
				"Path": "StdLibrary.fcc",
				"Symbol": map[string]any{
					"Components": components,
					"Enums": []any{map[string]any{
						"ID": 29, "Name": "VFXType",
						"Items": []any{
							map[string]any{"Name": "Sphere", "Value": "UGC_T_34_LY_WS_VFX1"},
							map[string]any{"Name": "Boom", "Value": "UGC_T_34_LY_WS_VFX4"},
						},
					}},
					"APIs":   apis,
					"Events": []any{map[string]any{"ID": 1, "Name": "OnGameStart"}},
				},
			},
			map[string]any{
				"Path": "Math.fcc",
				"Symbol": map[string]any{
					"Components": []any{},
					"Enums":      []any{},
					"APIs":       []any{map[string]any{"ID": 3000, "Name": "Abs"}},
					"Events":     []any{},
				},
			},
		},
	}
	mirrorBytes, err := json.Marshal(mirrorDoc)
	if err != nil {
		t.Fatal(err)
	}

	hashes := dialect.ToolchainHashes{
		Compiler:    shaHex(exeBytes),
		Libraries:   librariesHashFor(libFiles),
		Mirror:      shaHex(mirrorBytes),
		MetaTypeMap: shaHex(metaBytes),
	}
	desc.Profile.Toolchain = hashes
	registry, err := dialect.NewRegistry([]dialect.Descriptor{desc})
	if err != nil {
		t.Fatal(err)
	}

	// Write toolchain files.
	exePath := filepath.Join(toolchainDir, "fccompile_test.bin")
	write := func(dir, name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(toolchainDir, "fccompile_test.bin", exeBytes)
	write(toolchainDir, "BuiltinSymbol.json", mirrorBytes)
	write(toolchainDir, "UGCMetaTypeMap.bytes", metaBytes)
	for name, data := range libFiles {
		write(toolchainDir, name, data)
	}

	// Project assets.
	write(assetsDir, "Main.fcg", []byte("graph Main {}\n"))
	write(assetsDir, "Lib.fcc", []byte("component C {}\n"))

	// EditorGen symbol + libraries.
	prefix := base64.StdEncoding.EncodeToString([]byte{0xDE, 0xAD, 0xBE})
	editorDoc := map[string]any{
		"NameSpace": map[string]any{
			"Name":    prefix,
			"ID":      "0",
			"UIDSeed": json.RawMessage(opts.seedToken),
		},
		"FileSpaces": []any{
			map[string]any{
				"Path": "EditorGenLib.fcc",
				"Symbol": map[string]any{
					"Components": []any{map[string]any{
						"ID": 100001, "Name": "Widget",
						"Props": []any{map[string]any{"ID": 100002, "Name": "Order"}},
					}},
					"Events": []any{map[string]any{"ID": 100284, "Name": "OnReady"}},
					"Enums": []any{
						map[string]any{"ID": 100630, "Name": "Mode", "Items": []any{
							map[string]any{"Name": "Fast", "Value": 1},
							map[string]any{"Name": "Slow", "Value": "slow"},
						}},
						map[string]any{"ID": opts.eresEnumID, "Name": "EResPrefab", "Items": []any{
							map[string]any{"Name": "Rod", "Value": "/1/abc"},
						}},
					},
					"Graphs": []any{
						map[string]any{
							"ID": "kIllGqiX.graph1", "Name": "ClientTest",
							"Props": []any{map[string]any{"ID": "EDITOR_GEN_Resourceui", "Name": "UI"}},
							"Funcs": []any{map[string]any{"ID": "Tick", "Name": "Tick"}},
						},
						map[string]any{
							"ID": opts.volatileGraphID, "Name": "Res",
							"Props": []any{map[string]any{"ID": "EDITOR_GEN_Resourceui", "Name": "UI"}},
							"Funcs": []any{},
						},
					},
					"Tuples": []any{map[string]any{"ID": 100011, "Name": "Coin_Value"}},
				},
			},
			map[string]any{
				"Path": "extra.fcc",
				"Symbol": map[string]any{
					"Components": []any{map[string]any{
						"ID": 100010, "Name": "Gadget",
						"Props": []any{map[string]any{"ID": 100020, "Name": "Size"}},
					}},
				},
			},
		},
	}
	symbolBytes, err := json.Marshal(editorDoc)
	if err != nil {
		t.Fatal(err)
	}
	write(egenDir, "EditorGenSymbol.json", symbolBytes)
	write(egenDir, "EditorGenLib.fcc", []byte("component Widget { Order int }\n"))
	write(egenDir, "extra.fcc", []byte("component Gadget { Size int }\n"))

	cfg := config.Config{
		ProjectRoot:  filepath.Join(root, "project"),
		AssetsDir:    assetsDir,
		EditorGenDir: egenDir,
		CompilerPath: exePath,
		ToolchainDir: toolchainDir,
		Workers:      4,
	}
	return &fixture{
		root:         root,
		toolchainDir: toolchainDir,
		assetsDir:    assetsDir,
		egenDir:      egenDir,
		exePath:      exePath,
		cfg:          cfg,
		registry:     registry,
		hashes:       hashes,
		dispatchID:   dispatchID,
	}
}

func (f *fixture) manager(t testing.TB) *source.Manager {
	t.Helper()
	mgr, err := source.Load(context.Background(), f.assetsDir, f.egenDir)
	if err != nil {
		t.Fatal(err)
	}
	return mgr
}

func (f *fixture) options(mgr *source.Manager) Options {
	return Options{Cfg: f.cfg, Sources: mgr, Registry: f.registry, Workers: 4}
}

// --- tests ----------------------------------------------------------

func TestLoadSyntheticGeneration(t *testing.T) {
	f := newFixture(t, defaultFixtureOptions())
	gen, err := Load(context.Background(), f.options(f.manager(t)))
	if err != nil {
		t.Fatal(err)
	}
	if gen.Hashes != f.hashes {
		t.Fatalf("hashes = %+v want %+v", gen.Hashes, f.hashes)
	}
	if gen.Descriptor.ID != "ob56-1.14.0" {
		t.Fatalf("descriptor = %q", gen.Descriptor.ID)
	}
	if gen.Descriptor.Opcodes["InvokeGraphFunc"] != 1012 || gen.Descriptor.Opcodes["GlobalEntity"] != 10002 || gen.Descriptor.Opcodes["Compare"] != 1060 {
		t.Fatalf("opcode table wrong: %+v", gen.Descriptor.Opcodes)
	}
	if id, ok := gen.Mirror.TypeID("int"); !ok || id != 3 {
		t.Fatalf("mirror int = %d,%v", id, ok)
	}
	if owners := gen.Mirror.PropOwners(-10001); len(owners) != 2 {
		t.Fatalf("aliased prop owners = %v, want Entity.Tags + Entity.TagsList", owners)
	}
	lib, ok := gen.Library("StdLibrary.fcc")
	if !ok || string(lib.Bytes) == "" {
		t.Fatalf("library StdLibrary.fcc missing: %v", lib)
	}
	if gen.Seed != 100741 || gen.EffectiveSeed != 100741 {
		t.Fatalf("seed = %d effective %d", gen.Seed, gen.EffectiveSeed)
	}
	prop, ok := gen.Editor.FindProp("EditorGenLib.fcc", "Widget", "Order")
	if !ok || prop.ID != 100002 {
		t.Fatalf("FindProp exact = %+v,%v", prop, ok)
	}
	if _, ok := gen.Editor.FindProp("extra.fcc", "Widget", "Order"); ok {
		t.Fatal("FindProp with wrong library must miss")
	}
	if _, ok := gen.Editor.FindProp("", "Widget", "Order"); !ok {
		t.Fatal("FindProp any-library must hit")
	}
	if role, ok := gen.RolesByAPIID[f.dispatchID]; !ok || role.Space != "event" {
		t.Fatalf("DispatchEvent role by ID = %+v,%v (id %d)", role, ok, f.dispatchID)
	}
	if gen.Editor.SemanticDigest == "" {
		t.Fatal("semantic digest empty")
	}
	inputs := gen.PreparedInputs(f.cfg, f.manager(t))
	id := inputs.Identity()
	if err := id.Verify(); err != nil {
		t.Fatal(err)
	}
	if inputs.DialectID != "ob56-1.14.0" || inputs.Compiler != f.hashes.Compiler || inputs.EditorSemanticDigest != gen.Editor.SemanticDigest {
		t.Fatalf("prepared inputs mismatch: %+v", inputs)
	}
	if len(inputs.Sources) != 2 {
		t.Fatalf("sources = %d want 2", len(inputs.Sources))
	}
}

type countingOpener struct {
	mu     sync.Mutex
	counts map[string]int
	paths  []string
}

func (c *countingOpener) open(path string) (io.ReadCloser, error) {
	c.mu.Lock()
	if c.counts == nil {
		c.counts = map[string]int{}
	}
	clean := filepath.Clean(path)
	c.counts[clean]++
	c.paths = append(c.paths, clean)
	c.mu.Unlock()
	return os.Open(path)
}

func (c *countingOpener) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[filepath.Clean(path)]
}

// TestLoadReadsEachToolchainFileOnce proves the single-read invariant
// with a counting opener, and that EditorGen files are never opened
// by toolchain at all (they arrive through the Manager).
func TestLoadReadsEachToolchainFileOnce(t *testing.T) {
	f := newFixture(t, defaultFixtureOptions())
	counter := &countingOpener{}
	if _, err := load(context.Background(), f.options(f.manager(t)), counter.open); err != nil {
		t.Fatal(err)
	}
	wantOnce := []string{
		f.exePath,
		filepath.Join(f.toolchainDir, "StdLibrary.fcc"),
		filepath.Join(f.toolchainDir, "Math.fcc"),
		filepath.Join(f.toolchainDir, "BuiltinSymbol.json"),
		filepath.Join(f.toolchainDir, "UGCMetaTypeMap.bytes"),
	}
	for _, p := range wantOnce {
		if got := counter.count(p); got != 1 {
			t.Errorf("opens(%s) = %d, want exactly 1", filepath.Base(p), got)
		}
	}
	for _, opened := range counter.paths {
		if strings.HasPrefix(opened, filepath.Clean(f.egenDir)) {
			t.Errorf("toolchain opened EditorGen file %s; must consume Manager bytes only", opened)
		}
	}
}

func TestLoadRejectsPinDrift(t *testing.T) {
	bad := uint64(999)
	f := newFixture(t, fixtureOptions{
		volatileGraphID: defaultFixtureOptions().volatileGraphID,
		eresEnumID:      defaultFixtureOptions().eresEnumID,
		seedToken:       `"100741"`,
		intPinOverride:  &bad,
	})
	_, err := Load(context.Background(), f.options(f.manager(t)))
	if err == nil || !strings.Contains(err.Error(), "carrier pin") {
		t.Fatalf("pin drift must fail closed, got: %v", err)
	}
}

func TestLoadRejectsUnreviewedToolchain(t *testing.T) {
	f := newFixture(t, defaultFixtureOptions())
	opts := f.options(f.manager(t))
	opts.Registry = nil // embedded OB56 only; synthetic hashes are unreviewed there
	_, err := Load(context.Background(), opts)
	if err == nil || !strings.Contains(err.Error(), "unreviewed") {
		t.Fatalf("unreviewed toolchain must fail closed, got: %v", err)
	}
}

// TestLoadUsesManagerEditorBytesNotDisk: after the Manager loaded,
// corrupting EditorGen on disk must not affect the harvest —proof
// that no re-read happens downstream (the v1 verify-reload disease).
func TestLoadUsesManagerEditorBytesNotDisk(t *testing.T) {
	f := newFixture(t, defaultFixtureOptions())
	mgr := f.manager(t)
	if err := os.WriteFile(filepath.Join(f.egenDir, "EditorGenSymbol.json"), []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	gen, err := Load(context.Background(), f.options(mgr))
	if err != nil {
		t.Fatalf("load must use Manager bytes, got: %v", err)
	}
	if gen.Seed != 100741 {
		t.Fatalf("seed = %d, want Manager's 100741", gen.Seed)
	}
}

// TestSemanticDigestIgnoresVolatileRegistrationIDs: two EditorGen
// snapshots differing only in volatile IDs (Res graph registration,
// ERes enum ID) must produce the same semantic digest, while their
// raw symbol bytes differ.
func TestSemanticDigestIgnoresVolatileRegistrationIDs(t *testing.T) {
	fa := newFixture(t, defaultFixtureOptions())
	optsB := defaultFixtureOptions()
	optsB.volatileGraphID = "EDITOR_GEN_RESOURCE_REGISTERATION_IDzzzz999"
	optsB.eresEnumID = -777
	fb := newFixture(t, optsB)

	ma, mb := fa.manager(t), fb.manager(t)
	sa, _ := ma.GetEditorGen("EditorGenSymbol.json")
	sb, _ := mb.GetEditorGen("EditorGenSymbol.json")
	if sa.Digest == sb.Digest {
		t.Fatal("fixture raw symbol digests must differ for this test to mean anything")
	}
	ga, err := Load(context.Background(), fa.options(ma))
	if err != nil {
		t.Fatal(err)
	}
	gb, err := Load(context.Background(), fb.options(mb))
	if err != nil {
		t.Fatal(err)
	}
	if ga.Editor.SemanticDigest != gb.Editor.SemanticDigest {
		t.Fatalf("semantic digest must ignore volatile IDs:\n%s\n%s", ga.Editor.SemanticDigest, gb.Editor.SemanticDigest)
	}
	// And a semantic change (seed) must change it.
	optsC := defaultFixtureOptions()
	optsC.seedToken = `"100742"`
	fc := newFixture(t, optsC)
	gc, err := Load(context.Background(), fc.options(fc.manager(t)))
	if err != nil {
		t.Fatal(err)
	}
	if gc.Editor.SemanticDigest == ga.Editor.SemanticDigest {
		t.Fatal("seed change must change semantic digest")
	}
}

func TestLoadRequiresManager(t *testing.T) {
	f := newFixture(t, defaultFixtureOptions())
	opts := f.options(nil)
	if _, err := Load(context.Background(), opts); err == nil {
		t.Fatal("nil source manager must fail (EditorGen needs single-read bytes)")
	}
}
