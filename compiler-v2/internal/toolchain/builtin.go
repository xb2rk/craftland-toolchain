package toolchain

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// BuiltinSymbol is a minimal port of v1 loader.BuiltinSymbol (provenance: compiler/internal/loader/builtin.go).
// Debt: only fields needed by v2 are loaded; extend as binding/emit coverage grows.
type BuiltinSymbol struct {
	TypesByName map[string]uint64
	EnumsByName map[string]uint64
	APIsByFile  map[string]map[string]uint64
}

type builtinFile struct {
	Path   string `json:"Path"`
	Symbol struct {
		Components []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"Components"`
		Enums []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"Enums"`
		APIs []struct {
			Name string `json:"Name"`
			ID   uint64 `json:"ID"`
		} `json:"APIs"`
	} `json:"Symbol"`
}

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
		TypesByName: map[string]uint64{},
		EnumsByName: map[string]uint64{},
		APIsByFile:  map[string]map[string]uint64{},
	}
	for _, fs := range doc.FileSpaces {
		base := filepath.Base(fs.Path)
		for _, c := range fs.Symbol.Components {
			if _, dup := bs.TypesByName[c.Name]; !dup {
				bs.TypesByName[c.Name] = c.ID
			}
		}
		for _, e := range fs.Symbol.Enums {
			if old, dup := bs.EnumsByName[e.Name]; !dup {
				bs.EnumsByName[e.Name] = e.ID
			} else if old != e.ID {
				bs.EnumsByName[e.Name] = 0
			}
		}
		if len(fs.Symbol.APIs) > 0 {
			m := map[string]uint64{}
			for _, a := range fs.Symbol.APIs {
				m[a.Name] = a.ID
			}
			bs.APIsByFile[base] = m
		}
	}
	return bs, nil
}
