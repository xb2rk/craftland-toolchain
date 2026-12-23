package bind_test

import (
	"testing"

	"craftland/compiler2/internal/bind"
	"craftland/compiler2/internal/ir"
)

const assemblyHeaderSrc = `
enum Mode {
  One = 1
  Two
}

component Widget {
  Size int = 3
  [readonly]
  Code string
}

tuple Pair {
  A int = 1
  Items List<int>
}

alias Number = int | float

event Ping(value int)
`

func TestBindAssemblyHeaderDeclarations(t *testing.T) {
	gen := manualGeneration(t)
	files := parseFiles(t, map[string]string{"Types.fcc": assemblyHeaderSrc})
	res, err := bind.BindProject(gen, files, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Diagnostics) != 0 {
		t.Fatalf("bind diagnostics: %v", res.Diagnostics)
	}
	if len(res.Assemblies) != 1 {
		t.Fatalf("assemblies = %d, want 1", len(res.Assemblies))
	}
	asm := res.Assemblies[0]
	if asm.Path != "Types.fcc" {
		t.Fatalf("assembly path = %q", asm.Path)
	}
	pins := gen.Descriptor.CarrierPins

	// Enum: auto-increment continues from the explicit value.
	if len(asm.Enums) != 1 {
		t.Fatalf("enums = %d, want 1", len(asm.Enums))
	}
	en := asm.Enums[0]
	if en.Name != "Mode" || en.TypeID == 0 {
		t.Fatalf("enum = %+v", en)
	}
	if en.ItemTypeID != pins["int"] {
		t.Fatalf("enum item type = %d, want int pin %d", en.ItemTypeID, pins["int"])
	}
	if len(en.Items) != 2 || en.Items[0].Name != "One" || en.Items[1].Name != "Two" {
		t.Fatalf("enum items = %+v", en.Items)
	}
	if en.Items[0].Value == nil || en.Items[0].Value.Text != "1" ||
		en.Items[1].Value == nil || en.Items[1].Value.Text != "2" {
		t.Fatalf("enum values = %+v / %+v", en.Items[0].Value, en.Items[1].Value)
	}

	// Types: component declare=2 with Component-pin base; alias
	// declare=4 union accept refs; tuple declare=64.
	byName := map[string]ir.UgcTypeIR{}
	for _, ut := range asm.Types {
		byName[ut.Name] = ut
	}
	widget, ok := byName["Widget"]
	if !ok || widget.Declare != 2 {
		t.Fatalf("widget type = %+v (ok=%v)", widget, ok)
	}
	if len(widget.Bases) == 0 || widget.Bases[0] != pins["Component"] {
		t.Fatalf("widget bases = %v, want Component pin first", widget.Bases)
	}
	alias, ok := byName["Number"]
	if !ok || alias.Declare != 4 {
		t.Fatalf("alias type = %+v (ok=%v)", alias, ok)
	}
	if len(alias.Accept) != 2 || alias.Accept[0] != pins["int"] || alias.Accept[1] != pins["float"] {
		t.Fatalf("alias accept = %v", alias.Accept)
	}
	pair, ok := byName["Pair"]
	if !ok || pair.Declare != 64 {
		t.Fatalf("tuple type = %+v (ok=%v)", pair, ok)
	}

	// Props: defaults bound as literal operands; readonly adds 32.
	props := map[string]ir.PropIR{}
	for _, p := range asm.Props {
		props[p.Name] = p
	}
	size, ok := props["Size"]
	if !ok || size.Attributes != 4 || size.TypeID != pins["int"] {
		t.Fatalf("Size prop = %+v (ok=%v)", size, ok)
	}
	if size.Default == nil || size.Default.Kind != ir.OpLit || size.Default.Text != "3" {
		t.Fatalf("Size default = %+v", size.Default)
	}
	code, ok := props["Code"]
	if !ok || code.Attributes != 36 {
		t.Fatalf("Code prop = %+v (ok=%v)", code, ok)
	}
	if code.Default != nil {
		t.Fatalf("Code default = %+v, want nil", code.Default)
	}
	aProp, ok := props["A"]
	if !ok || aProp.Attributes != 4 || aProp.Default == nil || aProp.Default.Text != "1" {
		t.Fatalf("A prop = %+v (ok=%v)", aProp, ok)
	}
	items, ok := props["Items"]
	if !ok || items.TypeID == 0 || items.TypeID == pins["List"] {
		t.Fatalf("Items prop = %+v (ok=%v)", items, ok)
	}

	// Components reference their prop IDs in declaration order.
	if len(asm.Comps) != 2 {
		t.Fatalf("comps = %d, want 2 (Widget, Pair)", len(asm.Comps))
	}
	foundWidget, foundPair := false, false
	for _, c := range asm.Comps {
		switch c.ID {
		case widget.ID:
			foundWidget = true
			if len(c.Props) != 2 || c.Props[0] != size.ID || c.Props[1] != code.ID {
				t.Fatalf("widget comp props = %v", c.Props)
			}
		case pair.ID:
			foundPair = true
			if len(c.Props) != 2 || c.Props[0] != aProp.ID || c.Props[1] != items.ID {
				t.Fatalf("pair comp props = %v", c.Props)
			}
		}
	}
	if !foundWidget || !foundPair {
		t.Fatalf("comps = %+v", asm.Comps)
	}

	// The List<int> prop type contributes an assembly generic entry.
	var gen16 *ir.UgcTypeIR
	for i := range asm.Types {
		if asm.Types[i].Declare == 16 && asm.Types[i].ID == items.TypeID {
			gen16 = &asm.Types[i]
		}
	}
	if gen16 == nil {
		t.Fatalf("no declare=16 generic entry for List<int>: %+v", asm.Types)
	}
	if gen16.GenericsID != gen.Descriptor.GenericsTags["List"] || gen16.T0 != pins["int"] {
		t.Fatalf("generic entry = %+v", *gen16)
	}

	// Events carry the bind-allocated identity and resolved arg types.
	if len(asm.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(asm.Events))
	}
	ev := asm.Events[0]
	if ev.Name != "Ping" || ev.ID == 0 {
		t.Fatalf("event = %+v", ev)
	}
	if len(ev.ArgTypes) != 1 || ev.ArgTypes[0] != pins["int"] ||
		len(ev.ArgNames) != 1 || ev.ArgNames[0] != "value" {
		t.Fatalf("event args = %+v", ev)
	}
}
