package emit

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strconv"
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

// DepRow is one final ScriptDepend row, already in wire order:
// Scripts are final BlobIDs (graph rows carry stock pass-major
// triples, assembly rows single sorted edges). Nil slices encode as
// JSON null, matching stock for graphs that use none of the kinds.
type DepRow struct {
	Scripts    []string
	Components []uint64
	Enums      []uint64
	Events     []uint64
	Partial    map[uint64][]uint64
}

func (r DepRow) empty() bool {
	return len(r.Scripts) == 0 && len(r.Components) == 0 && len(r.Enums) == 0 &&
		len(r.Events) == 0 && len(r.Partial) == 0
}

// ManifestInput is the full deterministic input to BuildManifestFull.
type ManifestInput struct {
	Graphs []string
	Rows   map[string]DepRow // display path -> final row (graphs and assemblies)
	// Modules are sorted by the builder; nil stays JSON null when empty.
	Modules      []string
	PrefixHex    string
	ElementEnums map[string][]string // localType ID -> member value spellings
	// ForceExports lists display paths of static graphs with event
	// listeners (V1 needsForceExport); encoded as GraphID -> [GraphID].
	ForceExports []string
}

// BuildManifestFull emits ScriptManifest.json from final dependency
// rows derived by DeriveDependencyRows. Rows whose every field is
// empty are omitted (nil-based presence, V1 bundle.go:518).
func BuildManifestFull(in ManifestInput) ([]byte, error) {
	m := Manifest{
		ScriptDepend:        map[string]ScriptDepend{},
		ForceExportScripts:  map[string]json.RawMessage{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
	if len(in.Modules) > 0 {
		m.ModuleDepend = append([]string(nil), in.Modules...)
		sort.Strings(m.ModuleDepend)
	}
	for _, path := range in.ForceExports {
		gid := GraphIDFromPath(path, in.PrefixHex)
		b, err := json.Marshal([]string{gid})
		if err != nil {
			return nil, err
		}
		m.ForceExportScripts[gid] = b
	}
	for lang, vals := range in.ElementEnums {
		b, err := json.Marshal(vals)
		if err != nil {
			return nil, err
		}
		m.ElementEnumValueIDs[lang] = b
	}
	for _, path := range in.Graphs {
		m.GraphID2Path[GraphIDFromPath(path, in.PrefixHex)] = path
	}
	paths := make([]string, 0, len(in.Rows))
	for path := range in.Rows {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		row := in.Rows[path]
		if row.empty() {
			continue
		}
		sd := ScriptDepend{
			Scripts:          row.Scripts,
			ComponentItems:   json.RawMessage("null"),
			PartialPropItems: map[string]json.RawMessage{},
			EnumItems:        json.RawMessage("null"),
			EventItems:       json.RawMessage("null"),
		}
		if len(row.Components) > 0 {
			b, err := json.Marshal(row.Components)
			if err != nil {
				return nil, err
			}
			sd.ComponentItems = b
		}
		if len(row.Enums) > 0 {
			b, err := json.Marshal(row.Enums)
			if err != nil {
				return nil, err
			}
			sd.EnumItems = b
		}
		if len(row.Events) > 0 {
			b, err := json.Marshal(row.Events)
			if err != nil {
				return nil, err
			}
			sd.EventItems = b
		}
		owners := make([]uint64, 0, len(row.Partial))
		for owner := range row.Partial {
			owners = append(owners, owner)
		}
		sort.Slice(owners, func(i, j int) bool { return owners[i] < owners[j] })
		for _, owner := range owners {
			b, err := json.Marshal(row.Partial[owner])
			if err != nil {
				return nil, err
			}
			sd.PartialPropItems[strconv.FormatUint(owner, 10)] = b
		}
		m.ScriptDepend[GraphIDFromPath(path, in.PrefixHex)] = sd
	}
	return json.MarshalIndent(m, "", "  ")
}
