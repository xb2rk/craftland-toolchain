package compiler

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/bind"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/emit"
	"craftland/compiler/internal/loader"
)

func TestParserAndIndexSynthetic(t *testing.T) {
	assets := filepath.Join(fixtureRoot(t, "mini"), "Assets")
	idx, err := buildProjectIndex(assets, true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	lib := idx.Files["Lib.fcg"]
	if lib == nil || len(lib.Decls) != 1 || lib.Decls[0].Name != "Lib" {
		t.Fatalf("Lib decls = %+v", lib)
	}
	var names []string
	for _, m := range lib.Decls[0].Members {
		names = append(names, m.Kind+":"+m.Name)
	}
	if got := strings.Join(names, ","); got != "field:Count,func:GetCount,func:SetCount" {
		t.Fatalf("Lib members = %s", got)
	}
	mainFile := idx.Files["Main.fcg"]
	if mainFile == nil {
		t.Fatal("missing Main.fcg")
	}
	var hasGet, hasSet bool
	for _, chain := range mainFile.RefChains {
		switch chain {
		case "Lib.GetCount":
			hasGet = true
		case "Lib.SetCount":
			hasSet = true
		}
	}
	if !hasGet || !hasSet {
		t.Fatalf("Main ref chains = %v", mainFile.RefChains)
	}
	// Parser helpers expose token positions without package-global state.
	data := mustReadFile(t, filepath.Join(assets, "Lib.fcg"))
	root, toks, errs := parsePositioned(string(data))
	if errs != 0 || root == nil || len(toks) == 0 {
		t.Fatalf("parsePositioned = root=%v toks=%d errs=%d", root != nil, len(toks), errs)
	}
	if root.FirstToken() == nil {
		t.Fatal("FirstToken returned nil")
	}
}

func TestAllocatorDeterministic(t *testing.T) {
	assets := filepath.Join(fixtureRoot(t, "mini"), "Assets")
	idx, err := buildProjectIndex(assets, true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	a := alloc.Allocate(allocIndexOf(idx), 100010)
	b := alloc.Allocate(allocIndexOf(idx), 100010)
	if !reflect.DeepEqual(a.Order, b.Order) {
		t.Fatalf("allocation order nondeterministic:\n%v\n%v", a.Order, b.Order)
	}
	if a.SeedEff != 100010 {
		t.Fatalf("seedEff = %d", a.SeedEff)
	}
	clamped := alloc.Allocate(allocIndexOf(idx), 42)
	if clamped.SeedEff != 100000 {
		t.Fatalf("clamped seedEff = %d", clamped.SeedEff)
	}
	if !reflect.DeepEqual(a.Types, b.Types) || !reflect.DeepEqual(a.Props, b.Props) || !reflect.DeepEqual(a.Events, b.Events) {
		t.Fatalf("stable allocation changed:\n%+v\n%+v", a, b)
	}
	seen := map[uint64]string{}
	for name, id := range clamped.Types {
		if id <= clamped.SeedEff || id > alloc.StableMaxID {
			t.Fatalf("type %s id %d outside (%d, 2^53-1]", name, id, clamped.SeedEff)
		}
		if old := seen[id]; old != "" {
			t.Fatalf("id %d collision between %s and %s", id, old, name)
		}
		seen[id] = "type:" + name
	}
	for name, id := range clamped.Props {
		if id <= clamped.SeedEff || id > alloc.StableMaxID {
			t.Fatalf("prop %s id %d outside (%d, 2^53-1]", name, id, clamped.SeedEff)
		}
		if old := seen[id]; old != "" {
			t.Fatalf("id %d collision between %s and %s", id, old, name)
		}
		seen[id] = "prop:" + name
	}
	if len(a.Types) != 2 {
		t.Fatalf("types = %v", a.Types)
	}
	if len(a.Props) != 2 {
		t.Fatalf("props = %v", a.Props)
	}
	if len(a.Events) != 0 {
		t.Fatalf("events = %v", a.Events)
	}
	if _, ok := a.Props["Lib.Count"]; ok {
		t.Fatalf("graph local Lib.Count must not be a prop: %v", a.Props)
	}
	if _, ok := a.Props["Widget.Value"]; !ok {
		t.Fatalf("missing Widget.Value in %v", a.Props)
	}
}

func TestEmitAssemblySynthetic(t *testing.T) {
	assets := filepath.Join(fixtureRoot(t, "mini"), "Assets")
	idx, err := buildProjectIndex(assets, true, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx := &emit.EmitCtx{
		File: "Comp.fcc", Idx: bindIndexOf(idx), Alloc: alloc.Allocate(allocIndexOf(idx), 100010), Unresolved: map[string]bool{},
		BS: &loader.BuiltinSymbol{TypesByName: map[string]uint64{"int": 3, "string": 5}},
	}
	asm := emit.EmitAssemblyForFile(idx.Files["Comp.fcc"], ctx)
	if asm == nil || wire.MsgStr(asm, 5) != "./Assets/Comp.fcc" || len(ctx.Unresolved) != 0 {
		t.Fatalf("invalid assembly or unresolved declarations: %v", ctx.Unresolved)
	}
	tree := wire.MsgFirst(asm, wire.AssemblyFieldCustomTypeMap)
	types := wire.MsgList(tree, wire.TypeTreeFieldTypeMap)
	if len(types) != 1 || wire.MsgStr(types[0], wire.UgcTypeFieldName) != "Widget" {
		t.Fatalf("missing Widget type: %+v", types)
	}
	ids, err := bind.AssemblyBindings(map[string]*wire.Msg{"Comp.fcc": asm})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, name := range ids[propSpace] {
		got[name] = true
	}
	want := map[string]bool{"Widget.Value": true, "Widget.Label": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("component properties = %v, want %v", got, want)
	}
	blob, err := wire.EncodeCandidate(asm, "Assembly")
	if err != nil {
		t.Fatal(err)
	}
	roundTrip := wire.DecodeMsg(blob, "Assembly")
	if len(roundTrip.U) != 0 {
		t.Fatalf("round-trip assembly has unknown fields")
	}
	if names := propertyBindingNames(ids[propSpace]); len(names) != 2 {
		t.Fatalf("property binding names = %v", names)
	}
}

func propertyBindingNames(m map[uint64]string) []string {
	out := make([]string, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
