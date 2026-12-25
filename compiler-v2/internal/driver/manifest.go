package driver

import "sort"

// Manifest is the stock-shaped ScriptManifest.json payload.
// Kept as an explicit struct (not ad-hoc map) so fields/order are stable and
// dependency policy can be changed in one place.
type Manifest struct {
	ScriptDepend        map[string]ScriptDep  `json:"ScriptDepend"`
	ModuleDepend        []string              `json:"ModuleDepend"`
	ForceExportScripts  map[string]any        `json:"ForceExportScripts"`
	GraphID2Path        map[string]string     `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]any        `json:"ElementEnumValueIDs"`
}

type ScriptDep struct {
	Scripts          []string       `json:"Scripts"`
	ComponentItems   []any          `json:"ComponentItems"`
	PartialPropItems map[string]any `json:"PartialPropItems"`
	EnumItems        []any          `json:"EnumItems"`
	EventItems       []any          `json:"EventItems"`
}

// buildManifest builds the manifest from built graph results.
// Dependency policy is isolated here (stock parity: per-use ref counting TBD by REA).
func buildManifest(built []buildResult) *Artifact {
	m := Manifest{
		ScriptDepend:        map[string]ScriptDep{},
		ModuleDepend:        []string{},
		ForceExportScripts:  map[string]any{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]any{},
	}
	has := false
	modSet := map[string]bool{}
	for _, b := range built {
		if !b.ok || b.graphID == "" || b.graphName == "" {
			continue
		}
		has = true
		m.GraphID2Path[b.graphID] = "./Assets/" + b.graphName + ".fcg"
		for _, mod := range b.modules {
			if modSet[mod] { continue }
			modSet[mod] = true
			m.ModuleDepend = append(m.ModuleDepend, mod)
		}
		if len(b.depends) > 0 {
			m.ScriptDepend[b.graphID] = ScriptDep{
				Scripts:          append([]string{}, b.depends...),
				ComponentItems:   nil,
				PartialPropItems: map[string]any{},
				EnumItems:        nil,
				EventItems:       nil,
			}
		}
	}
	if !has {
		return nil
	}
	sort.Strings(m.ModuleDepend)
	bs, err := jsonMarshal(m)
	if err != nil {
		return nil
	}
	return &Artifact{Name: "ScriptManifest.json", Bytes: bs}
}

func jsonMarshal(v any) ([]byte, error) {
	return _jsonMarshal(v)
}
