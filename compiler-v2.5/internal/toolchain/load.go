package toolchain

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/source"
)

// MirrorComponent is one builtin mirror component entry with its
// property IDs (BuiltinSymbol.json Components, V1 loader shape).
type MirrorComponent struct {
	Name  string
	ID    uint64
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
	TypesByName      map[string]uint64
	EnumsByName      map[string]uint64
	EnumsByFile      map[string]map[string]uint64
	APIsByFile       map[string]map[string]uint64
	EventsByFile     map[string]map[string]uint64
	ComponentsByFile map[string]map[string]MirrorComponent
}

type mirrorFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []struct {
			ID    uint64 `json:"ID"`
			Name  string `json:"Name"`
			Props []struct {
				Name string `json:"Name"`
				ID   int64  `json:"ID"`
			} `json:"Props"`
		} `json:"Components"`
		Enums []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"Enums"`
		APIs []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"APIs"`
		Events []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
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
		TypesByName:      map[string]uint64{},
		EnumsByName:      map[string]uint64{},
		EnumsByFile:      map[string]map[string]uint64{},
		APIsByFile:       map[string]map[string]uint64{},
		EventsByFile:     map[string]map[string]uint64{},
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
			byFile := m.EnumsByFile[base]
			if byFile == nil {
				byFile = map[string]uint64{}
				m.EnumsByFile[base] = byFile
			}
			if old, dup := byFile[e.Name]; dup && old != e.ID {
				return nil, fmt.Errorf("toolchain: ambiguous enum %q in builtin library %s", e.Name, base)
			}
			byFile[e.Name] = e.ID
			if old, dup := m.EnumsByName[e.Name]; !dup {
				m.EnumsByName[e.Name] = e.ID
			} else if old != e.ID {
				m.EnumsByName[e.Name] = 0
			}
		}
		if len(f.Symbol.APIs) > 0 {
			if _, exists := m.APIsByFile[base]; exists {
				return nil, fmt.Errorf("toolchain: duplicate builtin API library basename %q", base)
			}
			apis := map[string]uint64{}
			ambiguous := map[string]bool{}
			for _, a := range f.Symbol.APIs {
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
			events := map[string]uint64{}
			for _, e := range f.Symbol.Events {
				events[e.Name] = e.ID
			}
			m.EventsByFile[base] = events
		}
	}
	return m, nil
}

// TypeID returns the builtin type ID for name, if declared.
func (m *Mirror) TypeID(name string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.TypesByName[name]
	return id, ok
}

// EnumID returns the builtin enum ID for name. A present 0 means the
// name is ambiguous across library files (V1 sentinel), not ID zero.
func (m *Mirror) EnumID(name string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.EnumsByName[name]
	return id, ok
}

// UniqueAPI returns the API ID for name when every library file
// agrees on it (or only one file declares it non-zero).
func (m *Mirror) UniqueAPI(name string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	var seen uint64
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
	add := func(label string, mm map[string]uint64) {
		for _, k := range sortedKeys(mm) {
			parts = append(parts, []byte(label), []byte(k), u64be(mm[k]))
		}
	}
	add("type", m.TypesByName)
	add("enum", m.EnumsByName)
	for _, f := range sortedFileKeys(m.EnumsByFile) {
		parts = append(parts, []byte("enumfile"), []byte(f))
		add("enum", m.EnumsByFile[f])
	}
	for _, f := range sortedFileKeys(m.APIsByFile) {
		parts = append(parts, []byte("apifile"), []byte(f))
		add("api", m.APIsByFile[f])
	}
	for _, f := range sortedFileKeys(m.EventsByFile) {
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
		for _, name := range sortedCompKeys(m.ComponentsByFile[f]) {
			c := m.ComponentsByFile[f][name]
			parts = append(parts, []byte("component"), []byte(name), u64be(c.ID))
			for _, pr := range c.Props {
				parts = append(parts, []byte("prop"), []byte(pr.Name), u64be(uint64(pr.ID)))
			}
		}
	}
	return contract.SumParts(parts...)
}

func sortedKeys(m map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedFileKeys(m map[string]map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedCompKeys(m map[string]MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func u64be(v uint64) []byte {
	return []byte{byte(v >> 56), byte(v >> 48), byte(v >> 40), byte(v >> 32),
		byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}
}

// LoadMirror reads the builtin mirror at p exactly once from fsys,
// optionally verifying its SHA-256 against expectedSHA256Hex
// (case-insensitive; empty means no pin check), and parses it.
func LoadMirror(fsys fs.FS, p, expectedSHA256Hex string) (*Mirror, contract.Digest, error) {
	data, err := fs.ReadFile(fsys, source.NormalizePath(p))
	if err != nil {
		return nil, contract.Digest{}, fmt.Errorf("toolchain: read mirror %s: %w", p, err)
	}
	digest := contract.SumSHA256(data)
	if err := checkPin("mirror", p, digest, expectedSHA256Hex); err != nil {
		return nil, contract.Digest{}, err
	}
	m, err := ParseMirror(data)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	return m, digest, nil
}

// LoadLibSources reads every .fcc file directly under dir exactly
// once, in sorted basename order. expectedSHA256 pins are keyed by
// basename and verified when present. Returned files carry local
// IDs 1..n in sorted order and normalized slash paths.
func LoadLibSources(fsys fs.FS, dir string, expectedSHA256 map[string]string) ([]source.File, error) {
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
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, fmt.Errorf("toolchain: read lib %s: %w", p, err)
		}
		digest := contract.SumSHA256(data)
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

func checkPin(kind, p string, digest contract.Digest, expectedSHA256Hex string) error {
	if expectedSHA256Hex == "" {
		return nil
	}
	if !strings.EqualFold(digest.String(), expectedSHA256Hex) {
		return fmt.Errorf("toolchain: %s pin mismatch for %s: got %s want %s", kind, p, digest.String(), expectedSHA256Hex)
	}
	return nil
}
