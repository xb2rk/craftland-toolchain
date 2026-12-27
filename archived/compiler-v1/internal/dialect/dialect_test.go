package dialect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/generation"
)

func TestProfilesLoadAndMatch(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 || all[0].ID != "ob56-1.14.0" {
		t.Fatalf("unexpected descriptors: %+v", all)
	}
	if !all[0].Features.TupleAssembly || !all[0].Features.EnforcePlatform || !all[0].Features.IndexedUpdate {
		t.Fatalf("feature flags not loaded: %+v", all[0].Features)
	}
	profiles, err := Profiles()
	if err != nil || len(profiles) != len(all) {
		t.Fatalf("Profiles() = %d, %v", len(profiles), err)
	}
	got, err := DescriptorFor(profiles[0])
	if err != nil || got.ID != all[0].ID {
		t.Fatalf("DescriptorFor = %+v, %v", got, err)
	}
	if _, err := DescriptorFor(generation.Compatibility{Toolchain: generation.Toolchain{Compiler: "deadbeef"}}); err == nil {
		t.Fatal("unreviewed profile must fail closed")
	}
}

func TestAllReturnsDefensiveCopy(t *testing.T) {
	a, err := All()
	if err != nil {
		t.Fatal(err)
	}
	a[0].Profile.Roles["Injected"] = generation.OperandRole{Space: "event"}
	b, err := All()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := b[0].Profile.Roles["Injected"]; exists {
		t.Fatal("mutating returned descriptor leaked into package state")
	}
}

func TestLookupImplicitEnum(t *testing.T) {
	d := Descriptor{ImplicitEnumValues: map[string]EnumValue{
		"VFXType.Test": {Name: "Test", Integer: 42},
	}}
	v, ok := LookupImplicitEnum(&d, "VFXType.Test")
	if !ok || v.Integer != 42 {
		t.Fatalf("lookup = %+v, %v", v, ok)
	}
	if _, ok := LookupImplicitEnum(&d, "VFXType.Missing"); ok {
		t.Fatal("missing key must not resolve")
	}
}

func TestReviewedOB56ImplicitEnumValues(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	d, err := DescriptorFor(all[0].Profile)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]EnumValue{
		"VFXType.FrozenGrenade":   {Name: "FrozenGrenade", String: "UGC_T_37_WZY_WS_VFX4", IsString: true, LocalType: 380},
		"VFXType.Thunder":         {Name: "Thunder", String: "WS_VFX_THUNDER", IsString: true, LocalType: 380},
		"ItemIDType.DefaultFist":  {Name: "DefaultFist", Integer: 1, LocalType: 264},
		"ItemIDType.Katana":       {Name: "Katana", Integer: 34, LocalType: 264},
		"CameraType.ThirdPerson":  {Name: "ThirdPerson", Integer: 2, LocalType: 282},
		"BuiltInUIType.ActionHud": {Name: "ActionHud", Integer: 83, LocalType: 1027},
	}
	for key, expected := range want {
		got, ok := LookupImplicitEnum(d, key)
		if !ok {
			t.Fatalf("missing reviewed implicit enum %s", key)
		}
		if got != expected {
			t.Fatalf("%s = %+v, want %+v", key, got, expected)
		}
	}
}

func TestValidateRejectsIncompleteDescriptor(t *testing.T) {
	if err := Validate(Descriptor{}); err == nil {
		t.Fatal("empty descriptor accepted")
	}
}

func TestLoadFileAndSelect(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	alt := cloneDescriptor(all[0])
	alt.ID = "reviewed-alt-1.0"
	path := filepath.Join(t.TempDir(), "profiles-alt.json")
	raw, err := json.Marshal([]Descriptor{alt})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadFile(path)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if got := reg.All(); len(got) != 1 || got[0].ID != alt.ID {
		t.Fatalf("LoadFile registry = %+v", got)
	}
	selected, err := reg.Select(alt.ID)
	if err != nil {
		t.Fatalf("Select known: %v", err)
	}
	if got := selected.All(); len(got) != 1 || got[0].ID != alt.ID {
		t.Fatalf("Select = %+v", got)
	}
	if _, err := reg.Select("missing"); err == nil {
		t.Fatal("Select unknown must fail closed")
	}
	if _, err := LoadFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("LoadFile missing must fail")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"not":"a list"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(bad); err == nil {
		t.Fatal("LoadFile malformed must fail")
	}
	trailing := filepath.Join(t.TempDir(), "trailing.json")
	if err := os.WriteFile(trailing, append(raw, []byte(` []`)...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(trailing); err == nil {
		t.Fatal("LoadFile trailing data must fail")
	}
}
