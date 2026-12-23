package testenv

import (
	"encoding/json"
	"sort"
	"testing"

	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/dialect"
	"craftland/compiler2/internal/source"
	"craftland/compiler2/internal/toolchain"
)

// ManualGeneration builds a synthetic Generation for hermetic tests:
// OB56 descriptor, a mirror carrying every carrier pin plus a few
// props, one StdLibrary source, and a minimal EditorGen snapshot.
// It is shared test infrastructure (bind and emit tests).
func ManualGeneration(t testing.TB) *toolchain.Generation {
	t.Helper()
	desc, err := dialect.DefaultRegistry()
	if err != nil {
		t.Fatal(err)
	}
	d := desc.All()[0]

	pinNames := make([]string, 0, len(d.CarrierPins))
	for name := range d.CarrierPins {
		pinNames = append(pinNames, name)
	}
	sort.Strings(pinNames)
	components := make([]any, 0, len(pinNames)+1)
	for _, name := range pinNames {
		components = append(components, map[string]any{"ID": d.CarrierPins[name], "Name": name, "Props": nil})
	}
	components = append(components, map[string]any{
		"ID": 97, "Name": "Transform",
		"Props": []any{
			map[string]any{"ID": -97000, "Name": "Position"},
			map[string]any{"ID": -97001, "Name": "Rotation"},
		},
	})
	components = append(components, map[string]any{
		"ID": 500, "Name": "Locked",
		"Props": []any{
			map[string]any{"ID": -500000, "Name": "Code"},
		},
	})
	mirrorDoc := map[string]any{
		"FileSpaces": []any{
			map[string]any{
				"Path": "StdLibrary.fcc",
				"Symbol": map[string]any{
					"Components": components,
					"Enums":      []any{},
					"APIs": []any{
						map[string]any{"ID": 1019, "Name": "DispatchEvent"},
					},
					"Events": []any{map[string]any{"ID": 1, "Name": "OnGameStart"}},
				},
			},
		},
	}
	mirrorBytes, err := json.Marshal(mirrorDoc)
	if err != nil {
		t.Fatal(err)
	}
	mirror, err := toolchain.ParseMirror(mirrorBytes)
	if err != nil {
		t.Fatal(err)
	}
	opcodes, err := toolchain.OpcodesForDescriptor(d)
	if err != nil {
		t.Fatal(err)
	}
	codec, err := compwire.New(d.WireSchema)
	if err != nil {
		t.Fatal(err)
	}
	editor := &toolchain.EditorSnapshot{
		Seed:   100741,
		Prefix: []byte{1, 2, 3},
		Reserved: map[uint64]bool{
			100001: true,
		},
		Components: map[toolchain.Site]toolchain.EditorComponent{},
		PropsByID:  map[uint64]toolchain.EditorProperty{},
		Enums:      map[toolchain.Site]toolchain.EditorEnum{},
		Events:     map[toolchain.Site]toolchain.EditorEvent{},
		Graphs: map[toolchain.Site]toolchain.EditorGraph{
			{File: "EditorGenLib.fcc", Name: "Res"}: {
				Site: toolchain.Site{File: "EditorGenLib.fcc", Name: "Res"},
				ID:   "reg-res",
				Props: []toolchain.GraphMember{
					{Name: "UI", ID: "EDITOR_GEN_Resourceui"},
				},
			},
		},
		GraphByID: map[string]toolchain.EditorGraph{},
		Tuples:    map[toolchain.Site]uint64{},
		APIs:      map[toolchain.Site]uint64{},
		Files:     map[string]string{},
		Sources: map[string]*source.File{
			"EditorGenLib.fcc": {
				Path:  "EditorGenLib.fcc",
				Bytes: []byte("component Widget { Order int }\n"),
			},
		},
	}
	editor.GraphByID["reg-res"] = editor.Graphs[toolchain.Site{File: "EditorGenLib.fcc", Name: "Res"}]

	return &toolchain.Generation{
		Descriptor:   d,
		Hashes:       d.Profile.Toolchain,
		ProfileHash:  "profile",
		RegistryHash: mirror.RegistryDigest(),
		Opcodes:      opcodes,
		Codec:        codec,
		Mirror:       mirror,
		Libraries: []*toolchain.LibrarySource{
			{
				Path: "StdLibrary.fcc",
				Bytes: []byte(`define EventID : object
func DispatchEvent(evt EventID, target entity, payload List<object>)
func WaitForMillisecond(ms int)
[platform_client]
func ClientOnly()
component Locked {
  [readonly]
  Code int
}
`),
			},
		},
		Editor:        editor,
		Roles:         d.Profile.Roles,
		RolesByAPIID:  map[uint64]dialect.OperandRole{},
		Seed:          100741,
		EffectiveSeed: 100741,
	}
}
