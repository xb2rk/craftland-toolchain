package model

import "encoding/json"

// Manifest is the JSON shape stock compiler emits as ScriptManifest.json.
//
// Why typed here: the manifest is part of the compiler's external contract.
// Keeping it as a typed struct (not map[string]any) makes field ownership and
// evolution explicit. Field names match stock JSON (wire contract).
//
// Fields whose inner shape is not yet confirmed by fact are kept as
// json.RawMessage so we preserve bytes without guessing structure.
type Manifest struct {
	ScriptDepend        map[string]ScriptDepend   `json:"ScriptDepend"`
	ModuleDepend        []string                  `json:"ModuleDepend"`
	ForceExportScripts  map[string]json.RawMessage `json:"ForceExportScripts"`
	GraphID2Path        map[string]string         `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage `json:"ElementEnumValueIDs"`
}

type ScriptDepend struct {
	Scripts          []string          `json:"Scripts"`
	ComponentItems   json.RawMessage   `json:"ComponentItems"`
	PartialPropItems json.RawMessage   `json:"PartialPropItems"`
	EnumItems        json.RawMessage   `json:"EnumItems"`
	EventItems       json.RawMessage   `json:"EventItems"`
}
