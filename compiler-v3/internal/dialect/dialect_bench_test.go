package dialect

import "testing"

func BenchmarkLookupOpcode(b *testing.B) {
	l := NewLookup(OB56Descriptor())
	b.ReportAllocs()
	for b.Loop() {
		code, ok := l.Opcode(OpDefLocalVar)
		if !ok || code != 2004 {
			b.Fatalf("%d %v", code, ok)
		}
	}
}
