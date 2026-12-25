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

// ManifestPolicy controls stock-compatibility details that are not part of the
// semantic graph model. Isolated so REA-confirmed rules can be updated in one place.
type ManifestPolicy struct {
	// ScriptRefPasses is how many times the stock compiler records each import ref.
	// Evidence (REA, fccompile_external.exe): HandleImportFileToManifest exists on
	// FCBaseCompiler, FCCompiler, FCPrecompiler and AddScriptRef appends (no dedupe).
	// Live mini oracle (UIDSeed=100017, -g) shows each import repeated 3x in order.
	ScriptRefPasses int
}

func defaultManifestPolicy() ManifestPolicy { return ManifestPolicy{ScriptRefPasses: 1} }
func stockManifestPolicy() ManifestPolicy   { return ManifestPolicy{ScriptRefPasses: 3} }

// buildManifest builds the manifest from built graph results.
func buildManifest(built []buildResult, policy ManifestPolicy, elementEnumValueIDs map[string][]string) *Artifact {
	if policy.ScriptRefPasses <= 0 {
		policy.ScriptRefPasses = 1
	}
	m := Manifest{
		ScriptDepend:        map[string]ScriptDep{},
		ModuleDepend:        []string{},
		ForceExportScripts:  map[string]any{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]any{},
	}
	for k, vals := range elementEnumValueIDs {
		m.ElementEnumValueIDs[k] = vals
	}
	has := false
	modSet := map[string]bool{}
	for _, b := range built {
		if !b.ok || b.graphID == "" || b.graphName == "" {
			continue
		}
		has = true
		src := b.source
		if src == "" { src = "./Assets/" + b.graphName + ".fcg" }
		m.GraphID2Path[b.graphID] = src
		for _, mod := range b.modules {
			if modSet[mod] {
				continue
			}
			modSet[mod] = true
			m.ModuleDepend = append(m.ModuleDepend, mod)
		}
		if len(b.depends) > 0 {
			refs := make([]string, 0, len(b.depends)*policy.ScriptRefPasses)
			for pass := 0; pass < policy.ScriptRefPasses; pass++ {
				refs = append(refs, b.depends...)
			}
			m.ScriptDepend[b.graphID] = ScriptDep{
				Scripts:          refs,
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
