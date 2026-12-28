package toolchain

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/source"
)

// MirrorComponent is one builtin mirror component entry with its
// property IDs (BuiltinSymbol.json Components, V1 loader shape).
type MirrorComponent struct {
	Name  string
	ID    int64
	Props []MirrorProp
}

// MirrorProp is one mirror component property.
type MirrorProp struct {
	Name string
	ID   int64
}

// Mirror is the parsed builtin symbol mirror: ID tables from
// BuiltinSymbol.json. It is immutable after Load/Parse returns;
// callers must not mutate the maps.
//
// Merge semantics mirror V1's loader exactly: type IDs are
// first-file-wins; an enum name declared with different IDs in
// different files reads back as 0 (ambiguous sentinel); a duplicate
// component name within one file is an error; an API name declared
// twice with different IDs within one file is dropped.
type Mirror struct {
	TypesByName map[string]int64
	EnumsByName map[string]int64
	// EnumItems maps enum name -> member name -> literal value text.
	// It is a global view and is cleared when the same enum name has
	// conflicting definitions across files.
	EnumItems map[string]map[string]string
	// EnumItemsByFile maps builtin library basename -> enum name -> member name -> literal value text.
	EnumItemsByFile  map[string]map[string]map[string]string
	EnumsByFile      map[string]map[string]int64
	APIsByFile       map[string]map[string]int64
	EventsByFile     map[string]map[string]int64
	ComponentsByFile map[string]map[string]MirrorComponent
}

type mirrorFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []struct {
			ID    int64  `json:"ID"`
			Name  string `json:"Name"`
			Props []struct {
				Name string `json:"Name"`
				ID   int64  `json:"ID"`
			} `json:"Props"`
		} `json:"Components"`
		Enums []struct {
			Name  string            `json:"Name"`
			ID    int64             `json:"ID"`
			Items []json.RawMessage `json:"Items"`
		} `json:"Enums"`
		APIs []struct {
			Name string `json:"Name"`
			ID   int64  `json:"ID"`
		} `json:"APIs"`
		Events []struct {
			Name string `json:"Name"`
			ID   int64  `json:"ID"`
		} `json:"Events"`
	} `json:"Symbol"`
}

// ParseMirror parses BuiltinSymbol.json bytes into a Mirror.
func ParseMirror(data []byte) (*Mirror, error) {
	var doc struct {
		FileSpaces []mirrorFile `json:"FileSpaces"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse builtin mirror: %w", err)
	}
	m := &Mirror{
		TypesByName:      map[string]int64{},
		EnumsByName:      map[string]int64{},
		EnumItems:        map[string]map[string]string{},
		EnumItemsByFile:  map[string]map[string]map[string]string{},
		EnumsByFile:      map[string]map[string]int64{},
		APIsByFile:       map[string]map[string]int64{},
		EventsByFile:     map[string]map[string]int64{},
		ComponentsByFile: map[string]map[string]MirrorComponent{},
	}
	for _, f := range doc.FileSpaces {
		base := path.Base(f.Path)
		components := m.ComponentsByFile[base]
		if components == nil {
			components = map[string]MirrorComponent{}
			m.ComponentsByFile[base] = components
		}
		for _, c := range f.Symbol.Components {
			if c.Name == "" {
				return nil, fmt.Errorf("toolchain: unnamed component in %s", base)
			}
			if _, dup := m.TypesByName[c.Name]; !dup {
				m.TypesByName[c.Name] = c.ID
			}
			if _, dup := components[c.Name]; dup {
				return nil, fmt.Errorf("toolchain: duplicate component %q in builtin library %s", c.Name, base)
			}
			mc := MirrorComponent{Name: c.Name, ID: c.ID}
			for _, pr := range c.Props {
				mc.Props = append(mc.Props, MirrorProp{Name: pr.Name, ID: pr.ID})
			}
			components[c.Name] = mc
		}
		for _, e := range f.Symbol.Enums {
			if e.Name == "" {
				return nil, fmt.Errorf("toolchain: unnamed enum in %s", base)
			}
			byFile := m.EnumsByFile[base]
			if byFile == nil {
				byFile = map[string]int64{}
				m.EnumsByFile[base] = byFile
			}
			if old, dup := byFile[e.Name]; dup && old != e.ID {
				return nil, fmt.Errorf("toolchain: ambiguous enum %q in builtin library %s", e.Name, base)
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
				fileItems = map[string]map[string]string{}
				m.EnumItemsByFile[base] = fileItems
			}
			items := map[string]string{}
			for _, raw := range e.Items {
				var it struct {
					Name  string          `json:"Name"`
					Value json.RawMessage `json:"Value"`
				}
				if err := json.Unmarshal(raw, &it); err != nil {
					return nil, fmt.Errorf("toolchain: malformed enum item in %s: %w", base, err)
				}
				if it.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed enum item in %s enum %q", base, e.Name)
				}
				v := strings.TrimSpace(string(it.Value))
				if v != "" && v != "null" {
					// Numeric values keep their literal text ("3",
					// "-19"); string values keep their JSON quoting.
					items[it.Name] = v
				}
			}
			fileItems[e.Name] = items
			// Global view is convenience only; conflicting same-name enums
			// across libraries must not overwrite each other's member values.
			if conflict {
				delete(m.EnumItems, e.Name)
				continue
			}
			if _, exists := m.EnumItems[e.Name]; !exists {
				m.EnumItems[e.Name] = items
			} else {
				// Same name seen before but not marked conflict by ID? Keep first
				// and let file-scoped lookup resolve. Do not merge/overwrite.
				delete(m.EnumItems, e.Name)
			}
		}
		if len(f.Symbol.APIs) > 0 {
			if _, exists := m.APIsByFile[base]; exists {
				return nil, fmt.Errorf("toolchain: duplicate builtin API library basename %q", base)
			}
			apis := map[string]int64{}
			ambiguous := map[string]bool{}
			for _, a := range f.Symbol.APIs {
				if a.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed API in %s", base)
				}
				if old, dup := apis[a.Name]; dup && old != a.ID {
					ambiguous[a.Name] = true
				}
				if !ambiguous[a.Name] {
					apis[a.Name] = a.ID
				} else {
					delete(apis, a.Name)
				}
			}
			m.APIsByFile[base] = apis
		}
		if len(f.Symbol.Events) > 0 {
			events := map[string]int64{}
			for _, e := range f.Symbol.Events {
				if e.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed event in %s", base)
				}
				events[e.Name] = e.ID
			}
			m.EventsByFile[base] = events
		}
	}
	return m, nil
}

// TypeID returns the builtin type ID for name, if declared.
func (m *Mirror) TypeID(name string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.TypesByName[name]
	return id, ok
}

// EnumID returns the builtin enum ID for name. A present 0 means the
// name is ambiguous across library files (V1 sentinel), not ID zero.
func (m *Mirror) EnumID(name string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.EnumsByName[name]
	return id, ok
}

// UniqueAPI returns the API ID for name when every library file
// agrees on it (or only one file declares it non-zero).
func (m *Mirror) UniqueAPI(name string) (int64, bool) {
	if m == nil {
		return 0, false
	}
	var seen int64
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

// Digest is a deterministic digest of all mirror tables (sorted keys).
func (m *Mirror) Digest() contract.Digest {
	if m == nil {
		return contract.Digest{}
	}
	var parts [][]byte
	add := func(label string, mm map[string]int64) {
		for _, k := range contract.SortedKeys(mm) {
			parts = append(parts, []byte(label), []byte(k), idBytes(mm[k]))
		}
	}
	add("type", m.TypesByName)
	add("enum", m.EnumsByName)
	enumNames := make([]string, 0, len(m.EnumItems))
	for name := range m.EnumItems {
		enumNames = append(enumNames, name)
	}
	sort.Strings(enumNames)
	for _, name := range enumNames {
		members := m.EnumItems[name]
		keys := make([]string, 0, len(members))
		for k := range members {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, []byte("enumitem"), []byte(name), []byte(k), []byte(members[k]))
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
	compFiles := make([]string, 0, len(m.ComponentsByFile))
	for f := range m.ComponentsByFile {
		compFiles = append(compFiles, f)
	}
	sort.Strings(compFiles)
	for _, f := range compFiles {
		parts = append(parts, []byte("compfile"), []byte(f))
		for _, name := range contract.SortedKeys(m.ComponentsByFile[f]) {
			c := m.ComponentsByFile[f][name]
			parts = append(parts, []byte("component"), []byte(name), idBytes(c.ID))
			for _, pr := range c.Props {
				parts = append(parts, []byte("prop"), []byte(pr.Name), idBytes(int64(pr.ID)))
			}
		}
	}
	return contract.SumParts(parts...)
}

// idBytes encodes an ID as deterministic big-endian bytes for
// digest/fingerprint construction.
func idBytes(v int64) []byte { return contract.IDBytes(v) }

// LoadMirror reads the builtin mirror at p exactly once from fsys,
// optionally verifying its SHA-256 against expectedSHA256Hex
// (case-insensitive; empty means no pin check), and parses it.
func LoadMirror(fsys fs.FS, p, expectedSHA256Hex string) (*Mirror, contract.Digest, error) {
	data, digest, err := readPinnedFile(fsys, "mirror", p, expectedSHA256Hex)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	m, err := ParseMirror(data)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	// A pinned load is a real-toolchain load: scalar ABI pins are
	// validated fail-closed here so no caller can forget the step
	// (the V2 Parse/ValidateScalars split was easy to skip). Unpinned
	// loads serve hermetic fixtures with minimal mirrors.
	if expectedSHA256Hex != "" {
		if err := m.ValidateScalars(); err != nil {
			return nil, contract.Digest{}, err
		}
	}
	return m, digest, nil
}

// ValidateScalars checks pinned scalar ABI IDs against this mirror
// and fails closed on any drift. The pin table lives in dialect
// (BuiltinType.WirePin) as the single source shared with sema.
func (m *Mirror) ValidateScalars() error {
	if m == nil {
		return fmt.Errorf("toolchain: nil mirror")
	}
	for _, bt := range dialect.AllBuiltins() {
		pin, hasPin := bt.WirePin()
		if !hasPin {
			continue
		}
		id, ok := m.TypesByName[bt.Name()]
		if !ok {
			if bt.Required() {
				return fmt.Errorf("toolchain: required scalar %q missing from mirror", bt.Name())
			}
			continue
		}
		if id != pin {
			return fmt.Errorf("toolchain: scalar %q id=%d, want pinned OB56 id=%d", bt.Name(), id, pin)
		}
	}
	return nil
}

// LoadLibSources reads every .fcc file directly under dir exactly
// once, in sorted basename order. expectedSHA256 pins are keyed by
// basename and verified when present. Returned files carry local
// IDs 1..n in sorted order and normalized slash paths.
func LoadLibSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
	return loadDirSources(fsys, dir, expectedSHA256)
}

// LoadEditorSources reads every generated .fcc header directly under
// the editorGen dir exactly once, in sorted order (same loading
// rules as LoadLibSources; the EditorGenSymbol.json fingerprint is
// loaded separately via LoadEditorFingerprint).
func LoadEditorSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
	return loadDirSources(fsys, dir, expectedSHA256)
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
	sort.Strings(names)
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
