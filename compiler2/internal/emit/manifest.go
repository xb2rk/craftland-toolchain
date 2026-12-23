package emit

import "encoding/json"

// Manifest is the Studio-visible ScriptManifest.json document.
// V4.1 emits the skeleton (graph inventory only); dependency rows
// are filled from bind Facts in V4.4. Empty collections render as
// {} / [] — never null — matching stock's always-present tables.
type manifest struct {
	ScriptDepend        map[string]manifestRow     `json:"ScriptDepend"`
	ModuleDepend        []string                   `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string          `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type manifestRow struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   []uint64            `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        []uint64            `json:"EnumItems"`
	EventItems       []uint64            `json:"EventItems"`
}

// Manifest renders the manifest skeleton for a graph inventory
// (blob ID -> display path). Output is deterministic: encoding/json
// sorts map keys, and a trailing newline matches stock files.
func Manifest(graphID2Path map[string]string) ([]byte, error) {
	doc := manifest{
		ScriptDepend:        map[string]manifestRow{},
		ModuleDepend:        []string{},
		ForceExportScripts:  map[string][]string{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
	for id, path := range graphID2Path {
		doc.GraphID2Path[id] = path
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
