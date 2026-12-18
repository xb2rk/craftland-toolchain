package generation

import (
	"craftland/compiler/internal/compiler/parser"
	gen "craftland/compiler/internal/compiler/parser/gen"
)

// Declaration is the signature information needed for a wire operand role.
// The source type parser also handles multiline signatures, default arguments
// and inline function types in the declarations used by the binder.
type Declaration struct {
	Owner, Name string
	Params      []string
	Return      string
}

func declarations(source *parser.Source, owner string, data []byte) map[string][]Declaration {
	result := map[string][]Declaration{}
	tree, errors := source.Parse(string(data))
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
