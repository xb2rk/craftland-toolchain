package model

import "testing"

func TestOB56RealGraphEnvelopeRegistry_PartialFactBacked(t *testing.T) {
	var reg SchemaRegistry = OB56RealGraphEnvelopeRegistry{}
	if reg.Version() != OB56RealGraphEnvelopeSchemaVersion {
		t.Fatalf("version=%q", reg.Version())
	}
	file, ok := reg.Message("StockGraphFile")
	if !ok || len(file.Fields) != 1 || file.Fields[0].Number != 2 {
		t.Fatalf("StockGraphFile: %+v", file)
	}
	g, ok := reg.Message("StockGraph")
	if !ok {
		t.Fatal("missing StockGraph")
	}
	want := map[uint32]FieldKind{1: FieldKindString, 3: FieldKindMessage, 4: FieldKindMessage, 5: FieldKindString, 6: FieldKindU32}
	got := map[uint32]FieldKind{}
	for _, f := range g.Fields {
		got[f.Number] = f.Kind
	}
	for n, k := range want {
		if got[n] != k {
			t.Fatalf("field %d kind=%v want %v", n, got[n], k)
		}
	}
	if _, ok := reg.Message("RawNode"); !ok {
		t.Fatal("missing RawNode placeholder")
	}
	if _, ok := reg.Message("Nope"); ok {
		t.Fatal("unexpected schema")
	}
}
