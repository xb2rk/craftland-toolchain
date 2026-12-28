package assembly

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

const (
	ManifestFileName = "ScriptManifest.json"
	jsonNull         = "null"
)

type ScriptManifest struct {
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

type DepRow struct {
	Scripts    []string
	Components []uint64
	Enums      []uint64
	Events     []uint64
	Partial    map[uint64][]uint64
}

func (r DepRow) Empty() bool {
	return len(r.Scripts) == 0 && len(r.Components) == 0 && len(r.Enums) == 0 && len(r.Events) == 0 && len(r.Partial) == 0
}

func GraphID(displayPath string, prefix []byte) string {
	buf := make([]byte, 0, len(prefix)+len(displayPath))
	buf = append(buf, prefix...)
	buf = append(buf, displayPath...)
	return base64.StdEncoding.EncodeToString(buf)
}

type ManifestInput struct {
	GraphDisplayPaths    []string
	AssemblyDisplayPaths []string
	Rows                 map[string]DepRow
	Modules              []string
	Prefix               []byte
	ElementEnumValues    map[string][]any
	ForceExports         []string
}

func BuildManifest(in ManifestInput) ([]byte, error) {
	m := ScriptManifest{
		ScriptDepend:        map[string]ScriptDepend{},
		ModuleDepend:        []string{},
		ForceExportScripts:  map[string]json.RawMessage{},
		GraphID2Path:        map[string]string{},
		ElementEnumValueIDs: map[string]json.RawMessage{},
	}
	if len(in.Modules) > 0 {
		// Preserve encounter order (stock evidence S007: [StdLibrary,Math]).
		m.ModuleDepend = compactStrings(append([]string(nil), in.Modules...))
	}
	if m.ModuleDepend == nil {
		m.ModuleDepend = []string{}
	}
	for _, dp := range in.ForceExports {
		gid := GraphID(dp, in.Prefix)
		b, err := json.Marshal([]string{gid})
		if err != nil {
			return nil, err
		}
		m.ForceExportScripts[gid] = b
	}
	elemKeys := make([]string, 0, len(in.ElementEnumValues))
	for k := range in.ElementEnumValues {
		elemKeys = append(elemKeys, k)
	}
	sort.Strings(elemKeys)
	for _, k := range elemKeys {
		vals := append([]any(nil), in.ElementEnumValues[k]...)
		sort.Slice(vals, func(i, j int) bool {
			return fmt.Sprint(vals[i]) < fmt.Sprint(vals[j])
		})
		b, err := json.Marshal(vals)
		if err != nil {
			return nil, err
		}
		m.ElementEnumValueIDs[k] = b
	}
	for _, dp := range in.GraphDisplayPaths {
		m.GraphID2Path[GraphID(dp, in.Prefix)] = dp
	}
	for _, dp := range in.AssemblyDisplayPaths {
		m.GraphID2Path[GraphID(dp, in.Prefix)] = dp
	}
	rowKeys := make([]string, 0, len(in.Rows))
	for k := range in.Rows {
		rowKeys = append(rowKeys, k)
	}
	sort.Strings(rowKeys)
	for _, dp := range rowKeys {
		row := in.Rows[dp]
		if row.Empty() {
			continue
		}
		sd := ScriptDepend{Scripts: compactStrings(sortedStrings(row.Scripts)), ComponentItems: json.RawMessage(jsonNull), PartialPropItems: map[string]json.RawMessage{}, EnumItems: json.RawMessage(jsonNull), EventItems: json.RawMessage(jsonNull)}
		if len(sd.Scripts) == 0 {
			sd.Scripts = nil
		}
		if len(row.Components) > 0 {
			v := append([]uint64(nil), row.Components...)
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
			b, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			sd.ComponentItems = b
		}
		if len(row.Enums) > 0 {
			v := append([]uint64(nil), row.Enums...)
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
			b, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			sd.EnumItems = b
		}
		if len(row.Events) > 0 {
			v := append([]uint64(nil), row.Events...)
			sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
			b, err := json.Marshal(v)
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
			ids := append([]uint64(nil), row.Partial[owner]...)
			sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
			b, err := json.Marshal(ids)
			if err != nil {
				return nil, err
			}
			sd.PartialPropItems[strconv.FormatUint(owner, 10)] = b
		}
		m.ScriptDepend[GraphID(dp, in.Prefix)] = sd
	}
	return json.MarshalIndent(m, "", "  ")
}

func sortedStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}

func compactStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := in[:1:1]
	for i := 1; i < len(in); i++ {
		if in[i] != in[i-1] {
			out = append(out, in[i])
		}
	}
	return out
}
