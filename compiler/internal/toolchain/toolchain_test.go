package toolchain_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/source"
	"craftland/compiler/internal/toolchain"
)

func fixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "toolchain-generation", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseMirrorFixture(t *testing.T) {
	m, err := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := m.TypeID("int"); !ok || id != 3 {
		t.Fatalf("TypeID(int) = %d,%v", id, ok)
	}
	if id, ok := m.TypeID("Player"); !ok || id != 500 {
		t.Fatalf("TypeID(Player) = %d,%v", id, ok)
	}
	// Per-file enum maps keep same-name enums apart...
	if got := m.EnumsByFile["StdLibrary.fcc"]["Mode"]; got != 10 {
		t.Fatalf("StdLibrary Mode = %d, want 10", got)
	}
	if got := m.EnumsByFile["Game.fcc"]["Mode"]; got != 20 {
		t.Fatalf("Game Mode = %d, want 20", got)
	}
	// ...while the global view reads ambiguous as present-0 and
	// drops the conflicting member values (V1 sentinel semantics).
	if id, ok := m.EnumsByName["Mode"]; !ok || id != 0 {
		t.Fatalf("EnumsByName[Mode] = %d,%v, want present 0 (ambiguous)", id, ok)
	}
	if _, ok := m.EnumItems["Mode"]; ok {
		t.Fatal("conflicting enum must not appear in global EnumItems")
	}
	if got := m.EnumItemsByFile["Game.fcc"]["Mode"]["On"]; got.IsString || got.Integer != 3 || !got.Has {
		t.Fatalf("per-file Mode.On = %+v, want typed integer 3", got)
	}
	if got := m.EnumItems["OnlyStd"]["A"]; got.IsString || got.Integer != 7 || !got.Has {
		t.Fatalf("OnlyStd.A = %+v, want typed integer 7", got)
	}
	if id, ok := m.UniqueAPI("Log"); !ok || id != 5 {
		t.Fatalf("UniqueAPI(Log) = %d,%v", id, ok)
	}
	if _, ok := m.UniqueAPI("Nope"); ok {
		t.Fatal("UniqueAPI(Nope) must not resolve")
	}
	player := m.ComponentsByFile["Game.fcc"]["Player"]
	if len(player.Props) != 2 || player.Props[0].Name != "Hp" || player.Props[0].ID != 501 {
		t.Fatalf("Player props = %+v", player.Props)
	}
	// Digest is deterministic across parses of the same bytes.
	m2, _ := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	if m.Digest() != m2.Digest() {
		t.Fatal("mirror digest must be deterministic")
	}
	if m.Digest().IsZero() {
		t.Fatal("mirror digest must be non-zero")
	}
}

func TestMirrorValidatePins(t *testing.T) {
	m, err := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ValidatePins(); err != nil {
		t.Fatalf("fixture mirror must validate: %v", err)
	}
	m.TypesByName["int"] = 999
	if err := m.ValidatePins(); err == nil || !strings.Contains(err.Error(), "int") {
		t.Fatalf("wrong int pin err = %v", err)
	}
	m2, _ := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	delete(m2.TypesByName, "int64")
	if err := m2.ValidatePins(); err == nil || !strings.Contains(err.Error(), "int64") {
		t.Fatalf("missing required int64 err = %v", err)
	}
}

func TestLoadMirrorPinned(t *testing.T) {
	data := fixtureBytes(t, "mirror.json")
	fsys := fstest.MapFS{"BuiltinSymbol.json": {Data: data}}
	digest := contract.SumSHA256(data)
	m, gotDigest, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", digest.String())
	if err != nil {
		t.Fatal(err)
	}
	if m == nil || gotDigest != digest {
		t.Fatal("pinned load digest mismatch")
	}
	if _, _, err := toolchain.LoadMirror(fsys, "BuiltinSymbol.json", strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong sha pin must fail")
	}
	// Unpinned load of a minimal mirror must NOT auto-validate
	// scalars (hermetic fixtures), pinned load must.
	minimal := []byte(`{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[{"ID":3,"Name":"int","Props":[]}]}}]}`)
	fsys2 := fstest.MapFS{"BuiltinSymbol.json": {Data: minimal}}
	if _, _, err := toolchain.LoadMirror(fsys2, "BuiltinSymbol.json", ""); err != nil {
		t.Fatalf("unpinned minimal load: %v", err)
	}
	pin := contract.SumSHA256(minimal).String()
	if _, _, err := toolchain.LoadMirror(fsys2, "BuiltinSymbol.json", pin); err == nil {
		t.Fatal("pinned load must fail-closed on missing required scalars")
	}
}

func TestParseMirrorErrors(t *testing.T) {
	dup := `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Components":[{"ID":1,"Name":"X","Props":[]},{"ID":2,"Name":"X","Props":[]}]}}]}`
	if _, err := toolchain.ParseMirror([]byte(dup)); err == nil {
		t.Fatal("duplicate component in one file must fail")
	}
	if _, err := toolchain.ParseMirror([]byte("{not json")); err == nil {
		t.Fatal("malformed JSON must fail")
	}
}

func TestLoadLibSources(t *testing.T) {
	fsys := fstest.MapFS{
		"libs/b.fcc":     {Data: []byte("b")},
		"libs/a.fcc":     {Data: []byte("a")},
		"libs/c.txt":     {Data: []byte("c")},
		"libs/sub/d.fcc": {Data: []byte("d")},
	}
	files, err := toolchain.LoadLibSources(fsys, "libs", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "libs/a.fcc" || files[1].ID != contract.FileID(2) {
		t.Fatalf("files = %+v", files)
	}
	pin := contract.SumSHA256([]byte("a")).String()
	if _, err := toolchain.LoadLibSources(fsys, "libs", map[string]string{"a.fcc": pin}); err != nil {
		t.Fatalf("correct pin: %v", err)
	}
	if _, err := toolchain.LoadLibSources(fsys, "libs", map[string]string{"a.fcc": strings.Repeat("0", 64)}); err == nil {
		t.Fatal("wrong lib pin must fail")
	}
}

func TestEditorSnapshotParse(t *testing.T) {
	e, err := toolchain.ParseEditorSnapshot(fixtureBytes(t, "editor.json"), toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	if string(e.Prefix) != "ABC" || e.UIDSeed != 12345 {
		t.Fatalf("prefix/seed = %q/%d", e.Prefix, e.UIDSeed)
	}
	if got := e.EffectiveSeed(dialect.IDFloor.Uint64()); got != dialect.IDFloor.Uint64() {
		t.Fatalf("EffectiveSeed(floor) = %d, want floor (seed below it)", got)
	}
	if got := e.EffectiveSeed(5); got != 12345 {
		t.Fatalf("EffectiveSeed(5) = %d, want UIDSeed", got)
	}
	if id, ok := e.ComponentID("Health"); !ok || id != 9001 {
		t.Fatalf("ComponentID = %d,%v", id, ok)
	}
	if id, ok := e.PropID("Health", "Hp"); !ok || id != 9002 {
		t.Fatalf("PropID = %d,%v", id, ok)
	}
	if id, ok := e.EnumID("Mode"); !ok || id != 9100 {
		t.Fatalf("EnumID = %d,%v", id, ok)
	}
	v, ok := e.EnumMemberValue("Mode", "Off")
	if !ok || !v.IsString || v.Str != "off" {
		t.Fatalf("EnumMemberValue(Off) = %+v,%v", v, ok)
	}
	if !e.Reserved[9002] || !e.Reserved[9200] || !e.Reserved[9300] {
		t.Fatal("property/event/api IDs must be reserved")
	}
	if !e.Reserved[9001] || !e.Reserved[9100] {
		t.Fatal("component/enum type IDs must be reserved (V1 addType invariant)")
	}
	if e.Reserved[-5] {
		t.Fatal("local (negative-ID) enum must not be reserved")
	}
	if id, ok := e.EventID("OnHit"); !ok || id != 9200 {
		t.Fatalf("EventID = %d,%v", id, ok)
	}
	if id, ok := e.GraphRegistrationID("Lib.fcc", "Main"); !ok || id != "graph-reg-1" {
		t.Fatalf("GraphRegistrationID = %q,%v", id, ok)
	}
	if id, ok := e.GraphFieldID("Lib.fcc", "Main", "score"); !ok || id != "field-reg-1" {
		t.Fatalf("GraphFieldID = %q,%v", id, ok)
	}
	if e.Digest().IsZero() {
		t.Fatal("editor snapshot digest must be non-zero")
	}
}

func TestEditorSnapshotRejects(t *testing.T) {
	cases := map[string]string{
		"seed above MaxStableID": `{"NameSpace":{"Name":"QUJD","UIDSeed":9007199254740992},"FileSpaces":[]}`,
		"missing seed":           `{"NameSpace":{"Name":"QUJD"},"FileSpaces":[]}`,
		"bad namespace prefix":   `{"NameSpace":{"Name":"!!not-base64!!","UIDSeed":1},"FileSpaces":[]}`,
		"conflicting type": `{"NameSpace":{"Name":"QUJD","UIDSeed":1},"FileSpaces":[
			{"Path":"A.fcc","Symbol":{"Components":[{"ID":1,"Name":"X","Props":[]}]}},
			{"Path":"B.fcc","Symbol":{"Components":[{"ID":2,"Name":"X","Props":[]}]}}]}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := toolchain.ParseEditorSnapshot([]byte(doc), toolchain.DefaultEditorContract()); err == nil {
				t.Fatal("must fail closed")
			}
		})
	}
}

// TestEditorSnapshotToleratesDuplicateEnumID: the stock editor
// allocates resource enum IDs randomly on every regeneration, so
// two distinct enum names can collide on one positive ID in a
// real snapshot. Stock fccompile tolerates the collision (it
// compiled such a snapshot with exit 0 while we failed closed);
// the loader must too: name->ID stays per-name, only the reverse
// ID->name map is lossy and last declaration wins.
func TestEditorSnapshotToleratesDuplicateEnumID(t *testing.T) {
	doc := []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
		{"Path":"Lib.fcc","Symbol":{"Enums":[
			{"ID":100258,"Name":"EResA","Items":[]},
			{"ID":100258,"Name":"EResB","Items":[]}
		]}}]}`)
	e, err := toolchain.ParseEditorSnapshot(doc, toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatalf("duplicate enum ID must load (stock tolerates): %v", err)
	}
	for _, name := range []string{"EResA", "EResB"} {
		id, ok := e.EnumID(name)
		if !ok || id != 100258 {
			t.Fatalf("EnumID(%s) = %d,%v, want 100258,true", name, id, ok)
		}
	}
	if got := e.EnumTypes[100258]; got != "EResB" {
		t.Fatalf("EnumTypes[100258] = %q, want last declaration EResB", got)
	}
}

func TestEditorFingerprintStableAcrossVolatileIDs(t *testing.T) {
	mk := func(registration, eresID string) []byte {
		return []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
			{"Path":"Lib.fcc","Symbol":{"Components":[
				{"ID":` + eresID + `,"Name":"EResThing","Props":[]},
				{"ID":42,"Name":"EDITOR_GEN_RESOURCE_REGISTERATION_ID` + registration + `","Props":[]}
			]}}]}`)
	}
	stable1, gen1, err := toolchain.EditorFingerprintParts(mk("11111", "100"))
	if err != nil {
		t.Fatal(err)
	}
	stable2, gen2, err := toolchain.EditorFingerprintParts(mk("99999", "200"))
	if err != nil {
		t.Fatal(err)
	}
	if stable1 != stable2 {
		t.Fatalf("stable fingerprint must ignore volatile registration IDs:\n%s\n%s", stable1, stable2)
	}
	if gen1 == gen2 {
		t.Fatal("generation token must differ when volatile IDs differ")
	}
	norm := toolchain.NormalizeSymbolBytes([]byte("x EDITOR_GEN_RESOURCE_REGISTERATION_ID12345 y"))
	if string(norm) != "x EDITOR_GEN_RESOURCE_REGISTERATION_IDX y" {
		t.Fatalf("NormalizeSymbolBytes = %q", norm)
	}
}

// p11IdentityDoc builds a minimal EditorGenSymbol document varying
// the three identity-relevant axes probed in Phase 11.4: the Res
// registration suffix (session-random in stock), a positive ERes
// enum ID (graph-map random domain, stabilized app.asar-side), and
// a plain enum item value (producer-carried semantics).
func p11IdentityDoc(registrationSuffix string, eresID int, modeValue string) []byte {
	return []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[
		{"Path":"Lib.fcc","Symbol":{
			"Components":[],"Events":[],"APIs":[],
			"Enums":[
				{"ID":` + itoa(eresID) + `,"Name":"EResPrefab","Items":[{"Name":"A","Value":"/1/x"}]},
				{"ID":9100,"Name":"Mode","Items":[{"Name":"Off","Value":"` + modeValue + `"}]}
			],
			"Graphs":[{"ID":"EDITOR_GEN_RESOURCE_REGISTERATION_ID` + registrationSuffix + `","Name":"Res","Props":[{"Name":"f1","ID":"EDITOR_GEN_RESOURCE_REGISTERATION_ID` + registrationSuffix + `"}]}]
		}}]}`)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b []byte
	for v > 0 {
		b = append([]byte{byte('0' + v%10)}, b...)
		v /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func TestEditorSnapshotSemanticDigestIgnoresRegistrationReroll(t *testing.T) {
	mk := func(doc []byte) *toolchain.EditorSnapshot {
		e, err := toolchain.ParseEditorSnapshot(doc, toolchain.DefaultEditorContract())
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	a := mk(p11IdentityDoc("abc123", 123, "off"))
	rerolled := mk(p11IdentityDoc("zz9900", 123, "off"))
	if a.Digest() == rerolled.Digest() {
		t.Fatal("strict Digest must differ when the registration suffix rerolls")
	}
	if a.SemanticDigest() != rerolled.SemanticDigest() {
		t.Fatal("SemanticDigest must ignore registration-suffix rerolls (compiler consumes no snapshot graph IDs)")
	}
	// Safety pins: producer-state changes stay strict. ERes IDs reach
	// wire IDs (sema joinEditorWireIDs), so they must bust identity;
	// enum item values are producer semantics and must bust identity.
	if b := mk(p11IdentityDoc("abc123", 456, "off")); a.SemanticDigest() == b.SemanticDigest() {
		t.Fatal("SemanticDigest must differ when an ERes enum ID changes")
	}
	if b := mk(p11IdentityDoc("abc123", 123, "on")); a.SemanticDigest() == b.SemanticDigest() {
		t.Fatal("SemanticDigest must differ when an enum item value changes")
	}
}

func TestResRegistrationSuffix(t *testing.T) {
	ed, err := toolchain.ParseEditorSnapshot(p11IdentityDoc("abc123", 123, "off"), toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	if got := ed.ResRegistrationSuffix(); got != "abc123" {
		t.Fatalf("ResRegistrationSuffix = %q, want abc123", got)
	}
	plain := []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[{"Path":"Lib.fcc","Symbol":{"Graphs":[{"ID":"plain-id","Name":"Res","Props":[]}]}}]}`)
	ed2, err := toolchain.ParseEditorSnapshot(plain, toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	if got := ed2.ResRegistrationSuffix(); got != "" {
		t.Fatalf("plain Res ID suffix = %q, want empty", got)
	}
	none := []byte(`{"NameSpace":{"Name":"QUJD","UIDSeed":7},"FileSpaces":[]}`)
	ed3, err := toolchain.ParseEditorSnapshot(none, toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	if got := ed3.ResRegistrationSuffix(); got != "" {
		t.Fatalf("missing Res suffix = %q, want empty", got)
	}
}

func TestEditorFingerprintDistinguishesEnumItemValues(t *testing.T) {
	s1, _, err := toolchain.EditorFingerprintParts(p11IdentityDoc("abc123", 123, "off"))
	if err != nil {
		t.Fatal(err)
	}
	s2, _, err := toolchain.EditorFingerprintParts(p11IdentityDoc("abc123", 123, "on"))
	if err != nil {
		t.Fatal(err)
	}
	if s1 == s2 {
		t.Fatal("stable fingerprint must distinguish a plain enum item value change")
	}
}

func TestGenerationSemanticDigestIgnoresResReroll(t *testing.T) {
	mirror, err := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	mk := func(doc []byte) *toolchain.Generation {
		ed, err := toolchain.ParseEditorSnapshot(doc, toolchain.DefaultEditorContract())
		if err != nil {
			t.Fatal(err)
		}
		return toolchain.NewGenerationFull("gen", mirror, nil, nil, "stable:x", ed)
	}
	g1 := mk(p11IdentityDoc("abc123", 123, "off"))
	g2 := mk(p11IdentityDoc("zz9900", 123, "off"))
	if g1.SemanticDigest != g2.SemanticDigest {
		t.Fatal("generation SemanticDigest must ignore Res registration rerolls")
	}
	if g1.RawDigest == g2.RawDigest {
		t.Fatal("RawDigest must cover the strict snapshot digest")
	}
}

func TestGenerationDigestSplit(t *testing.T) {
	mirror, err := toolchain.ParseMirror(fixtureBytes(t, "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	lib := source.File{ID: 1, Path: "Lib.fcc", Digest: contract.SumSHA256([]byte("lib-one"))}
	libRerolled := lib
	libRerolled.Digest = contract.SumSHA256([]byte("lib-one-rerolled"))
	g1 := toolchain.NewGenerationFull("gen", mirror, []source.File{lib}, []source.File{lib}, "stable:aaa", nil)
	g2 := toolchain.NewGenerationFull("gen", mirror, []source.File{lib}, []source.File{libRerolled}, "stable:aaa", nil)
	if g1.SemanticDigest != g2.SemanticDigest {
		t.Fatal("semantic digest must ignore editor-lib rerolls when stable fingerprint matches")
	}
	if g1.RawDigest == g2.RawDigest {
		t.Fatal("raw digest must cover editor lib bytes")
	}
	if g1.Digest != g1.SemanticDigest {
		t.Fatal("Digest must alias SemanticDigest")
	}
	g3 := toolchain.NewGenerationFull("gen", mirror, []source.File{lib}, nil, "stable:bbb", nil)
	if g3.SemanticDigest == g1.SemanticDigest {
		t.Fatal("different stable fingerprint must change semantic digest")
	}
	g4 := toolchain.NewGenerationFull("gen", mirror, []source.File{lib}, nil, "", nil)
	if g4.Digest.IsZero() || g4.RawDigest != g4.Digest {
		t.Fatal("descriptor-free generation digest must be populated")
	}
	if err := g4.ValidatePins(); err != nil {
		t.Fatalf("generation over fixture mirror must validate pins: %v", err)
	}
}

// TestMirrorRejectsUnnamedEntries pins fail-closed parsing for
// mirror entries without names (V1 loader semantics): an unnamed
// component/enum/API/event is a hard error, never a skipped row.
func TestMirrorRejectsUnnamedEntries(t *testing.T) {
	cases := map[string]string{
		"component": `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Components":[{"ID":1,"Props":[]}]}}]}`,
		"enum":      `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Enums":[{"ID":1,"Items":[]}]}}]}`,
		"api":       `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"APIs":[{"ID":1}]}}]}`,
		"event":     `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"Events":[{"ID":1}]}}]}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := toolchain.ParseMirror([]byte(doc)); err == nil {
				t.Fatal("unnamed entry must fail closed")
			}
		})
	}
}

// TestMirrorAmbiguousAPIDropped: the same API name declared twice
// in one file with different IDs is dropped from the per-file
// table (V1 loader semantics), while agreeing duplicates keep
// their ID.
func TestMirrorAmbiguousAPIDropped(t *testing.T) {
	doc := `{"FileSpaces":[{"Path":"A.fcc","Symbol":{"APIs":[{"ID":1,"Name":"Clash"},{"ID":2,"Name":"Clash"},{"ID":3,"Name":"Fine"},{"ID":3,"Name":"Fine"}]}}]}`
	m, err := toolchain.ParseMirror([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	apis := m.APIsByFile["A.fcc"]
	if _, present := apis["Clash"]; present {
		t.Fatal("ambiguous API must be dropped from the per-file table")
	}
	if apis["Fine"] != 3 {
		t.Fatalf("agreeing duplicate API = %d, want 3", apis["Fine"])
	}
}

// TestEditorSnapshotNegativeEnumItems: negative-ID (local) editor
// enums carry JSON values that stay lookup-able by member name.
func TestEditorSnapshotNegativeEnumItems(t *testing.T) {
	e, err := toolchain.ParseEditorSnapshot(fixtureBytes(t, "editor.json"), toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	v, ok := e.EnumMemberValue("Local", "A")
	if !ok || v.IsString || v.Integer != 3 {
		t.Fatalf("Local.A = %+v,%v, want integer 3", v, ok)
	}
}

// TestEditorSnapshotNegativeComponentIDs pins the Phase 8R Inc7
// ID decision: editor component/prop IDs are dialect.ID (signed),
// so a stock-style negative local ID decodes instead of failing
// the whole snapshot (the old bare uint64 fields did exactly that).
func TestEditorSnapshotNegativeComponentIDs(t *testing.T) {
	doc := `{"NameSpace":{"Name":"QUJD","UIDSeed":1},"FileSpaces":[
		{"Path":"A.fcc","Symbol":{"Components":[
			{"ID":-174009,"Name":"Local","Props":[{"ID":-174010,"Name":"Vigor"}]}]}}]}`
	e, err := toolchain.ParseEditorSnapshot([]byte(doc), toolchain.DefaultEditorContract())
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := e.ComponentID("Local"); !ok || id != -174009 {
		t.Fatalf("ComponentID = %d,%v, want -174009", id, ok)
	}
	if id, ok := e.PropID("Local", "Vigor"); !ok || id != -174010 {
		t.Fatalf("PropID = %d,%v, want -174010", id, ok)
	}
	if !e.Reserved[-174010] {
		t.Fatal("negative prop ID must be reserved")
	}
}

// TestEditorSnapshotRejectsBadPrefix: the namespace prefix must
// base64-decode to a non-empty multiple of 3 bytes (the editor's
// registration-ID block size); anything else fails closed.
func TestEditorSnapshotRejectsBadPrefix(t *testing.T) {
	cases := map[string]string{
		"two bytes":   `{"NameSpace":{"Name":"QUI=","UIDSeed":1},"FileSpaces":[]}`,
		"empty":       `{"NameSpace":{"Name":"","UIDSeed":1},"FileSpaces":[]}`,
		"not base64":  `{"NameSpace":{"Name":"!!nope!!","UIDSeed":1},"FileSpaces":[]}`,
		"missing uid": `{"NameSpace":{"Name":"QUJD"},"FileSpaces":[]}`,
	}
	for name, doc := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := toolchain.ParseEditorSnapshot([]byte(doc), toolchain.DefaultEditorContract()); err == nil {
				t.Fatal("must fail closed")
			}
		})
	}
}

// TestEditorFingerprintGolden pins the exact stable/generation
// hashes of the committed editor.json fixture. The stable half
// is a cache-identity input: changing the projection shape must
// update these goldens deliberately in the same commit, never
// pass silently (relative-stability tests alone cannot catch a
// shape change).
func TestEditorFingerprintGolden(t *testing.T) {
	stable, generation, err := toolchain.EditorFingerprintParts(fixtureBytes(t, "editor.json"))
	if err != nil {
		t.Fatal(err)
	}
	const (
		// Stable re-pinned 2026-12-30 (Phase 11.4): enum Items now
		// key on Value instead of the missing ID field, so plain
		// enum value changes enter the fingerprint. One-time L3
		// bust; correctness fix, not shape churn.
		wantStable     = "stable:618beaf06a2d5ab269e05e5727293cca272bea4d473fa1ac658b1c381431eade"
		wantGeneration = "generation:4f53cda18c2baa0c0354bb5f9a3ecbe5ed12ab4d8e11ba873c2f11161202b945"
	)
	if stable != wantStable {
		t.Fatalf("stable fingerprint drifted:\n got %s", stable)
	}
	if generation != wantGeneration {
		t.Fatalf("generation token drifted:\n got %s", generation)
	}
}

// TestRealStockMirror is the Phase 1 exit gate against the real
// OB56 release on this machine: parse the stock
// BuiltinSymbol.json and prove every dialect pin matches.
// Skipped when the release is not present (set
// CRAFTLAND_COMPILER_RELEASE to override the default location).
func TestRealStockMirror(t *testing.T) {
	dir := os.Getenv("CRAFTLAND_COMPILER_RELEASE")
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			t.Skipf("no user cache dir: %v", err)
		}
		dir = filepath.Join(cache, "Programs", "Craftland Studio", "resources", "LocalData", "Utilities", "UGCLanguage", "release")
	}
	data, err := os.ReadFile(filepath.Join(dir, "BuiltinSymbol.json"))
	if err != nil {
		t.Skipf("stock release not present at %s: %v", dir, err)
	}
	m, err := toolchain.ParseMirror(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.ValidatePins(); err != nil {
		t.Fatalf("stock mirror must satisfy dialect pins: %v", err)
	}
	if m.Digest().IsZero() {
		t.Fatal("stock mirror digest must be non-zero")
	}
	t.Logf("stock mirror: %d types, digest %s", len(m.TypesByName), m.Digest())
}
