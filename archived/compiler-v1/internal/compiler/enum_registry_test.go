package compiler

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"craftland/compiler/internal/bind"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/generation"
)

// Reconstruct the offline payload by joining module, enum and member. The
// production compiler continues to use the reviewed, pinned profile.
func TestParityBuiltinEnumRegistryWithReviewedProfile(t *testing.T) {
	exe, dir := testToolchain(t)
	toolchain, _, raw, err := generation.ReadToolchain(exe)
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := dialect.All()
	if err != nil {
		t.Fatal(err)
	}
	profile := slices.IndexFunc(profiles, func(d dialect.Descriptor) bool { return d.Profile.Toolchain == toolchain })
	if profile < 0 {
		t.Skip("no embedded profile for this toolchain")
	}
	bs, err := parseBuiltinIndex(dir)
	if err != nil {
		t.Fatal(err)
	}
	var mirror struct {
		FileSpaces []struct {
			Path   string
			Symbol struct {
				Enums []struct {
					Name  string
					Items []struct {
						Name  string
						Value json.RawMessage
					}
				}
			}
		}
	}
	if err := json.Unmarshal(raw, &mirror); err != nil {
		t.Fatal(err)
	}
	r := bind.NewDeclarationRegistry(nil, bs, nil)
	extracted := map[string]dialect.EnumValue{}
	for _, space := range mirror.FileSpaces {
		file := filepath.Base(space.Path)
		for _, en := range space.Symbol.Enums {
			d, ok := r.External(file, bind.BuiltinDeclaration, "enum", en.Name, false)
			if !ok || d.ElementType == "" {
				continue
			}
			carrier := bs.TypesByName[d.ElementType]
			if carrier == 0 {
				t.Fatalf("%s %s has no carrier ID for %s", file, en.Name, d.ElementType)
			}
			members := r.MembersOf(d)
			for _, item := range en.Items {
				fields := members[bind.DeclarationKey{Kind: "enum-member", Name: item.Name}]
				if len(fields) != 1 || fields[0].InitText != "" {
					continue
				}
				key := en.Name + "." + item.Name
				v := dialect.EnumValue{Name: item.Name, LocalType: carrier}
				switch {
				case len(item.Value) == 0 || string(item.Value) == "null":
					t.Fatalf("%s %s has no mirror payload", file, key)
				case item.Value[0] == '"':
					v.IsString = true
					if err := json.Unmarshal(item.Value, &v.String); err != nil {
						t.Fatal(err)
					}
				default:
					if err := json.Unmarshal(item.Value, &v.Integer); err != nil {
						t.Fatalf("%s %s: %v", file, key, err)
					}
				}
				if old, exists := extracted[key]; exists && old != v {
					t.Fatalf("%s has conflicting module payloads: %+v and %+v", key, old, v)
				}
				extracted[key] = v
			}
		}
	}
	if out := os.Getenv("FC_TEST_ENUM_REGISTRY_OUT"); out != "" {
		data, err := json.MarshalIndent(extracted, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reviewed := profiles[profile].ImplicitEnumValues
	if !maps.Equal(extracted, reviewed) {
		for _, key := range slices.Sorted(maps.Keys(reviewed)) {
			if got, want := extracted[key], reviewed[key]; got != want {
				t.Fatalf("%s extracted %+v, reviewed %+v", key, got, want)
			}
		}
		t.Fatalf("%d extracted entries, %d reviewed entries", len(extracted), len(reviewed))
	}
	t.Logf("verified %d reviewed builtin enum values", len(extracted))
}
