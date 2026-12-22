// Package loader owns the pinned toolchain library index: the builtin
// symbol mirror (BuiltinSymbol.json), callable signatures read from the
// shipped .fcc libraries, builtin property tables, and their disk-cache
// codec (wave V2-3c-1c, D-047/D-048).
//
// The loader is data-in, data-out: it parses the reviewed toolchain
// files and returns the immutable index. Scalar-pin and intrinsic
// validation stay in the pipeline (the validating wrapper
// loadBuiltinSymbol in internal/compiler), because the carrier pins
// live with the type system. The editor snapshot half of the old
// loader surface stays in internal/compiler until V2-3e, when the enum
// carrier decoding it depends on moves below it.
package loader

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"craftland/compiler/internal/syntax"
)

// BuiltinSymbol is the parsed toolchain library index: type/API/event
// IDs from the mirror plus callable signatures and property tables
// read from the shipped library sources. It is immutable after load
// (the pipeline caches it per toolchain content hashes).
type BuiltinSymbol struct {
	TypesByName      map[string]uint64
	EnumsByName      map[string]uint64
	EnumsByFile      map[string]map[string]uint64
	APIsByFile       map[string]map[string]uint64 // basename(.fcc) -> api name -> ID
	EventsByFile     map[string]map[string]uint64
	Callables        map[string][]Callable
	Libraries        map[string]bool
	Components       map[string]bool
	ComponentBases   map[string][]string
	Listeners        map[string][]ListenerSignature
	NominalBases     map[string]string
	ComponentMirror  map[string]map[string]BuiltinComponent
	Properties       map[string][]BuiltinProperty
	PropertyNames    map[uint64]string
	DeclarationFiles map[string]*syntax.FileIndex
}

// BuiltinComponent is one mirror component entry with its property IDs.
type BuiltinComponent struct {
	Name  string
	ID    uint64
	Props []struct {
		Name string
		ID   int64
	}
}

type builtinFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []BuiltinComponent `json:"Components"`
		Enums      []struct {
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

// LoadBuiltinSymbol parses the BuiltinSymbol.json mirror at path into
// the ID tables. It deliberately performs no scalar/intrinsic pin
// validation: the pipeline wrapper validates on every load (see the
// package doc).
func LoadBuiltinSymbol(path string) (*BuiltinSymbol, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		FileSpaces []builtinFile `json:"FileSpaces"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	bs := &BuiltinSymbol{
		TypesByName:     map[string]uint64{},
		EnumsByName:     map[string]uint64{},
		EnumsByFile:     map[string]map[string]uint64{},
		APIsByFile:      map[string]map[string]uint64{},
		EventsByFile:    map[string]map[string]uint64{},
		ComponentMirror: map[string]map[string]BuiltinComponent{},
	}
	for _, fs := range doc.FileSpaces {
		base := filepath.Base(fs.Path)
		components := bs.ComponentMirror[base]
		if components == nil {
			components = map[string]BuiltinComponent{}
			bs.ComponentMirror[base] = components
		}
		for _, c := range fs.Symbol.Components {
			if _, dup := bs.TypesByName[c.Name]; !dup {
				bs.TypesByName[c.Name] = c.ID
			}
			if _, duplicate := components[c.Name]; duplicate {
				return nil, fmt.Errorf("duplicate component %q in builtin library %s", c.Name, base)
			}
			components[c.Name] = c
		}
		for _, e := range fs.Symbol.Enums {
			if bs.EnumsByFile[base] == nil {
				bs.EnumsByFile[base] = map[string]uint64{}
			}
			if old, dup := bs.EnumsByFile[base][e.Name]; dup && old != e.ID {
				return nil, fmt.Errorf("ambiguous enum %q in builtin library %s", e.Name, base)
			}
			bs.EnumsByFile[base][e.Name] = e.ID
			if old, dup := bs.EnumsByName[e.Name]; !dup {
				bs.EnumsByName[e.Name] = e.ID
			} else if old != e.ID {
				bs.EnumsByName[e.Name] = 0
			}
		}
		if len(fs.Symbol.APIs) > 0 {
			m, exists := bs.APIsByFile[base]
			if exists {
				return nil, fmt.Errorf("duplicate builtin API library basename %q", base)
			}
			m = map[string]uint64{}
			ambiguous := map[string]bool{}
			for _, a := range fs.Symbol.APIs {
				if old, dup := m[a.Name]; dup && old != a.ID {
					ambiguous[a.Name] = true
				}
				if !ambiguous[a.Name] {
					m[a.Name] = a.ID
				} else {
					delete(m, a.Name)
				}
			}
			bs.APIsByFile[base] = m
		}
		if len(fs.Symbol.Events) > 0 {
			m := map[string]uint64{}
			for _, e := range fs.Symbol.Events {
				m[e.Name] = e.ID
			}
			bs.EventsByFile[base] = m
		}
	}
	return bs, nil
}

// UniqueAPI returns the API ID for name when every library file agrees
// on it (or only one file declares it).
func (bs *BuiltinSymbol) UniqueAPI(name string) (uint64, bool) {
	var seen uint64
	for _, list := range bs.APIsByFile {
		if id := list[name]; id != 0 {
			if seen != 0 && seen != id {
				return 0, false
			}
			seen = id
		}
	}
	return seen, seen != 0
}
