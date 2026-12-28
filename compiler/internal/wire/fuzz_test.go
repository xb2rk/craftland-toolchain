package wire_test

import (
	"hash/fnv"
	"slices"
	"testing"

	"craftland/compiler/internal/wire"
)

// Ported from V3 internal/wire/fuzz_test.go, adapted to the typed
// API (MessageKind instead of schema-name strings, Set/Add instead
// of map literals). The invariants are V3's fuzz-found ones:
// decoding arbitrary bytes under any schema must never panic,
// and decode->encode must be a byte fixpoint — the property that
// keeps unknown/mismatched stock fields from corrupting on
// round-trip.

func sampleGraphBytes() []byte {
	v := wire.NewMsg(wire.MsgVarDef)
	v.Set(wire.VarDef_Name, wire.StringValue("x"))
	v.Set(wire.VarDef_TypeID, wire.VarintValue(3))
	g := wire.NewMsg(wire.MsgGraph)
	g.Set(wire.Graph_ID, wire.StringValue("id/G"))
	g.Set(wire.Graph_Name, wire.StringValue("G"))
	g.Add(wire.Graph_Variables, wire.MessageValue{Msg: v})
	return wire.EncodeMsg(g)
}

func schemaKinds() []wire.MessageKind {
	kinds := make([]wire.MessageKind, 0, len(wire.Schemas))
	for k := range wire.Schemas {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	return kinds
}

func pickKind(data []byte) wire.MessageKind {
	kinds := schemaKinds()
	h := fnv.New32a()
	h.Write(data)
	return kinds[h.Sum32()%uint32(len(kinds))]
}

// FuzzDecodeNoPanic: decoding arbitrary bytes under a schema and
// re-encoding must never panic (decode is fed stock output bytes).
func FuzzDecodeNoPanic(f *testing.F) {
	f.Add(sampleGraphBytes())
	f.Add([]byte{})
	f.Add([]byte{0xff, 0xff, 0xff})
	f.Add([]byte{0x08, 0x96, 0x01}) // field 1 varint 150
	f.Fuzz(func(t *testing.T, data []byte) {
		kind := pickKind(data)
		m := wire.DecodeMsg(data, kind)
		_ = wire.EncodeMsg(m)
	})
}

// FuzzRoundTripStable: decode -> encode -> decode -> encode is a
// fixpoint on bytes for every schema.
func FuzzRoundTripStable(f *testing.F) {
	f.Add(sampleGraphBytes())
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		kind := pickKind(data)
		m1 := wire.DecodeMsg(data, kind)
		b2 := wire.EncodeMsg(m1)
		m2 := wire.DecodeMsg(b2, kind)
		b3 := wire.EncodeMsg(m2)
		if string(b2) != string(b3) {
			t.Fatalf("round trip not stable for %s:\n in=%x\n b2=%x\n b3=%x", kind, data, b2, b3)
		}
	})
}
