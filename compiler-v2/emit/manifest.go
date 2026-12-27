package emit

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
)

// Manifest mirrors the stock ScriptManifest.json contract (F-M4A-002, IDA
// GenScriptManifest.GenManifestFile = json.MarshalIndent with "  " indent).
type Manifest struct {
	ScriptDepend        map[string]ScriptDepend    `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string]json.RawMessage `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type ScriptDepend struct {
	Scripts          []string                   `json:"Scripts"`
	ComponentItems   json.RawMessage            `json:"ComponentItems"`
	PartialPropItems map[string]json.RawMessage `json:"PartialPropItems"`
	EnumItems        json.RawMessage            `json:"EnumItems"`
	EventItems       json.RawMessage            `json:"EventItems"`
}

// GraphIDFromPath derives the stock-observed graph ID: base64(prefix + path).
// The prefix is an observed external contract (F-M4A-003); its semantic origin
// is UNCLEAR and never used to infer other IDs.
func GraphIDFromPath(path, prefixHex string) string {
	var out []byte
	if prefixHex != "" {
		if b, err := hex.DecodeString(prefixHex); err == nil {
			out = append(out, b...)
		}
	}
	out = append(out, []byte(path)...)
	return base64.StdEncoding.EncodeToString(out)
}

// DepItems carries the optional per-graph dependency rows (V1
// DependencyRow): nil slices encode as JSON null, matching stock for
// graphs that use none of the item kinds.
type DepItems struct {
	Components []uint64
	Enums      []uint64
	Events     []uint64
	Partial    map[string][]uint64
}

// ManifestInput is the full deterministic input to BuildManifestFull.
type ManifestInput struct {
	Graphs       []string
	Deps         map[string][]string // display path -> script refs (display paths, tripled by caller passes)
	Modules      []string
	PrefixHex    string
	Items        map[string]DepItems // display path -> items
	ElementEnums map[string][]string // localType ID -> member value spellings
	ForceExports map[string][]string
}

// BuildManifestFull emits ScriptManifest.json from the full input.
func BuildManifestFull(in ManifestInput) ([]byte, error) {
	graphs, deps, modules, prefixHex := in.Graphs, in.Deps, in.Modules, in.PrefixHex
	m := Manifest{
		ScriptDepend:        map[string]ScriptDepend{},
		ModuleDepend:        append([]string(nil), modules...),
		ForceExportScripts:  map[string]json.RawMessage{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
	if in.ForceExports != nil {
		for k, v := range in.ForceExports {
			b, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			m.ForceExportScripts[k] = b
		}
	}
	for lang, vals := range in.ElementEnums {
		b, err := json.Marshal(vals)
		if err != nil {
			return nil, err
		}
		m.ElementEnumValueIDs[lang] = b
	}
	for _, path := range graphs {
		m.GraphID2Path[GraphIDFromPath(path, prefixHex)] = path
	}
	for path, refs := range deps {
		id := GraphIDFromPath(path, prefixHex)
		targets := make([]string, 0, len(refs))
		for _, ref := range refs {
			targets = append(targets, GraphIDFromPath(ref, prefixHex))
		}
		row := ScriptDepend{
			Scripts:          targets,
			ComponentItems:   json.RawMessage("null"),
			PartialPropItems: map[string]json.RawMessage{},
			EnumItems:        json.RawMessage("null"),
			EventItems:       json.RawMessage("null"),
		}
		if items, ok := in.Items[path]; ok {
			if len(items.Components) > 0 {
				b, err := json.Marshal(items.Components)
				if err != nil {
					return nil, err
				}
				row.ComponentItems = b
			}
			if len(items.Enums) > 0 {
				b, err := json.Marshal(items.Enums)
				if err != nil {
					return nil, err
				}
				row.EnumItems = b
			}
			if len(items.Events) > 0 {
				b, err := json.Marshal(items.Events)
				if err != nil {
					return nil, err
				}
				row.EventItems = b
			}
			for owner, ids := range items.Partial {
				b, err := json.Marshal(ids)
				if err != nil {
					return nil, err
				}
				row.PartialPropItems[owner] = b
			}
		}
		m.ScriptDepend[id] = row
	}
	return json.MarshalIndent(m, "", "  ")
}

// BuildManifest emits the deterministic ScriptManifest.json bytes from graph
// references and dependency edges. Graph IDs are derived from display paths.
func BuildManifest(graphs []string, deps map[string][]string, modules []string, prefixHex string) ([]byte, error) {
	m := Manifest{
		ScriptDepend:        map[string]ScriptDepend{},
		ModuleDepend:        append([]string(nil), modules...),
		ForceExportScripts:  map[string]json.RawMessage{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
	for _, path := range graphs {
		m.GraphID2Path[GraphIDFromPath(path, prefixHex)] = path
	}
	for path, refs := range deps {
		id := GraphIDFromPath(path, prefixHex)
		targets := make([]string, 0, len(refs))
		for _, ref := range refs {
			targets = append(targets, GraphIDFromPath(ref, prefixHex))
		}
		m.ScriptDepend[id] = ScriptDepend{
			Scripts:          targets,
			ComponentItems:   json.RawMessage("null"),
			PartialPropItems: map[string]json.RawMessage{},
			EnumItems:        json.RawMessage("null"),
			EventItems:       json.RawMessage("null"),
		}
	}
	return json.MarshalIndent(m, "", "  ")
}
