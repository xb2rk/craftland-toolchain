package compwire_test

import (
	"testing"

	"craftland/compiler/internal/compwire"
)

func FuzzCompwire(f *testing.F) {
	f.Add([]byte{})
	f.Add(compwire.EncodeMsg(&compwire.Msg{V: map[int][]any{1: {"gid"}, 5: {"G"}}}, "Graph"))
	f.Add(compwire.EncodeMsg(&compwire.Msg{V: map[int][]any{1: {uint64(1)}}}, "Assembly"))
	f.Fuzz(func(t *testing.T, data []byte) {
		for schema := range compwire.Schemas {
			m := compwire.DecodeMsg(data, schema)
			if m == nil {
				continue
			}
			encoded := compwire.EncodeMsg(m, schema)
			_ = compwire.DecodeMsg(encoded, schema)
			_ = compwire.UnwrapBlob(encoded)
			_ = compwire.WrapBlob(encoded)
		}
	})
}
