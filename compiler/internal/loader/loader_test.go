package loader_test

import (
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/loader"
)

func TestLoadBuiltinSymbolMirror(t *testing.T) {
	dir := t.TempDir()
	doc := `{"FileSpaces":[{"Path":"StdLibrary.fcc","Symbol":{` +
		`"Components":[{"Name":"int","ID":3},{"Name":"Color","ID":87}],` +
		`"Enums":[{"Name":"Mode","ID":55}],` +
		`"APIs":[{"Name":"Connect","ID":9001}],` +
		`"Events":[{"Name":"Ping","ID":77}]}}]}`
	path := filepath.Join(dir, "BuiltinSymbol.json")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	bs, err := loader.LoadBuiltinSymbol(path)
	if err != nil {
		t.Fatal(err)
	}
	if bs.TypesByName["int"] != 3 || bs.TypesByName["Color"] != 87 {
		t.Fatalf("types = %v", bs.TypesByName)
	}
	if bs.EnumsByFile["StdLibrary.fcc"]["Mode"] != 55 {
		t.Fatalf("enums = %v", bs.EnumsByFile)
	}
	if id, ok := bs.UniqueAPI("Connect"); !ok || id != 9001 {
		t.Fatalf("UniqueAPI(Connect) = %d, %v", id, ok)
	}
	if _, ok := bs.UniqueAPI("Missing"); ok {
		t.Fatal("UniqueAPI(Missing) ok, want false")
	}
	bs.APIsByFile["Other.fcc"] = map[string]uint64{"Connect": 42}
	if _, ok := bs.UniqueAPI("Connect"); ok {
		t.Fatal("UniqueAPI with disagreeing libraries ok, want false")
	}
}

func TestLoadBuiltinSymbolMissingFile(t *testing.T) {
	if _, err := loader.LoadBuiltinSymbol(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("missing file accepted, want error")
	}
}
