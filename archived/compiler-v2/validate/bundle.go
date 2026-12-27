package validate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
)

// manifestShape mirrors ScriptManifest.json keys for strict decoding.
type manifestShape struct {
	ScriptDepend        map[string]scriptDependShape `json:"ScriptDepend"`
	ModuleDepend        []string                     `json:"ModuleDepend"`
	ForceExportScripts  map[string][]string          `json:"ForceExportScripts"`
	GraphID2Path        map[string]string            `json:"GraphID2Path"`
	ElementEnumValueIDs map[string]json.RawMessage   `json:"ElementEnumValueIDs"`
}

type scriptDependShape struct {
	Scripts          []string            `json:"Scripts"`
	ComponentItems   json.RawMessage     `json:"ComponentItems"`
	PartialPropItems map[string][]uint64 `json:"PartialPropItems"`
	EnumItems        json.RawMessage     `json:"EnumItems"`
	EventItems       json.RawMessage     `json:"EventItems"`
}

// ValidateBundle independently checks a finished bundle: every artifact
// decodes, the manifest links resolve, and graph IDs line up with artifacts.
func ValidateBundle(artifacts []contract.Artifact, lookup *dialect.Lookup) []contract.Diagnostic {
	c := &diag.Collector{}
	fail := func(msg string) {
		_ = c.Add(contract.Diagnostic{Rule: contract.RuleInternalWireSchema, Severity: contract.SeverityError,
			Phase: contract.PhaseValidate, Message: msg})
	}
	if lookup == nil {
		fail("validate: nil dialect lookup")
		return c.Sorted()
	}
	byPath := map[string]contract.Artifact{}
	var manifestBytes []byte
	for _, a := range artifacts {
		byPath[a.Path] = a
		if a.Path == "ScriptManifest.json" {
			manifestBytes = a.Bytes
		}
	}
	if manifestBytes == nil {
		fail("validate: ScriptManifest.json missing")
		return c.Sorted()
	}
	var man manifestShape
	dec := json.NewDecoder(bytes.NewReader(manifestBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&man); err != nil {
		fail("validate: manifest decode: " + err.Error())
		return c.Sorted()
	}
	graphIDs := make([]string, 0, len(man.GraphID2Path))
	for id := range man.GraphID2Path {
		graphIDs = append(graphIDs, id)
	}
	sort.Strings(graphIDs)
	for _, id := range graphIDs {
		if _, ok := byPath[id]; !ok {
			fail("validate: manifest graph " + id + " has no artifact")
		}
	}
	// Stock Scripts lists graph IDs and header assembly IDs (mini manifest:
	// Uses depends on Comp/Alias .fcc), so a target resolves when it is a
	// graph in GraphID2Path or names a shipped artifact (graph or .fccb).
	suffix := lookup.ABI().FCCBSuffix
	resolves := func(target string) bool {
		if _, ok := man.GraphID2Path[target]; ok {
			return true
		}
		if _, ok := byPath[target]; ok {
			return true
		}
		if suffix != "" {
			if _, ok := byPath[target+suffix]; ok {
				return true
			}
		}
		return false
	}
	for key, row := range man.ScriptDepend {
		// Keys are graph IDs (in GraphID2Path) or assembly IDs
		// (header BlobID with a shipped .fccb artifact, stock
		// assembly rows carry import edges only).
		if _, ok := man.GraphID2Path[key]; !ok {
			if _, ok := byPath[key+suffix]; !ok {
				fail("validate: ScriptDepend keyed by unknown graph or assembly " + key)
			}
		}
		for _, target := range row.Scripts {
			if !resolves(target) {
				fail(fmt.Sprintf("validate: ScriptDepend %s target %s does not resolve", key, target))
			}
		}
	}
	for key := range man.ElementEnumValueIDs {
		if _, err := strconv.ParseUint(key, 10, 64); err != nil {
			fail("validate: ElementEnumValueIDs key not numeric: " + key)
		}
	}
	for _, a := range artifacts {
		if a.Kind == contract.ArtifactGraph {
			for _, d := range ValidateGraphBytes(a.Bytes, lookup) {
				_ = c.Add(d)
			}
		}
	}
	return c.Sorted()
}
