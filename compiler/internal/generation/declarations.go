package generation

import (
	"craftland/compiler/internal/parser"
	"craftland/compiler/internal/syntax"
)

// Declaration is the signature information needed for a wire operand role.
// The source type parser also handles multiline signatures, default arguments
// and inline function types in the declarations used by the binder.
type Declaration struct {
	Owner, Name string
	Params      []string
	Return      string
}

func declarations(source parser.HandSource, owner string, data []byte) map[string][]Declaration {
	result := map[string][]Declaration{}
	root, errors := source.Parse(string(data))
	if errors != 0 || root == nil || root.Kind != syntax.KindSourceFile {
		return result
	}
	var header *syntax.Node
	for _, c := range root.Children {
		if c.Kind == syntax.KindHeaderFile {
			header = c
			break
		}
	}
	if header == nil {
		return result
	}
	for _, hd := range header.Children {
		if hd.Kind != syntax.KindHeaderDecl {
			continue
		}
		for _, node := range hd.Children {
			if node.Kind != syntax.KindDefineFunc {
				continue
			}
			f := childOfKind(node, syntax.KindFuncHeaderDecl)
			if f == nil {
				continue
			}
			d := Declaration{Owner: owner, Name: tokenTextOfKind(f, syntax.KindQualifiedIdent)}
			sig := childOfKind(f, syntax.KindSignature)
			if sig == nil {
				continue
			}
			for _, pw := range sig.Children {
				if pw.Kind != syntax.KindParametersWithOut {
					continue
				}
				for _, p := range pw.Children {
					if p.Kind != syntax.KindParameterWithOutDecl {
						continue
					}
					d.Params = append(d.Params, tokenTextOfKind(p, syntax.KindDomainType))
				}
			}
			if r := childOfKind(sig, syntax.KindResult); r != nil {
				d.Return = tokenTextOfKind(r, syntax.KindDomainType)
			}
			result[d.Name] = append(result[d.Name], d)
		}
	}
	return result
}

func childOfKind(n *syntax.Node, kind syntax.Kind) *syntax.Node {
	for _, c := range n.Children {
		if c.Kind == kind {
			return c
		}
	}
	return nil
}

func tokenTextOfKind(n *syntax.Node, kind syntax.Kind) string {
	c := childOfKind(n, kind)
	if c == nil {
		return ""
	}
	return c.TokenText()
}
