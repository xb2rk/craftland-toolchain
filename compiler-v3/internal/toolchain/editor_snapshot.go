package toolchain

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/source"
)

// EditorContract is the emitter contract paired with an editor
// snapshot. It mirrors the dialect profile Features (V1
// loader.EmitterContract); the pairing layer installs the values.
type EditorContract struct {
	TupleAssembly   bool
	EnforcePlatform bool
	IndexedUpdate   bool
}

// DefaultEditorContract is the pinned OB56 emitter contract.
func DefaultEditorContract() EditorContract {
	return EditorContract{TupleAssembly: true, EnforcePlatform: true, IndexedUpdate: true}
}

// EditorEnumValue is one decoded editor enum member (V1 alloc.EnumValue
// subset): exactly one of Str/Integer is meaningful per IsString.
type EditorEnumValue struct {
	Name     string
	Str      string
	Integer  int64
	IsString bool
}

// EditorProperty is one editor component property registration.
type EditorProperty struct {
	OwnerID   uint64
	ID        uint64
	Component string
	Name      string
	Library   string
}

// EditorEvent is one editor event registration.
type EditorEvent struct {
	ID      uint64
	Library string
}

// EditorGraph is one editor static-graph registration: the graph's
// external registration ID plus per-field registration IDs.
type EditorGraph struct {
	ID       string
	Library  string
	FieldIDs map[string]string // field name -> registration ID
}

// EditorSnapshot is the parsed EditorGenSymbol.json: the single-read
// editor tier (prefix, seed, reserved IDs, and the typed registration
// tables). Declaration pairing/typing stays with sema, which owns the
// parsed header sources (V1 loader pairing semantics).
type EditorSnapshot struct {
	Prefix   []byte
	UIDSeed  uint64
	Contract EditorContract

	Reserved map[uint64]bool
	// Types maps a component/enum name to its editor type ID
	// (positive IDs only); conflicts fail the parse.
	Types      map[string]uint64
	EnumTypes  map[uint64]string // positive enum ID -> name
	EnumIDs    map[string]uint64 // positive enum name -> ID
	Components map[string]uint64 // component name -> ID
	// ComponentsByFile keeps the per-file grouping sema registers
	// TierEditor symbols from.
	ComponentsByFile map[string]map[string]uint64
	Props            map[uint64]EditorProperty
	PropsByComponent map[string]map[string]uint64 // component -> member -> prop ID
	// Enums holds JSON-carried values of negative-ID (local) enums,
	// keyed by SymbolSite(file, name).
	Enums map[string]map[string]EditorEnumValue
	// Events keyed by SymbolSite(file, name).
	Events map[string]EditorEvent
	// Graphs keyed by SymbolSite(library, graph name).
	Graphs map[string]EditorGraph
}

func symbolSite(file, name string) string { return file + "\x00" + name }

// DisplayPath renders a project-relative source path the stock way
// (V1 displayPath): "./Assets/<file>".
func DisplayPath(file string) string {
	file = strings.ReplaceAll(file, "\\", "/")
	file = strings.TrimPrefix(file, "./")
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}

// BlobID returns the editor blob/registration ID for a project file:
// base64(prefix || displayPath(file)) (V1 EditorSnapshot.BlobID).
func (e *EditorSnapshot) BlobID(file string) (string, error) {
	if e == nil {
		return "", fmt.Errorf("toolchain: no editor snapshot")
	}
	if !filepath.IsLocal(file) || strings.Contains(file, "\\") || file == "." {
		return "", fmt.Errorf("toolchain: non-local source path %q", file)
	}
	raw := append(append([]byte(nil), e.Prefix...), DisplayPath(file)...)
	id := base64.StdEncoding.EncodeToString(raw)
	if filepath.Base(id) != id || !filepath.IsLocal(id) {
		return "", fmt.Errorf("toolchain: unrepresentable graph ID for %q", file)
	}
	decoded, err := base64.StdEncoding.DecodeString(id)
	if err != nil || string(decoded[len(e.Prefix):]) != DisplayPath(file) {
		return "", fmt.Errorf("toolchain: unrepresentable graph ID for %q", file)
	}
	return id, nil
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
func (b *EditorSnapshot) GraphFieldID(library, graph, field string) (string, bool) {
	if b == nil {
		return "", false
	}
	g, ok := b.Graphs[symbolSite(library, graph)]
	if !ok {
		return "", false
	}
	id, ok := g.FieldIDs[field]
	return id, ok && id != ""
}

// ComponentID returns the editor ID for a component name.
func (e *EditorSnapshot) ComponentID(name string) (uint64, bool) {
	if e == nil {
		return 0, false
	}
	id, ok := e.Components[name]
	return id, ok
}

// EnumID returns the editor ID for a positive-ID enum name.
func (e *EditorSnapshot) EnumID(name string) (uint64, bool) {
	if e == nil {
		return 0, false
	}
	id, ok := e.EnumIDs[name]
	return id, ok
}

// PropID returns the editor property ID for (component, member).
func (e *EditorSnapshot) PropID(component, member string) (uint64, bool) {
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

// EnumMemberValue returns the JSON-carried value of an editor enum
// member. The value must agree across every declaring site.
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

// EventID returns the editor event ID for a bare event name. The ID
// must be unique across declaring files.
func (e *EditorSnapshot) EventID(name string) (uint64, bool) {
	if e == nil {
		return 0, false
	}
	found := map[uint64]bool{}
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
func (e *EditorSnapshot) Digest() contract.Digest {
	if e == nil {
		return contract.Digest{}
	}
	var parts [][]byte
	parts = append(parts, []byte("prefix"), e.Prefix, []byte("seed"), idBytes(int64(e.UIDSeed)))
	reserved := make([]uint64, 0, len(e.Reserved))
	for id := range e.Reserved {
		reserved = append(reserved, id)
	}
	sort.Slice(reserved, func(i, j int) bool { return reserved[i] < reserved[j] })
	for _, id := range reserved {
		parts = append(parts, []byte("reserved"), idBytes(int64(id)))
	}
	for _, name := range contract.SortedKeys(e.Types) {
		parts = append(parts, []byte("type"), []byte(name), idBytes(int64(e.Types[name])))
	}
	for _, file := range contract.SortedKeys(e.ComponentsByFile) {
		for _, name := range contract.SortedKeys(e.ComponentsByFile[file]) {
			parts = append(parts, []byte("component"), []byte(file), []byte(name), idBytes(int64(e.ComponentsByFile[file][name])))
		}
	}
	propIDs := make([]uint64, 0, len(e.Props))
	for id := range e.Props {
		propIDs = append(propIDs, id)
	}
	sort.Slice(propIDs, func(i, j int) bool { return propIDs[i] < propIDs[j] })
	for _, id := range propIDs {
		p := e.Props[id]
		parts = append(parts, []byte("prop"), idBytes(int64(id)), []byte(p.Library), []byte(p.Component), []byte(p.Name), idBytes(int64(p.OwnerID)))
	}
	for _, site := range contract.SortedKeys(e.Enums) {
		for _, member := range contract.SortedKeys(e.Enums[site]) {
			v := e.Enums[site][member]
			parts = append(parts, []byte("enumval"), []byte(site), []byte(member))
			if v.IsString {
				parts = append(parts, []byte("s"), []byte(v.Str))
			} else {
				parts = append(parts, []byte("i"), idBytes(v.Integer))
			}
		}
	}
	for _, site := range contract.SortedKeys(e.Events) {
		parts = append(parts, []byte("event"), []byte(site), idBytes(int64(e.Events[site].ID)))
	}
	for _, site := range contract.SortedKeys(e.Graphs) {
		g := e.Graphs[site]
		parts = append(parts, []byte("graph"), []byte(site), []byte(g.ID))
		for _, field := range contract.SortedKeys(g.FieldIDs) {
			parts = append(parts, []byte("graphfield"), []byte(field), []byte(g.FieldIDs[field]))
		}
	}
	return contract.SumParts(parts...)
}

type editorSnapshotDoc struct {
	NameSpace struct {
		Name    string
		UIDSeed *uint64
	}
	FileSpaces []struct {
		Path   string
		Symbol struct {
			Components []struct {
				ID    uint64
				Name  string
				Props []struct {
					ID   uint64
					Name string
				}
			}
			Enums []struct {
				ID    int64
				Name  string
				Items []struct {
					Name  string
					Value json.RawMessage
				}
			}
			Events []struct {
				ID   int64
				Name string
			}
			APIs []struct {
				ID   int64
				Name string
			}
			Graphs []struct {
				Name  string
				ID    json.RawMessage
				Props []struct {
					Name string
					ID   json.RawMessage
				}
			}
		}
	}
}

// ParseEditorSnapshot parses EditorGenSymbol.json bytes into the typed
// snapshot tables. Declaration pairing and prop typing stay with sema.
func ParseEditorSnapshot(data []byte, contract EditorContract) (*EditorSnapshot, error) {
	var doc editorSnapshotDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse editor snapshot: %w", err)
	}
	prefix, err := base64.StdEncoding.Strict().DecodeString(doc.NameSpace.Name)
	if err != nil || len(prefix) == 0 || len(prefix)%3 != 0 {
		return nil, fmt.Errorf("toolchain: invalid EditorGen namespace")
	}
	if doc.NameSpace.UIDSeed == nil || *doc.NameSpace.UIDSeed > dialect.MaxStableID {
		return nil, fmt.Errorf("toolchain: invalid EditorGen UIDSeed")
	}
	e := &EditorSnapshot{
		Prefix:           prefix,
		UIDSeed:          *doc.NameSpace.UIDSeed,
		Contract:         contract,
		Reserved:         map[uint64]bool{},
		Types:            map[string]uint64{},
		EnumTypes:        map[uint64]string{},
		EnumIDs:          map[string]uint64{},
		Components:       map[string]uint64{},
		ComponentsByFile: map[string]map[string]uint64{},
		Props:            map[uint64]EditorProperty{},
		PropsByComponent: map[string]map[string]uint64{},
		Enums:            map[string]map[string]EditorEnumValue{},
		Events:           map[string]EditorEvent{},
		Graphs:           map[string]EditorGraph{},
	}
	addType := func(name string, id uint64) error {
		if id == 0 || name == "" {
			return fmt.Errorf("toolchain: invalid EditorGen type %q (%d)", name, id)
		}
		if prev, exists := e.Types[name]; exists && prev != id {
			return fmt.Errorf("toolchain: conflicting EditorGen type %q (%d vs %d)", name, prev, id)
		}
		e.Types[name] = id
		return nil
	}
	seenFiles := map[string]bool{}
	for _, f := range doc.FileSpaces {
		if !filepath.IsLocal(f.Path) || filepath.Base(f.Path) != f.Path || path.Ext(f.Path) != ".fcc" || seenFiles[f.Path] {
			return nil, fmt.Errorf("toolchain: invalid EditorGen library identity %q", f.Path)
		}
		seenFiles[f.Path] = true
		compFile := map[string]uint64{}
		for _, c := range f.Symbol.Components {
			if err := addType(c.Name, c.ID); err != nil {
				return nil, err
			}
			e.Components[c.Name] = c.ID
			compFile[c.Name] = c.ID
			byMember := e.PropsByComponent[c.Name]
			if byMember == nil {
				byMember = map[string]uint64{}
				e.PropsByComponent[c.Name] = byMember
			}
			seen := map[string]bool{}
			for _, p := range c.Props {
				if p.ID == 0 || p.Name == "" || seen[p.Name] || e.Props[p.ID].ID != 0 {
					return nil, fmt.Errorf("toolchain: invalid EditorGen property %s.%s (%d)", c.Name, p.Name, p.ID)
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
				if err := addType(n.Name, uint64(n.ID)); err != nil {
					return nil, err
				}
				if prev, exists := e.EnumTypes[uint64(n.ID)]; exists && prev != n.Name {
					return nil, fmt.Errorf("toolchain: ambiguous EditorGen enum %d", n.ID)
				}
				e.EnumTypes[uint64(n.ID)] = n.Name
				e.EnumIDs[n.Name] = uint64(n.ID)
			}
			// JSON-carried items are stored for both ID spaces; sema
			// merges them into header declarations with conflict checks.
			items := map[string]EditorEnumValue{}
			for _, item := range n.Items {
				if item.Name == "" {
					continue
				}
				if _, dup := items[item.Name]; dup {
					delete(items, item.Name)
					continue
				}
				v, ok := decodeEditorEnumItem(item.Name, item.Value)
				if ok {
					items[item.Name] = v
				}
			}
			if len(items) > 0 {
				e.Enums[symbolSite(f.Path, n.Name)] = items
			}
		}
		for _, n := range f.Symbol.Events {
			if n.ID > 0 {
				e.Reserved[uint64(n.ID)] = true
				e.Events[symbolSite(f.Path, n.Name)] = EditorEvent{ID: uint64(n.ID), Library: f.Path}
			}
		}
		for _, n := range f.Symbol.APIs {
			if n.ID > 0 {
				e.Reserved[uint64(n.ID)] = true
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
	}
	return e, nil
}

func decodeEditorEnumItem(name string, raw json.RawMessage) (EditorEnumValue, bool) {
	s := strings.TrimSpace(string(raw))
	if s == "null" || s == "" {
		return EditorEnumValue{}, false
	}
	if strings.HasPrefix(s, "\"") {
		var str string
		if err := json.Unmarshal([]byte(s), &str); err != nil {
			return EditorEnumValue{}, false
		}
		return EditorEnumValue{Name: name, Str: str, IsString: true}, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return EditorEnumValue{}, false
	}
	return EditorEnumValue{Name: name, Integer: n}, true
}

// LoadEditorSnapshot reads EditorGenSymbol.json at p exactly once and
// returns the typed snapshot plus the stable/generation fingerprint
// parts and the raw content digest. expectedSHA256Hex pins the raw
// bytes when non-empty.
func LoadEditorSnapshot(fsys fs.FS, p, expectedSHA256Hex string, ctr EditorContract) (snap *EditorSnapshot, stable, generation string, digest contract.Digest, err error) {
	data, err := fs.ReadFile(fsys, source.NormalizePath(p))
	if err != nil {
		return nil, "", "", contract.Digest{}, fmt.Errorf("toolchain: read editor symbol %s: %w", p, err)
	}
	digest = contract.SumSHA256(data)
	if expectedSHA256Hex != "" && !strings.EqualFold(fmt.Sprintf("%x", digest[:]), expectedSHA256Hex) {
		return nil, "", "", contract.Digest{}, fmt.Errorf("toolchain: editor symbol %s sha256 drift", p)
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
