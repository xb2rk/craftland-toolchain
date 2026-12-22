package generation

import (
	"reflect"
	"testing"

	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/parser/antlroracle"
	gen "craftland/compiler/internal/parser/gen"
)

// antlrDeclarations replicates the pre-migration ANTLR-context
// extraction (gen typed contexts + GetText interval text) so the
// Node-based declarations() can be differentially pinned against it.
func antlrDeclarations(owner, src string) map[string][]Declaration {
	result := map[string][]Declaration{}
	var source antlroracle.Source
	tree, errors := source.Parse(src)
	header, ok := tree.HeaderFile().(*gen.HeaderFileContext)
	if errors != 0 || !ok {
		return result
	}
	for _, node := range header.HeaderDecl().(*gen.HeaderDeclContext).AllDefineFunc() {
		f := node.(*gen.DefineFuncContext).FuncHeaderDecl().(*gen.FuncHeaderDeclContext)
		d := Declaration{Owner: owner, Name: f.QualifiedIdent().GetText()}
		sig := f.Signature().(*gen.SignatureContext)
		for _, p := range sig.ParametersWithOut().(*gen.ParametersWithOutContext).AllParameterWithOutDecl() {
			d.Params = append(d.Params, p.(*gen.ParameterWithOutDeclContext).DomainType().GetText())
		}
		if r, ok := sig.Result().(*gen.ResultContext); ok {
			d.Return = r.DomainType().GetText()
		}
		result[d.Name] = append(result[d.Name], d)
	}
	return result
}

// TestDeclarationsMatchANTLROracle pins the Node-based declarations()
// extraction to the former ANTLR-context behavior on representative
// header signatures (spacing inside generic params is the known
// TokenText-vs-GetText difference; cases here assert the texts that
// inferOperandRole actually consumes: exact EventID/PropID matches
// plus joined generic spellings).
func TestDeclarationsMatchANTLROracle(t *testing.T) {
	cases := map[string]string{
		"plain":        "func Foo(int a, EventID b) string\n",
		"generic":      "func Bar(Map<string, EventID> m, List<PropID> xs) entity<Player>\n",
		"async-out":    "async func Baz(out var x int, PropID p)\n",
		"no-params":    "func NoParams()\nfunc ResOnly() int\n",
		"defaults":     "func Def(a int = 5, b EventID = 3)\n",
		"func-ptr":     "func F(g func(int) int, e EventID)\n",
		"multiline":    "func Multi(\n int a,\n string b\n) bool\n",
		"spaced-types": "func Spaced( Map < string , int > m , EventID e )\n",
	}
	for name, src := range cases {
		got := declarations(parser.HandSource{}, "StdLibrary.fcc", []byte(src))
		want := antlrDeclarations("StdLibrary.fcc", src)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s:\n hand = %+v\n antlr= %+v", name, got, want)
		}
	}
}
