package toolchain

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/source"
)

// EditorEnumItem is one snapshot enum member with its raw JSON
// value (string/number as written in EditorGenSymbol.json).
type EditorEnumItem struct {
	Name  string
	Value json.RawMessage
}

// EditorEnum is one snapshot enum declaration. ID is signed:
// editor enum IDs may be negative in the snapshot.
type EditorEnum struct {
	Name  string
	ID    int64
	Items []EditorEnumItem
}

// EditorMirror is the parsed EditorGenSymbol.json snapshot: editor
// components (with props), enums (with item values), and event IDs
// per generated file. It is the editor-tier counterpart of Mirror
// (V1 loader.EditorSnapshot subset needed by sema).
type EditorMirror struct {
	ComponentsByFile map[string]map[string]MirrorComponent
	EnumsByFile      map[string]map[string]EditorEnum
	EventsByFile     map[string]map[string]uint64
}

type editorMirrorDoc struct {
	FileSpaces []struct {
		Path   string `json:"Path"`
		Symbol struct {
			Components []struct {
				Name  string `json:"Name"`
				ID    uint64 `json:"ID"`
				Props []struct {
					Name string `json:"Name"`
					ID   int64  `json:"ID"`
				} `json:"Props"`
			} `json:"Components"`
			Enums []struct {
				Name  string `json:"Name"`
				ID    int64  `json:"ID"`
				Items []struct {
					Name  string          `json:"Name"`
					Value json.RawMessage `json:"Value"`
				} `json:"Items"`
			} `json:"Enums"`
			Events []struct {
				Name string `json:"Name"`
				ID   int64  `json:"ID"`
			} `json:"Events"`
		} `json:"Symbol"`
	} `json:"FileSpaces"`
}

// ParseEditorMirror parses EditorGenSymbol.json bytes.
func ParseEditorMirror(data []byte) (*EditorMirror, error) {
	var doc editorMirrorDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse editor mirror: %w", err)
	}
	m := &EditorMirror{
		ComponentsByFile: map[string]map[string]MirrorComponent{},
		EnumsByFile:      map[string]map[string]EditorEnum{},
		EventsByFile:     map[string]map[string]uint64{},
	}
	for _, f := range doc.FileSpaces {
		base := path.Base(f.Path)
		if len(f.Symbol.Components) > 0 {
			comps := map[string]MirrorComponent{}
			for _, c := range f.Symbol.Components {
				if c.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed editor component in %s", base)
				}
				mc := MirrorComponent{Name: c.Name, ID: c.ID}
				for _, pr := range c.Props {
					mc.Props = append(mc.Props, MirrorProp{Name: pr.Name, ID: pr.ID})
				}
				comps[c.Name] = mc
			}
			m.ComponentsByFile[base] = comps
		}
		if len(f.Symbol.Enums) > 0 {
			enums := map[string]EditorEnum{}
			for _, e := range f.Symbol.Enums {
				if e.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed editor enum in %s", base)
				}
				ee := EditorEnum{Name: e.Name, ID: e.ID}
				for _, it := range e.Items {
					ee.Items = append(ee.Items, EditorEnumItem{Name: it.Name, Value: it.Value})
				}
				enums[e.Name] = ee
			}
			m.EnumsByFile[base] = enums
		}
		if len(f.Symbol.Events) > 0 {
			events := map[string]uint64{}
			for _, e := range f.Symbol.Events {
				if e.Name == "" {
					return nil, fmt.Errorf("toolchain: unnamed editor event in %s", base)
				}
				events[e.Name] = uint64(e.ID)
			}
			m.EventsByFile[base] = events
		}
	}
	return m, nil
}

// Digest is a deterministic digest of the editor mirror tables.
func (m *EditorMirror) Digest() contract.Digest {
	if m == nil {
		return contract.Digest{}
	}
	var parts [][]byte
	for _, f := range sortedEditorFiles(m.ComponentsByFile) {
		for _, name := range sortedEditorCompKeys(m.ComponentsByFile[f]) {
			c := m.ComponentsByFile[f][name]
			parts = append(parts, []byte("ecomp"), []byte(f), []byte(name), u64be(c.ID))
			for _, pr := range c.Props {
				parts = append(parts, []byte("eprop"), []byte(pr.Name), u64be(uint64(pr.ID)))
			}
		}
	}
	for _, f := range sortedEditorEnumFiles(m.EnumsByFile) {
		for _, name := range sortedEditorEnumKeys(m.EnumsByFile[f]) {
			e := m.EnumsByFile[f][name]
			parts = append(parts, []byte("eenum"), []byte(f), []byte(name), u64be(uint64(e.ID)))
			for _, it := range e.Items {
				parts = append(parts, []byte("eitem"), []byte(it.Name), []byte(it.Value))
			}
		}
	}
	for _, f := range sortedEditorEventFiles(m.EventsByFile) {
		for _, name := range sortedKeys(m.EventsByFile[f]) {
			parts = append(parts, []byte("eevent"), []byte(f), []byte(name), u64be(m.EventsByFile[f][name]))
		}
	}
	return contract.SumParts(parts...)
}

func sortedEditorFiles(m map[string]map[string]MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorCompKeys(m map[string]MirrorComponent) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorEnumFiles(m map[string]map[string]EditorEnum) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorEnumKeys(m map[string]EditorEnum) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sortedEditorEventFiles(m map[string]map[string]uint64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// LoadEditorMirror reads EditorGenSymbol.json at p exactly once,
// optionally verifying its SHA-256 pin, and parses it.
func LoadEditorMirror(fsys fs.FS, p, expectedSHA256Hex string) (*EditorMirror, contract.Digest, error) {
	data, err := fs.ReadFile(fsys, source.NormalizePath(p))
	if err != nil {
		return nil, contract.Digest{}, fmt.Errorf("toolchain: read editor mirror %s: %w", p, err)
	}
	digest := contract.SumSHA256(data)
	if err := checkPin("editor mirror", p, digest, expectedSHA256Hex); err != nil {
		return nil, contract.Digest{}, err
	}
	m, err := ParseEditorMirror(data)
	if err != nil {
		return nil, contract.Digest{}, err
	}
	return m, digest, nil
}
