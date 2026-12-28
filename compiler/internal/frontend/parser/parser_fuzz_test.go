package parser

import (
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/source"
)

func FuzzParse(f *testing.F) {
	seeds := []string{
		"",
		"graph G {\n}",
		"define T: int\n",
		"graph G {\n  func F() {\n    for k, v in items {\n    }\n  }\n}",
		"graph G {\n  func F() {\n    var m Map<string, int> = Map<string, int>{\"a\": 1}\n  }\n}",
		"switch x {\ncase 1:\n}\n",
		"{\"unclosed\"",
		"a << b >> c as int",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		// Must not panic and must always return a file.
		bag := &contract.Bag{}
		file := ParseFile(source.File{ID: 1, Path: "fuzz.fcg", Bytes: src}, bag)
		if file == nil {
			t.Fatal("nil file")
		}
	})
}
