package builtin

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func pinnedMirror(t *testing.T) []byte {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	p := filepath.Join(home, ".vscode", "extensions", "craftlandstudio.ffugclanguage-1.12.0", "library", "release", "BuiltinSymbol.json")
	_ = file
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skipf("pinned mirror unavailable: %v", err)
	}
	return b
}

func TestBuiltinIndexFromPinnedMirror(t *testing.T) {
	ix, err := Parse(pinnedMirror(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := ix.ValidateScalars(); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]uint64{
		"object": 0, "bool": 2, "int": 3, "float": 4, "string": 5,
		"Vector3": 6, "Color": 87, "int64": 108, "Vector2": 159,
		"Component": 164, "Property": 180, "EventID": 358, "Type": 1027,
		"List": 19, "Map": 217,
	} {
		got, ok := ix.TypeID(name)
		if !ok || got != want {
			t.Errorf("TypeID(%q) = %d,%v want %d", name, got, ok, want)
		}
	}
	if id, ok := ix.EnumID("VFXType"); !ok || id != 29 {
		t.Fatalf("VFXType = %d,%v want 29", id, ok)
	}
	if v, ok := ix.EnumMember("VFXType", "Sphere"); !ok || v != "UGC_T_34_LY_WS_VFX1" {
		t.Fatalf("VFXType.Sphere = %q,%v", v, ok)
	}
	if id, ok := ix.UniqueAPI("FuncPointInvokeSync"); !ok || id != 55 {
		t.Fatalf("FuncPointInvokeSync = %d,%v want 55", id, ok)
	}
	if id, ok := ix.UniqueAPI("FuncPointInvokeAsync"); !ok || id != 56 {
		t.Fatalf("FuncPointInvokeAsync = %d,%v want 56", id, ok)
	}
	if len(ix.Libraries) != 48 || ix.Libraries[0] != "AI.fcc" {
		t.Fatalf("libraries=%d first=%q", len(ix.Libraries), ix.Libraries[0])
	}
}

func TestBuiltinIndexFailsClosedOnScalarDrift(t *testing.T) {
	base := string(pinnedMirror(t))
	drifted := strings.Replace(base, `"ID": 3, "Name": "int"`, `"ID": 99, "Name": "int"`, 1)
	if drifted == base {
		// Fields may be ordered differently; construct a minimal mirror instead.
		drifted = `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[
			{"ID":0,"Name":"object"},{"ID":2,"Name":"bool"},{"ID":99,"Name":"int"},
			{"ID":4,"Name":"float"},{"ID":5,"Name":"string"}]}}]}`
	}
	driftIx, err := Parse([]byte(drifted))
	if err != nil {
		t.Fatal(err)
	}
	if err := driftIx.ValidateScalars(); err == nil || !strings.Contains(err.Error(), "pinned OB56") {
		t.Fatalf("scalar drift accepted: %v", err)
	}
	missing := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{"Components":[
		{"ID":0,"Name":"object"},{"ID":2,"Name":"bool"}]}}]}`
	missingIx, err := Parse([]byte(missing))
	if err != nil {
		t.Fatal(err)
	}
	if err := missingIx.ValidateScalars(); err == nil || !strings.Contains(err.Error(), "required scalar") {
		t.Fatalf("missing required scalar accepted: %v", err)
	}
}
