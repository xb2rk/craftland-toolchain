package toolchain

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/source"
)

// MirrorComponent is one builtin mirror component entry with its
// property IDs (BuiltinSymbol.json Components).
type MirrorComponent struct {
	Name  string
	ID    dialect.ID
	Props []MirrorProp
}

// MirrorProp is one mirror component property.
type MirrorProp struct {
	Name string
	ID   dialect.ID
}

// Mirror is the parsed builtin symbol mirror: ID tables from
// BuiltinSymbol.json. It is immutable after Load/Parse returns;
// callers must not mutate the maps.
//
// Merge semantics: type IDs are
// first-file-wins; an enum name declared with different IDs in
// different files reads back as 0 in the global view (ambiguous
// sentinel) while per-file maps keep both; a duplicate component
// name within one file is an error; an API name declared twice
// with different IDs within one file is dropped.
type Mirror struct {
	TypesByName map[string]dialect.ID
	EnumsByName map[string]dialect.ID
	// EnumItems maps enum name -> member name -> typed literal
	// value (decoded once at this edge). It is a
	// global view and is cleared when the same enum name has
	// conflicting definitions across files.
	EnumItems map[string]map[string]EditorEnumValue
	// EnumItemsByFile maps builtin library basename -> enum name -> member name -> typed literal value.
	EnumItemsByFile  map[string]map[string]map[string]EditorEnumValue
	EnumsByFile      map[string]map[string]dialect.ID
	APIsByFile       map[string]map[string]dialect.ID
	EventsByFile     map[string]map[string]dialect.ID
	ComponentsByFile map[string]map[string]MirrorComponent
}

// Mirror JSON doc types (BuiltinSymbol.json decode edge).
// Named so each section's table building is its own function
// (decode once, then per-section builders).
type mirrorPropDoc struct {
	Name string     `json:"Name"`
	ID   dialect.ID `json:"ID"`
}

type mirrorComponentDoc struct {
	ID    dialect.ID      `json:"ID"`
	Name  string          `json:"Name"`
	Props []mirrorPropDoc `json:"Props"`
}

type mirrorEnumItemDoc struct {
	Name  string           `json:"Name"`
	Value *EditorEnumValue `json:"Value"`
}

type mirrorEnumDoc struct {
	Name  string              `json:"Name"`
	ID    dialect.ID          `json:"ID"`
	Items []mirrorEnumItemDoc `json:"Items"`
}

type mirrorNamedDoc struct {
	Name string     `json:"Name"`
	ID   dialect.ID `json:"ID"`
}

type mirrorFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []mirrorComponentDoc `json:"Components"`
		Enums      []mirrorEnumDoc      `json:"Enums"`
		APIs       []mirrorNamedDoc     `json:"APIs"`
		Events     []mirrorNamedDoc     `json:"Events"`
	} `json:"Symbol"`
}

// ParseMirror parses BuiltinSymbol.json bytes into a Mirror:
// decode the doc, then build each section's tables per file
// space (addComponents/addEnums/addAPIs/addEvents).
func ParseMirror(data []byte) (*Mirror, error) {
	var doc struct {
		FileSpaces []mirrorFile `json:"FileSpaces"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse builtin mirror: %w", err)
	}
	m := &Mirror{
		TypesByName:      map[string]dialect.ID{},
		EnumsByName:      map[string]dialect.ID{},
		EnumItems:        map[string]map[string]EditorEnumValue{},
		EnumItemsByFile:  map[string]map[string]map[string]EditorEnumValue{},
		EnumsByFile:      map[string]map[string]dialect.ID{},
		APIsByFile:       map[string]map[string]dialect.ID{},
		EventsByFile:     map[string]map[string]dialect.ID{},
		ComponentsByFile: map[string]map[string]MirrorComponent{},
	}
	for _, f := range doc.FileSpaces {
		base := path.Base(f.Path)
		if err := m.addComponents(base, f.Symbol.Components); err != nil {
			return nil, err
		}
		if err := m.addEnums(base, f.Symbol.Enums); err != nil {
			return nil, err
		}
		if err := m.addAPIs(base, f.Symbol.APIs); err != nil {
			return nil, err
		}
		if err := m.addEvents(base, f.Symbol.Events); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (m *Mirror) addComponents(base string, comps []mirrorComponentDoc) error {
	components := m.ComponentsByFile[base]
	if components == nil {
		components = map[string]MirrorComponent{}
		m.ComponentsByFile[base] = components
	}
	for _, c := range comps {
		if c.Name == "" {
			return fmt.Errorf("toolchain: unnamed component in %s", base)
		}
		if _, dup := m.TypesByName[c.Name]; !dup {
			m.TypesByName[c.Name] = c.ID
		}
		if _, dup := components[c.Name]; dup {
			return fmt.Errorf("toolchain: duplicate component %q in builtin library %s", c.Name, base)
		}
		mc := MirrorComponent{Name: c.Name, ID: c.ID}
		for _, pr := range c.Props {
			mc.Props = append(mc.Props, MirrorProp{Name: pr.Name, ID: pr.ID})
		}
		components[c.Name] = mc
	}
	return nil
}

func (m *Mirror) addEnums(base string, enums []mirrorEnumDoc) error {
	for _, e := range enums {
		if e.Name == "" {
			return fmt.Errorf("toolchain: unnamed enum in %s", base)
		}
		byFile := m.EnumsByFile[base]
		if byFile == nil {
			byFile = map[string]dialect.ID{}
			m.EnumsByFile[base] = byFile
		}
		if old, dup := byFile[e.Name]; dup && old != e.ID {
			return fmt.Errorf("toolchain: ambiguous enum %q in builtin library %s", e.Name, base)
		}
		byFile[e.Name] = e.ID
		conflict := false
		if old, dup := m.EnumsByName[e.Name]; !dup {
			m.EnumsByName[e.Name] = e.ID
		} else if old != e.ID {
			m.EnumsByName[e.Name] = 0
			conflict = true
		}
		fileItems := m.EnumItemsByFile[base]
		if fileItems == nil {
			fileItems = map[string]map[string]EditorEnumValue{}
			m.EnumItemsByFile[base] = fileItems
		}
		items := map[string]EditorEnumValue{}
		for _, it := range e.Items {
			if it.Name == "" {
				return fmt.Errorf("toolchain: unnamed enum item in %s enum %q", base, e.Name)
			}
			// Typed at this decode edge: missing/null/unsupported
			// shapes carry no value.
			if it.Value != nil && it.Value.Has {
				v := *it.Value
				v.Name = it.Name
				items[it.Name] = v
			}
		}
		fileItems[e.Name] = items
		// Global view is convenience only; conflicting same-name
		// enums across libraries must not overwrite each other's
		// member values — per-file lookup resolves them.
		if conflict {
			delete(m.EnumItems, e.Name)
			continue
		}
		if _, exists := m.EnumItems[e.Name]; !exists {
			m.EnumItems[e.Name] = items
		} else {
			delete(m.EnumItems, e.Name)
		}
	}
	return nil
}

func (m *Mirror) addAPIs(base string, apis []mirrorNamedDoc) error {
	if len(apis) == 0 {
		return nil
	}
	if _, exists := m.APIsByFile[base]; exists {
		return fmt.Errorf("toolchain: duplicate builtin API library basename %q", base)
	}
	table := map[string]dialect.ID{}
	ambiguous := map[string]bool{}
	for _, a := range apis {
		if a.Name == "" {
			return fmt.Errorf("toolchain: unnamed API in %s", base)
		}
		if old, dup := table[a.Name]; dup && old != a.ID {
			ambiguous[a.Name] = true
		}
		if !ambiguous[a.Name] {
			table[a.Name] = a.ID
		} else {
			delete(table, a.Name)
		}
	}
	m.APIsByFile[base] = table
	return nil
}

func (m *Mirror) addEvents(base string, events []mirrorNamedDoc) error {
	if len(events) == 0 {
		return nil
	}
	table := map[string]dialect.ID{}
	for _, e := range events {
		if e.Name == "" {
			return fmt.Errorf("toolchain: unnamed event in %s", base)
		}
		table[e.Name] = e.ID
	}
	m.EventsByFile[base] = table
	return nil
}

// TypeID returns the builtin type ID for name, if declared.
func (m *Mirror) TypeID(name string) (dialect.ID, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.TypesByName[name]
	return id, ok
}

// EnumID returns the builtin enum ID for name. A present 0 means
// the name is ambiguous across library files (sentinel), not
// ID zero.
func (m *Mirror) EnumID(name string) (dialect.ID, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.EnumsByName[name]
	return id, ok
}

// UniqueAPI returns the API ID for name when every library file
// agrees on it (or only one file declares it).
func (m *Mirror) UniqueAPI(name string) (dialect.ID, bool) {
	if m == nil {
		return 0, false
	}
	var seen dialect.ID
	for _, list := range m.APIsByFile {
		if id := list[name]; id != 0 {
			if seen != 0 && seen != id {
				return 0, false
			}
			seen = id
		}
	}
	return seen, seen != 0
}

// Digest is a deterministic digest of all mirror tables (sorted
// keys throughout).
func (m *Mirror) Digest() contract.Digest {
	if m == nil {
		return contract.Digest{}
	}
	var parts [][]byte
	add := func(label string, mm map[string]dialect.ID) {
		for _, k := range contract.SortedKeys(mm) {
			parts = append(parts, []byte(label), []byte(k), contract.IDBytes(int64(mm[k])))
		}
	}
	add("type", m.TypesByName)
	add("enum", m.EnumsByName)
	for _, name := range contract.SortedKeys(m.EnumItems) {
		members := m.EnumItems[name]
		for _, k := range contract.SortedKeys(members) {
			v := members[k]
			text := strconv.FormatInt(v.Integer, 10)
			if v.IsString {
				// Digest keeps the canonical byte shape for
				// string items: the JSON-quoted text.
				if b, err := json.Marshal(v.Str); err == nil {
					text = string(b)
				}
			}
			parts = append(parts, []byte("enumitem"), []byte(name), []byte(k), []byte(text))
		}
	}
	for _, f := range contract.SortedKeys(m.EnumsByFile) {
		parts = append(parts, []byte("enumfile"), []byte(f))
		add("enum", m.EnumsByFile[f])
	}
	for _, f := range contract.SortedKeys(m.APIsByFile) {
		parts = append(parts, []byte("apifile"), []byte(f))
		add("api", m.APIsByFile[f])
	}
	for _, f := range contract.SortedKeys(m.EventsByFile) {
		parts = append(parts, []byte("eventfile"), []byte(f))
		add("event", m.EventsByFile[f])
	}
	for _, f := range contract.SortedKeys(m.ComponentsByFile) {
		parts = append(parts, []byte("compfile"), []byte(f))
		for _, name := range contract.SortedKeys(m.ComponentsByFile[f]) {
			c := m.ComponentsByFile[f][name]
			parts = append(parts, []byte("component"), []byte(name), contract.IDBytes(int64(c.ID)))
			for _, pr := range c.Props {
				parts = append(parts, []byte("prop"), []byte(pr.Name), contract.IDBytes(int64(pr.ID)))
			}
		}
	}
	return contract.SumParts(parts...)
}

// ValidatePins checks this mirror's type IDs against the dialect
// pin table, failing closed on any drift (missing required,
// mismatched, or wrongly-pinned IDs). The pin table lives in
// dialect as the single source shared with every consumer;
// toolchain only extracts this mirror's side of the comparison.
func (m *Mirror) ValidatePins() error {
	if m == nil {
		return fmt.Errorf("toolchain: nil mirror")
	}
	got := make(map[dialect.BuiltinType]uint64, len(m.TypesByName))
	for _, bt := range dialect.AllBuiltins() {
		row, _ := dialect.CarrierOf(bt)
		if id, ok := m.TypesByName[row.Name]; ok {
			got[bt] = id.Uint64()
		}
	}
	return dialect.ValidatePins(got)
}

// LoadMirror reads the builtin mirror at p exactly once from
// fsys, optionally verifying its SHA-256 against
// expectedSHA256Hex (case-insensitive; empty means no pin check),
// and parses it. A pinned load is a real-toolchain load: scalar
// pins are validated fail-closed here so no caller can forget
// the step (a separate Validate call was easy to skip).
// Unpinned loads serve hermetic fixtures with minimal mirrors.
func LoadMirror(fsys fs.FS, p, expectedSHA256Hex string) (*Mirror, contract.Digest, error) {
	data, digest, err := readPinnedFile(fsys, "mirror", p, expectedSHA256Hex)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	m, err := ParseMirror(data)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	if expectedSHA256Hex != "" {
		if err := m.ValidatePins(); err != nil {
			return nil, contract.Digest{}, err
		}
	}
	return m, digest, nil
}

// LoadLibSources reads every .fcc file directly under dir exactly
// once, in sorted basename order. expectedSHA256 pins are keyed
// by basename and verified when present. Returned files carry
// local IDs 1..n in sorted order and normalized slash paths.
func LoadLibSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
	return loadDirSources(fsys, dir, expectedSHA256)
}

// LoadEditorSources reads every generated .fcc header directly
// under the editorGen dir exactly once, in sorted order (same
// loading rules as LoadLibSources; the EditorGenSymbol.json
// fingerprint is loaded separately via LoadEditorSnapshot).
func LoadEditorSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
	return loadDirSources(fsys, dir, expectedSHA256)
}

// EditorSourcesFromMemory builds editor lib sources from
// in-memory contents (headless-generated snapshots), with
// the same naming, ordering, IDs, digests, and pin checks
// as LoadEditorSources over a directory.
func EditorSourcesFromMemory(contents map[string]string, expectedSHA256 map[string]string) ([]source.File, error) {
	var names []string
	for name := range contents {
		if strings.EqualFold(path.Ext(name), ".fcc") {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var files []source.File
	for i, name := range names {
		data := []byte(contents[name])
		digest := contract.SumSHA256(data)
		if exp, ok := expectedSHA256[name]; ok {
			if err := checkPin("lib", name, digest, exp); err != nil {
				return nil, err
			}
		}
		files = append(files, source.File{
			ID:     contract.FileID(i + 1),
			Path:   name,
			Digest: digest,
			Bytes:  append([]byte(nil), data...),
		})
	}
	return files, nil
}

func loadDirSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
	dir = source.NormalizePath(dir)
	if dir == "" {
		dir = "."
	}
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, fmt.Errorf("toolchain: read lib dir %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if strings.EqualFold(path.Ext(e.Name()), ".fcc") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	var files []source.File
	for i, name := range names {
		p := path.Join(dir, name)
		data, digest, err := readFileDigest(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("toolchain: read lib %s: %w", p, err)
		}
		if exp, ok := expectedSHA256[name]; ok {
			if err := checkPin("lib", p, digest, exp); err != nil {
				return nil, err
			}
		}
		files = append(files, source.File{
			ID:     contract.FileID(i + 1),
			Path:   p,
			Digest: digest,
			Bytes:  append([]byte(nil), data...),
		})
	}
	return files, nil
}

func readFileDigest(fsys fs.FS, p string) ([]byte, contract.Digest, error) {
	data, err := fs.ReadFile(fsys, p)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	return data, contract.SumSHA256(data), nil
}

func readPinnedFile(fsys fs.FS, kind, p, expectedSHA256Hex string) ([]byte, contract.Digest, error) {
	data, digest, err := readFileDigest(fsys, source.NormalizePath(p))
	if err != nil {
		return nil, contract.Digest{}, fmt.Errorf("toolchain: read %s %s: %w", kind, p, err)
	}
	if err := checkPin(kind, p, digest, expectedSHA256Hex); err != nil {
		return nil, contract.Digest{}, err
	}
	return data, digest, nil
}

func checkPin(kind, p string, digest contract.Digest, expectedSHA256Hex string) error {
	if expectedSHA256Hex == "" {
		return nil
	}
	if !strings.EqualFold(digest.String(), expectedSHA256Hex) {
		return fmt.Errorf("toolchain: %s pin mismatch for %s: got %s want %s", kind, p, digest.String(), expectedSHA256Hex)
	}
	return nil
}
