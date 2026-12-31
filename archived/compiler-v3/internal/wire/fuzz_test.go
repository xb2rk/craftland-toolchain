package wire

import (
	"hash/fnv"
	"sort"
	"testing"
)

func sampleGraphBytes() []byte {
	g := NewMsg(map[int][]any{
		GraphFieldID:        S1("id/G"),
		GraphFieldName:      S1("G"),
		GraphFieldVariables: MsgsToAny([]*Msg{NewMsg(map[int][]any{VarDefFieldName: S1("x"), VarDefFieldTypeID: V64(3)})}),
	})
	return EncodeMsg(g, "Graph")
}

func schemaNames() []string {
	names := make([]string, 0, len(Schemas))
	for n := range Schemas {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func pickSchema(data []byte) string {
	names := schemaNames()
	h := fnv.New32a()
	h.Write(data)
	return names[h.Sum32()%uint32(len(names))]
}

// FuzzDecodeNoPanic: decoding arbitrary bytes under a schema and
// re-encoding must never panic (decode is fed stock output bytes).
func FuzzDecodeNoPanic(f *testing.F) {
	f.Add(sampleGraphBytes())
	f.Add([]byte{})
	f.Add([]byte{0xff, 0xff, 0xff})
	f.Add([]byte{0x08, 0x96, 0x01}) // field 1 varint 150
	f.Fuzz(func(t *testing.T, data []byte) {
		schema := pickSchema(data)
		m := DecodeMsg(data, schema)
		_ = EncodeMsg(m, schema)
	})
}

// FuzzRoundTripStable: decode -> encode -> decode -> encode is a
// fixpoint on bytes for every schema.
func FuzzRoundTripStable(f *testing.F) {
	f.Add(sampleGraphBytes())
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		schema := pickSchema(data)
		m1 := DecodeMsg(data, schema)
		b2 := EncodeMsg(m1, schema)
		m2 := DecodeMsg(b2, schema)
		b3 := EncodeMsg(m2, schema)
		if string(b2) != string(b3) {
			t.Fatalf("round trip not stable for %s:\n in=%x\n b2=%x\n b3=%x", schema, data, b2, b3)
		}
	})
}
