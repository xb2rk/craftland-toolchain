package builtin

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
)

// Pinned OB56 1.14.0 scalar IDs (BuiltinSymbol StdLibrary.fcc Components).
// These are the expected ABI constants used to validate the mirror on load;
// actual runtime IDs always come from TypesByName, never from these constants.
const (
	ScalarObject   = 0
	ScalarBool     = 2
	ScalarInt      = 3
	ScalarFloat    = 4
	ScalarString   = 5
	ScalarVector3  = 6
	ScalarColor    = 87
	ScalarInt64    = 108
	ScalarVector2  = 159
	ComponentBase  = 164
	ScalarProperty = 180
	ScalarEventID  = 358
	ScalarType     = 1027
)

type pinnedScalar struct {
	Name     string
	ID       uint64
	Required bool
}

// scalarPins locks the ABI values that must not drift in a pinned mirror.
// Optional entries may be absent in minimal hermetic fixtures but must match
// when present (V1 emit/validate.go:52-64 parity).
var scalarPins = []pinnedScalar{
	{"object", ScalarObject, true},
	{"bool", ScalarBool, true},
	{"int", ScalarInt, true},
	{"float", ScalarFloat, true},
	{"string", ScalarString, true},
	{"int64", ScalarInt64, false},
	{"Color", ScalarColor, false},
	{"Vector2", ScalarVector2, false},
	{"Vector3", ScalarVector3, false},
	{"Component", ComponentBase, false},
	{"Property", ScalarProperty, false},
	{"EventID", ScalarEventID, false},
	{"Type", ScalarType, false},
}

// EnumItem is one implicit element-enum member value from the mirror.
type EnumItem struct {
	Name  string
	Value string
}

// Index is the immutable parsed mirror. Maps are owned by the index and must
// never be mutated after Parse returns.
type Index struct {
	TypesByName  map[string]uint64
	EnumsByName  map[string]uint64
	EnumItems    map[string]map[string]string // enum name -> member -> string value
	APIsByFile   map[string]map[string]uint64 // basename(.fcc) -> name -> ID
	EventsByFile map[string]map[string]uint64
	Libraries    []string // sorted library basenames carrying symbols
}

type mirrorDoc struct {
	FileSpaces []struct {
		Path   string `json:"Path"`
		Symbol struct {
			Components []struct {
				ID   uint64 `json:"ID"`
				Name string `json:"Name"`
			} `json:"Components"`
			Enums []struct {
				ID    uint64            `json:"ID"`
				Name  string            `json:"Name"`
				Items []json.RawMessage `json:"Items"`
			} `json:"Enums"`
			APIs []struct {
				ID   uint64 `json:"ID"`
				Name string `json:"Name"`
			} `json:"APIs"`
			Events []struct {
				ID   uint64 `json:"ID"`
				Name string `json:"Name"`
			} `json:"Events"`
		} `json:"Symbol"`
	} `json:"FileSpaces"`
}

// Parse decodes mirror bytes, builds the typed index and validates scalar pins
// fail-closed. Ambiguous duplicate names across libraries are dropped/cleared
// rather than guessed (V1 loader/builtin.go:118-171 parity).
func Parse(data []byte) (*Index, error) {
	var doc mirrorDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("builtin: decode mirror: %w", err)
	}
	ix := &Index{
		TypesByName:  map[string]uint64{},
		EnumsByName:  map[string]uint64{},
		EnumItems:    map[string]map[string]string{},
		APIsByFile:   map[string]map[string]uint64{},
		EventsByFile: map[string]map[string]uint64{},
	}
	libSet := map[string]bool{}
	for _, fs := range doc.FileSpaces {
		base := path.Base(fs.Path)
		for _, c := range fs.Symbol.Components {
			if c.Name == "" {
				return nil, fmt.Errorf("builtin: unnamed component in %s", base)
			}
			if _, exists := ix.TypesByName[c.Name]; !exists {
				ix.TypesByName[c.Name] = c.ID
			}
			libSet[base] = true
		}
		for _, e := range fs.Symbol.Enums {
			if e.Name == "" {
				return nil, fmt.Errorf("builtin: unnamed enum in %s", base)
			}
			if old, exists := ix.EnumsByName[e.Name]; !exists {
				ix.EnumsByName[e.Name] = e.ID
			} else if old != e.ID {
				ix.EnumsByName[e.Name] = 0 // ambiguous across libraries
			}
			if ix.EnumItems[e.Name] == nil {
				ix.EnumItems[e.Name] = map[string]string{}
			}
			for _, raw := range e.Items {
				var it EnumItem
				if err := json.Unmarshal(raw, &it); err != nil {
					// Some mirror enums carry numeric item values; ignore opaque
					// numeric items here (element-enum string witnesses only).
					continue
				}
				if it.Name != "" {
					ix.EnumItems[e.Name][it.Name] = it.Value
				}
			}
			libSet[base] = true
		}
		if len(fs.Symbol.APIs) > 0 {
			if ix.APIsByFile[base] != nil {
				return nil, fmt.Errorf("builtin: duplicate API library %q", base)
			}
			m := map[string]uint64{}
			ambiguous := map[string]bool{}
			for _, a := range fs.Symbol.APIs {
				if old, dup := m[a.Name]; dup && old != a.ID {
					ambiguous[a.Name] = true
				}
				if ambiguous[a.Name] {
					delete(m, a.Name)
				} else {
					m[a.Name] = a.ID
				}
			}
			ix.APIsByFile[base] = m
			libSet[base] = true
		}
		if len(fs.Symbol.Events) > 0 {
			m := map[string]uint64{}
			for _, e := range fs.Symbol.Events {
				m[e.Name] = e.ID
			}
			ix.EventsByFile[base] = m
			libSet[base] = true
		}
	}
	for lib := range libSet {
		ix.Libraries = append(ix.Libraries, lib)
	}
	sort.Strings(ix.Libraries)
	return ix, nil
}

// ValidateScalars checks pinned scalar ABI IDs against the parsed mirror and
// fails closed on any drift; optional pins are checked only when present.
func (ix *Index) ValidateScalars() error {
	if ix == nil {
		return fmt.Errorf("builtin: nil index")
	}
	for _, p := range scalarPins {
		id, ok := ix.TypesByName[p.Name]
		if !ok {
			if p.Required {
				return fmt.Errorf("builtin: required scalar %q missing from pinned mirror", p.Name)
			}
			continue
		}
		if id != p.ID {
			return fmt.Errorf("builtin: scalar %q id=%d, want pinned OB56 id=%d", p.Name, id, p.ID)
		}
	}
	return nil
}

// TypeID returns the mirror ID of a builtin type name.
func (ix *Index) TypeID(name string) (uint64, bool) {
	if ix == nil {
		return 0, false
	}
	id, ok := ix.TypesByName[name]
	return id, ok // object is a valid pinned ID with value 0
}

// EnumID returns the mirror ID of an enum when unambiguous across libraries.
func (ix *Index) EnumID(name string) (uint64, bool) {
	if ix == nil {
		return 0, false
	}
	id, ok := ix.EnumsByName[name]
	return id, ok && id != 0
}

// EnumMember returns the implicit string value of enum.member.
func (ix *Index) EnumMember(enum, member string) (string, bool) {
	if ix == nil {
		return "", false
	}
	v, ok := ix.EnumItems[enum][member]
	return v, ok
}

// UniqueAPI returns an API ID only when every library file agrees on it.
func (ix *Index) UniqueAPI(name string) (uint64, bool) {
	if ix == nil {
		return 0, false
	}
	var seen uint64
	for _, apis := range ix.APIsByFile {
		if id := apis[name]; id != 0 {
			if seen != 0 && seen != id {
				return 0, false
			}
			seen = id
		}
	}
	return seen, seen != 0
}
