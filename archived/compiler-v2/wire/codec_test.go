package wire

import (
	"bytes"
	"testing"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
)

func TestEncodePackedRepeatedVarint(t *testing.T) {
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	compSchema, ok := lk.SchemaByName("TypeComp")
	if !ok {
		t.Fatal("TypeComp schema missing")
	}
	propsNo, _ := lk.FieldNo("TypeComp", "Props")
	msg := contract.WireMessage{Schema: compSchema.ID, Fields: []contract.Field{
		{No: 1, Value: contract.IntVal(7)},
		{No: propsNo, Value: contract.ListVal{contract.IntVal(300), contract.IntVal(5)}},
	}}
	blob, err := Encode(msg, lk)
	if err != nil {
		t.Fatal(err)
	}
	// Packed: tag (2<<3|2=18) + len + varints(300,5); unpacked would repeat tag 18 twice as LEN fields with 1-byte payloads each — packed has exactly one LEN field for Props.
	fields, err := Decode(blob)
	if err != nil {
		t.Fatal(err)
	}
	propsFields := 0
	var payload []byte
	for _, f := range fields {
		if f.No == propsNo {
			propsFields++
			payload = f.Bytes
		}
	}
	if propsFields != 1 {
		t.Fatalf("packed Props fields = %d, want 1 (%v)", propsFields, fields)
	}
	want := appendUvarint(nil, 300)
	want = appendUvarint(want, 5)
	if !bytes.Equal(payload, want) {
		t.Fatalf("packed payload = %v, want %v", payload, want)
	}
}

// Field number 0 is how a failed descriptor lookup used to leak into
// encoded output as tag 0; Encode must reject it fail-closed.
func TestEncodeRejectsZeroFieldNumber(t *testing.T) {
	desc, err := dialect.Default()
	if err != nil {
		t.Fatal(err)
	}
	lk, err := desc.BuildLookup()
	if err != nil {
		t.Fatal(err)
	}
	schema, ok := lk.SchemaByName("TypeComp")
	if !ok {
		t.Fatal("TypeComp schema missing")
	}
	msg := contract.WireMessage{Schema: schema.ID, Fields: []contract.Field{
		{No: 0, Value: contract.IntVal(7)},
	}}
	if _, err := Encode(msg, lk); err == nil {
		t.Fatal("Encode accepted field number 0, want error")
	}
}
