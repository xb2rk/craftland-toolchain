package toolchain

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/source"
)

// EditorContract is the emitter contract paired with an editor
// snapshot. The pairing layer installs the values.
type EditorContract struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

// DefaultEditorContract is the pinned OB56 emitter contract.
func DefaultEditorContract() EditorContract {
	return EditorContract{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}
}

// EditorEnumValue is one decoded editor enum member: exactly one
// of Str/Integer is meaningful per IsString. Has reports whether
// the JSON value carried a usable literal (string or integer);
// missing/null/unsupported shapes decode with Has=false and the
// containing item is dropped by the caller.
type EditorEnumValue struct {
	Name     string
	Str      string
	Integer  int64
	IsString bool
	Has      bool
}

// UnmarshalJSON decodes one enum literal at the JSON edge
// : a JSON string becomes Str, a JSON integer
// becomes Integer, anything else (null, float, bool, composite)
// leaves Has=false.
func (v *EditorEnumValue) UnmarshalJSON(data []byte) error {
	*v = EditorEnumValue{}
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			return nil
		}
		v.Str, v.IsString, v.Has = str, true, true
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil
	}
	v.Integer, v.Has = n, true
	return nil
}

// EditorProperty is one editor component property registration.
type EditorProperty struct {
	OwnerID   dialect.ID
	ID        dialect.ID
	Component string
	Name      string
	Library   string
}

// EditorEvent is one editor event registration.
type EditorEvent struct {
	ID      dialect.ID
	Library string
}

// EditorGraph is one editor static-graph registration: the
// graph's external registration ID plus per-field registration
// IDs.
type EditorGraph struct {
	ID       string
	Library  string
	FieldIDs map[string]string // field name -> registration ID
}

// EditorSnapshot is the parsed EditorGenSymbol.json: the
// single-read editor tier (prefix, seed, reserved IDs, and the
// typed registration tables). Declaration pairing/typing stays
// with sema, which owns the parsed header sources.
//
// BlobID (base64(prefix || displayPath)) is computed by
// internal/assembly (canonical-path-id owner); this snapshot
// only loads the Prefix it needs.
type EditorSnapshot struct {
	Prefix   []byte
	UIDSeed  uint64
	Contract EditorContract

	Reserved map[dialect.ID]bool
	// Types maps a component/enum name to its editor type ID
	// (positive IDs only); conflicts fail the parse.
	Types      map[string]dialect.ID
	EnumTypes  map[dialect.ID]string // positive enum ID -> name
	EnumIDs    map[string]dialect.ID // positive enum name -> ID
	Components map[string]dialect.ID // component name -> ID
	// ComponentsByFile keeps the per-file grouping sema registers
	// TierEditor symbols from.
	ComponentsByFile map[string]map[string]dialect.ID
	Props            map[dialect.ID]EditorProperty
	PropsByComponent map[string]map[string]dialect.ID // component -> member -> prop ID
	// Enums holds JSON-carried values of negative-ID (local) enums,
	// keyed by SymbolSite(file, name).
	Enums map[string]map[string]EditorEnumValue
	// Events keyed by SymbolSite(file, name).
	Events map[string]EditorEvent
	// Graphs keyed by SymbolSite(library, graph name).
	Graphs map[string]EditorGraph
}

func symbolSite(file, name string) string { return file + "\x00" + name }

// ResRegistrationSuffix returns the rerolled suffix of the Res
// graph's registration ID (the part after the
// EDITOR_GEN_RESOURCE_REGISTERATION_ID prefix), or "" when the
// snapshot carries no Res graph or its ID is not
// registration-shaped. The suffix rerandomizes per editor module
// load and IS embedded in compiled output (lower stamps editor
// graph IDs into IR payloads), so the session L3 key carries it
// to bust cross-session bundles; see session cache.go.
func (e *EditorSnapshot) ResRegistrationSuffix() string {
	if e == nil {
		return ""
	}
	for site, g := range e.Graphs {
		_, name, _ := strings.Cut(site, "\x00")
		if name == "Res" && strings.HasPrefix(g.ID, registrationIDPrefix) {
			return strings.TrimPrefix(g.ID, registrationIDPrefix)
		}
	}
	return ""
}

// GraphRegistrationID returns the registration ID of an editor
// graph declared in library (stock operand for editor-graph
// addresses), if the snapshot carries it.
func (e *EditorSnapshot) GraphRegistrationID(library, graph string) (string, bool) {
	if e == nil {
		return "", false
	}
	g, ok := e.Graphs[symbolSite(library, graph)]
	if !ok || g.ID == "" {
		return "", false
	}
	return g.ID, true
}

// GraphFieldID returns the registration ID of a field of an
// editor graph (stock field operand for editor graph fields).
func (e *EditorSnapshot) GraphFieldID(library, graph, field string) (string, bool) {
	if e == nil {
		return "", false
	}
	g, ok := e.Graphs[symbolSite(library, graph)]
	if !ok {
		return "", false
	}
	id, ok := g.FieldIDs[field]
	return id, ok && id != ""
}

// ComponentID returns the editor ID for a component name.
func (e *EditorSnapshot) ComponentID(name string) (dialect.ID, bool) {
	if e == nil {
		return 0, false
	}
	id, ok := e.Components[name]
	return id, ok
}

// EnumID returns the editor ID for a positive-ID enum name.
func (e *EditorSnapshot) EnumID(name string) (dialect.ID, bool) {
	if e == nil {
		return 0, false
	}
	id, ok := e.EnumIDs[name]
	return id, ok
}

// PropID returns the editor property ID for (component, member).
func (e *EditorSnapshot) PropID(component, member string) (dialect.ID, bool) {
	if e == nil {
		return 0, false
	}
	m, ok := e.PropsByComponent[component]
	if !ok {
		return 0, false
	}
	id, ok := m[member]
	return id, ok
}

// EnumMemberValue returns the JSON-carried value of an editor
// enum member. The value must agree across every declaring site.
func (e *EditorSnapshot) EnumMemberValue(enum, member string) (EditorEnumValue, bool) {
	if e == nil {
		return EditorEnumValue{}, false
	}
	var found *EditorEnumValue
	for _, site := range contract.SortedKeys(e.Enums) {
		_, name, _ := strings.Cut(site, "\x00")
		if name != enum {
			continue
		}
		v, ok := e.Enums[site][member]
		if !ok {
			continue
		}
		if found != nil && *found != v {
			return EditorEnumValue{}, false
		}
		vv := v
		found = &vv
	}
	if found == nil {
		return EditorEnumValue{}, false
	}
	return *found, true
}

// EventID returns the editor event ID for a bare event name. The
// ID must be unique across declaring files.
func (e *EditorSnapshot) EventID(name string) (dialect.ID, bool) {
	if e == nil {
		return 0, false
	}
	found := map[dialect.ID]bool{}
	for site, ev := range e.Events {
		_, n, _ := strings.Cut(site, "\x00")
		if n == name && ev.ID != 0 {
			found[ev.ID] = true
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

// EffectiveSeed is max(UIDSeed, floor) — the allocator seed.
func (e *EditorSnapshot) EffectiveSeed(floor uint64) uint64 {
	if e == nil {
		return floor
	}
	if e.UIDSeed > floor {
		return e.UIDSeed
	}
	return floor
}

// Digest is a deterministic digest of the snapshot tables.
func (e *EditorSnapshot) Digest() contract.Digest { return e.digest(false) }

// SemanticDigest is the identity digest: identical to Digest
// except graph registration IDs are normalized to the bare
// registration prefix. The compiler consumes no snapshot graph
// IDs (GraphRegistrationID has no production caller), and the
// Res registration suffix rerandomizes per editor module load
// in stock, so including it would bust semantic identity once
// per editor session for zero output change. Everything else stays strict:
// ERes enum IDs reach wire IDs via sema's editor join, and
// producer-carried collections/values (EResPrefab item sets,
// UI enum values) are real semantics whose changes must bust.
func (e *EditorSnapshot) SemanticDigest() contract.Digest { return e.digest(true) }

func (e *EditorSnapshot) digest(canonical bool) contract.Digest {
	if e == nil {
		return contract.Digest{}
	}
	var parts [][]byte
	parts = append(parts, []byte("prefix"), e.Prefix, []byte("seed"), contract.IDBytes(int64(e.UIDSeed)))
	reserved := make([]dialect.ID, 0, len(e.Reserved))
	for id := range e.Reserved {
		reserved = append(reserved, id)
	}
	slices.Sort(reserved)
	for _, id := range reserved {
		parts = append(parts, []byte("reserved"), contract.IDBytes(int64(id)))
	}
	for _, name := range contract.SortedKeys(e.Types) {
		parts = append(parts, []byte("type"), []byte(name), contract.IDBytes(int64(e.Types[name])))
	}
	for _, file := range contract.SortedKeys(e.ComponentsByFile) {
		for _, name := range contract.SortedKeys(e.ComponentsByFile[file]) {
			parts = append(parts, []byte("component"), []byte(file), []byte(name), contract.IDBytes(int64(e.ComponentsByFile[file][name])))
		}
	}
	propIDs := make([]dialect.ID, 0, len(e.Props))
	for id := range e.Props {
		propIDs = append(propIDs, id)
	}
	slices.Sort(propIDs)
	for _, id := range propIDs {
		p := e.Props[id]
		parts = append(parts, []byte("prop"), contract.IDBytes(int64(id)), []byte(p.Library), []byte(p.Component), []byte(p.Name), contract.IDBytes(int64(p.OwnerID)))
	}
	for _, site := range contract.SortedKeys(e.Enums) {
		for _, member := range contract.SortedKeys(e.Enums[site]) {
			v := e.Enums[site][member]
			parts = append(parts, []byte("enumval"), []byte(site), []byte(member))
			if v.IsString {
				parts = append(parts, []byte("s"), []byte(v.Str))
			} else {
				parts = append(parts, []byte("i"), contract.IDBytes(v.Integer))
			}
		}
	}
	for _, site := range contract.SortedKeys(e.Events) {
		parts = append(parts, []byte("event"), []byte(site), contract.IDBytes(int64(e.Events[site].ID)))
	}
	for _, site := range contract.SortedKeys(e.Graphs) {
		g := e.Graphs[site]
		gid := g.ID
		if canonical {
			gid = string(NormalizeSymbolBytes([]byte(gid)))
		}
		parts = append(parts, []byte("graph"), []byte(site), []byte(gid))
		for _, field := range contract.SortedKeys(g.FieldIDs) {
			fid := g.FieldIDs[field]
			if canonical {
				fid = string(NormalizeSymbolBytes([]byte(fid)))
			}
			parts = append(parts, []byte("graphfield"), []byte(field), []byte(fid))
		}
	}
	return contract.SumParts(parts...)
}

// Editor snapshot JSON doc types (decode edge). Named so each
// file space's table building is its own method; field
// names/tags are the wire contract.
type editorPropDoc struct {
	ID   dialect.ID
	Name string
}

type editorComponentDoc struct {
	ID    dialect.ID
	Name  string
	Props []editorPropDoc
}

type editorEnumDoc struct {
	ID    dialect.ID
	Name  string
	Items []struct {
		Name  string
		Value *EditorEnumValue
	}
}

type editorNamedDoc struct {
	ID   dialect.ID
	Name string
}

type editorGraphPropDoc struct {
	Name string
	ID   json.RawMessage
}

type editorGraphDoc struct {
	Name  string
	ID    json.RawMessage
	Props []editorGraphPropDoc
}

type editorSpaceDoc struct {
	Path   string
	Symbol struct {
		Components []editorComponentDoc
		Enums      []editorEnumDoc
		Events     []editorNamedDoc
		APIs       []editorNamedDoc
		Graphs     []editorGraphDoc
	}
}

type editorSnapshotDoc struct {
	NameSpace struct {
		Name    string
		UIDSeed *uint64
	}
	FileSpaces []editorSpaceDoc
}

// ErrEditorSnapshotInvalid marks snapshot bytes stock
// rejects as Error_InvalidSymbolFile: JSON syntax failures
// and namespace validation failures (REA probes 2027-01-02:
// truncated/not-JSON/array/{} documents all present that
// code). Schema type drift on otherwise-valid JSON shapes
// panics in stock instead, so it stays unmarked here.
var ErrEditorSnapshotInvalid = errors.New("toolchain: invalid editor snapshot")

// SymbolDuplicateError reports two entries with the same
// kind+name inside one FileSpace (stock
// Error_SymbolIdentifierDuplicate at assembly load, REA
// probe 2027-01-02). The presentation layer formats the
// stock-shaped message with the on-disk path.
type SymbolDuplicateError struct {
	KindSingular string // "component" | "enum" | "event" | "api" | "graph"
	FieldPlural  string // "Components" | "Enums" | "Events" | "APIs" | "Graphs"
	Name         string
	IDText       string
	Index        int // index of the later (colliding) entry
	PrevIndex    int // index of the first entry
}

func (e *SymbolDuplicateError) Error() string {
	return fmt.Sprintf("toolchain: duplicate editor symbol %s %s", e.KindSingular, e.Name)
}

// ParseEditorSnapshot parses EditorGenSymbol.json bytes into the
// typed snapshot tables. Declaration pairing and prop typing stay
// with sema. The UIDSeed must be present and within
// dialect.MaxStableID — an editor seed above the JS-safe ceiling
// would poison every derived ID, so it fails closed here.
func ParseEditorSnapshot(data []byte, ctr EditorContract) (*EditorSnapshot, error) {
	var doc editorSnapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		// Nested field type drift (e.g. Components as a
		// string) panics in stock's loader instead of
		// presenting InvalidSymbolFile (REA probe
		// 2027-01-02); keep those errors unmarked. A
		// top-level type mismatch ([]) still presents as
		// InvalidSymbolFile in stock.
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return nil, fmt.Errorf("toolchain: parse editor snapshot: %w", err)
		}
		return nil, fmt.Errorf("%w: parse editor snapshot: %v", ErrEditorSnapshotInvalid, err)
	}
	prefix, seed, err := validateEditorNamespace(doc)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEditorSnapshotInvalid, err)
	}
	if err := checkSymbolDuplicates(doc); err != nil {
		return nil, err
	}
	e := &EditorSnapshot{
		Prefix:           prefix,
		UIDSeed:          seed,
		Contract:         ctr,
		Reserved:         map[dialect.ID]bool{},
		Types:            map[string]dialect.ID{},
		EnumTypes:        map[dialect.ID]string{},
		EnumIDs:          map[string]dialect.ID{},
		Components:       map[string]dialect.ID{},
		ComponentsByFile: map[string]map[string]dialect.ID{},
		Props:            map[dialect.ID]EditorProperty{},
		PropsByComponent: map[string]map[string]dialect.ID{},
		Enums:            map[string]map[string]EditorEnumValue{},
		Events:           map[string]EditorEvent{},
		Graphs:           map[string]EditorGraph{},
	}
	seenFiles := map[string]bool{}
	for _, f := range doc.FileSpaces {
		if !filepath.IsLocal(f.Path) || filepath.Base(f.Path) != f.Path || path.Ext(f.Path) != ".fcc" || seenFiles[f.Path] {
			return nil, fmt.Errorf("toolchain: invalid EditorGen library identity %q", f.Path)
		}
		seenFiles[f.Path] = true
		if err := e.addSpace(f); err != nil {
			return nil, err
		}
	}
	return e, nil
}

// checkSymbolDuplicates rejects a repeated (kind, name)
// entry within one FileSpace — stock's assembly load fails
// the whole compile with Error_SymbolIdentifierDuplicate
// (REA probe 2027-01-02: duplicated component/enum/graph
// entries in a valid-shaped document). Detection is by
// name; duplicate positive IDs across distinct enum names
// remain tolerated (see addSpace).
func checkSymbolDuplicates(doc editorSnapshotDoc) error {
	for _, f := range doc.FileSpaces {
		seen := map[string]int{}
		check := func(kindSingular, fieldPlural, name, idText string, idx int) error {
			if name == "" {
				return nil
			}
			key := fieldPlural + "\x00" + name
			if prev, dup := seen[key]; dup {
				return &SymbolDuplicateError{
					KindSingular: kindSingular, FieldPlural: fieldPlural,
					Name: name, IDText: idText, Index: idx, PrevIndex: prev,
				}
			}
			seen[key] = idx
			return nil
		}
		for i, c := range f.Symbol.Components {
			if err := check("component", "Components", c.Name, strconv.FormatInt(int64(c.ID), 10), i); err != nil {
				return err
			}
		}
		for i, n := range f.Symbol.Enums {
			if err := check("enum", "Enums", n.Name, strconv.FormatInt(int64(n.ID), 10), i); err != nil {
				return err
			}
		}
		for i, n := range f.Symbol.Events {
			if err := check("event", "Events", n.Name, strconv.FormatInt(int64(n.ID), 10), i); err != nil {
				return err
			}
		}
		for i, n := range f.Symbol.APIs {
			if err := check("api", "APIs", n.Name, strconv.FormatInt(int64(n.ID), 10), i); err != nil {
				return err
			}
		}
		for i, g := range f.Symbol.Graphs {
			var idText string
			var idStr string
			if json.Unmarshal(g.ID, &idStr) == nil {
				idText = idStr
			} else {
				idText = string(g.ID)
			}
			if err := check("graph", "Graphs", g.Name, idText, i); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateEditorNamespace decodes the base64 namespace prefix
// and bounds-checks UIDSeed (fail-closed: a seed above the
// JS-safe ceiling would poison every derived ID).
func validateEditorNamespace(doc editorSnapshotDoc) (prefix []byte, seed uint64, err error) {
	prefix, err = base64.StdEncoding.Strict().DecodeString(doc.NameSpace.Name)
	if err != nil || len(prefix) == 0 || len(prefix)%3 != 0 {
		return nil, 0, fmt.Errorf("toolchain: invalid EditorGen namespace")
	}
	if doc.NameSpace.UIDSeed == nil || *doc.NameSpace.UIDSeed > dialect.MaxStableID.Uint64() {
		return nil, 0, fmt.Errorf("toolchain: invalid EditorGen UIDSeed")
	}
	return prefix, *doc.NameSpace.UIDSeed, nil
}

// addSpace builds one library file's tables (components, enums,
// event/API reservations, graphs) into the snapshot.
func (e *EditorSnapshot) addSpace(f editorSpaceDoc) error {
	compFile := map[string]dialect.ID{}
	for _, c := range f.Symbol.Components {
		if err := e.addType(c.Name, c.ID); err != nil {
			return err
		}
		e.Components[c.Name] = c.ID
		compFile[c.Name] = c.ID
		byMember := e.PropsByComponent[c.Name]
		if byMember == nil {
			byMember = map[string]dialect.ID{}
			e.PropsByComponent[c.Name] = byMember
		}
		seen := map[string]bool{}
		for _, p := range c.Props {
			if p.ID == 0 || p.Name == "" || seen[p.Name] || e.Props[p.ID].ID != 0 {
				return fmt.Errorf("toolchain: invalid EditorGen property %s.%s (%d)", c.Name, p.Name, p.ID)
			}
			seen[p.Name] = true
			e.Props[p.ID] = EditorProperty{OwnerID: c.ID, ID: p.ID, Component: c.Name, Name: p.Name, Library: f.Path}
			byMember[p.Name] = p.ID
			e.Reserved[p.ID] = true
		}
	}
	if len(compFile) > 0 {
		e.ComponentsByFile[f.Path] = compFile
	}
	for _, n := range f.Symbol.Enums {
		if n.ID > 0 {
			if err := e.addType(n.Name, n.ID); err != nil {
				return err
			}
			// Duplicate positive IDs across distinct enum names
			// occur in real snapshots: the stock editor allocates
			// resource enum IDs randomly per regeneration, so two
			// names can collide on one ID. Stock fccompile
			// tolerates the collision (probed: exit 0 on a snapshot
			// this loader used to reject), so we do too — name->ID
			// stays per-name and only the reverse ID->name map is
			// lossy, last declaration wins (plain map assignment).
			// Same-name/different-ID still fails in addType above.
			e.EnumTypes[n.ID] = n.Name
			e.EnumIDs[n.Name] = n.ID
		}
		// JSON-carried items are stored for both ID spaces;
		// sema merges them into header declarations with
		// conflict checks. Values arrive typed from the
		// decode edge (EditorEnumValue.UnmarshalJSON).
		items := map[string]EditorEnumValue{}
		for _, item := range n.Items {
			if item.Name == "" {
				continue
			}
			if _, dup := items[item.Name]; dup {
				delete(items, item.Name)
				continue
			}
			if item.Value != nil && item.Value.Has {
				v := *item.Value
				v.Name = item.Name
				items[item.Name] = v
			}
		}
		if len(items) > 0 {
			e.Enums[symbolSite(f.Path, n.Name)] = items
		}
	}
	for _, n := range f.Symbol.Events {
		if n.ID > 0 {
			e.Reserved[n.ID] = true
			e.Events[symbolSite(f.Path, n.Name)] = EditorEvent{ID: n.ID, Library: f.Path}
		}
	}
	for _, n := range f.Symbol.APIs {
		if n.ID > 0 {
			e.Reserved[n.ID] = true
		}
	}
	for _, g := range f.Symbol.Graphs {
		var id string
		if json.Unmarshal(g.ID, &id) != nil || id == "" {
			continue
		}
		fieldIDs := map[string]string{}
		skip := false
		for _, p := range g.Props {
			var v string
			if json.Unmarshal(p.ID, &v) != nil || v == "" || p.Name == "" || fieldIDs[p.Name] != "" {
				skip = true
				break
			}
			fieldIDs[p.Name] = v
		}
		if skip {
			continue
		}
		e.Graphs[symbolSite(f.Path, g.Name)] = EditorGraph{ID: id, Library: f.Path, FieldIDs: fieldIDs}
	}
	return nil
}

// addType registers one declared type ID, failing closed on
// invalid or conflicting declarations. Positive type IDs join
// the reserved set so the allocator never mints a colliding
// project ID; negative (local)
// enum IDs live below the allocation floor and stay unreserved.
func (e *EditorSnapshot) addType(name string, id dialect.ID) error {
	if id == 0 || name == "" {
		return fmt.Errorf("toolchain: invalid EditorGen type %q (%d)", name, id)
	}
	if prev, exists := e.Types[name]; exists && prev != id {
		return fmt.Errorf("toolchain: conflicting EditorGen type %q (%d vs %d)", name, prev, id)
	}
	e.Types[name] = id
	if id > 0 {
		e.Reserved[id] = true
	}
	return nil
}

// LoadEditorSnapshot reads EditorGenSymbol.json at p exactly once
// and returns the typed snapshot plus the stable/generation
// fingerprint parts and the raw content digest.
// expectedSHA256Hex pins the raw bytes when non-empty.
func LoadEditorSnapshot(fsys fs.FS, p, expectedSHA256Hex string, ctr EditorContract) (snap *EditorSnapshot, stable, generation string, digest contract.Digest, err error) {
	data, err := fs.ReadFile(fsys, source.NormalizePath(p))
	if err != nil {
		return nil, "", "", contract.Digest{}, fmt.Errorf("toolchain: read editor symbol %s: %w", p, err)
	}
	snap, stable, generation, digest, err = LoadEditorSnapshotBytes(data, expectedSHA256Hex, ctr)
	if err != nil {
		return nil, "", "", contract.Digest{}, err
	}
	return snap, stable, generation, digest, nil
}

// LoadEditorSnapshotBytes is LoadEditorSnapshot over
// in-memory bytes (headless-generated snapshots): same
// pin check, parse, and fingerprint parts, one owner.
func LoadEditorSnapshotBytes(data []byte, expectedSHA256Hex string, ctr EditorContract) (snap *EditorSnapshot, stable, generation string, digest contract.Digest, err error) {
	digest = contract.SumSHA256(data)
	if expectedSHA256Hex != "" && !strings.EqualFold(digest.String(), expectedSHA256Hex) {
		return nil, "", "", contract.Digest{}, fmt.Errorf("toolchain: editor symbol sha256 drift")
	}
	snap, err = ParseEditorSnapshot(data, ctr)
	if err != nil {
		return nil, "", "", contract.Digest{}, err
	}
	stable, generation, err = EditorFingerprintParts(data)
	if err != nil {
		return nil, "", "", contract.Digest{}, err
	}
	return snap, stable, generation, digest, nil
}
