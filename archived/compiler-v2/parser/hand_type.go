package parser

import (
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/grammar"
)

func (p *handParser) domainType() ast.TypeRef {
	start := p.cur().Span
	var name strings.Builder
	if p.atGeneralIdent() && p.peek(1).Kind == grammar.TokDOT {
		name.WriteString(p.qualifiedIdent())
		name.WriteByte('.')
		p.advance()
	}
	tr := p.typeRule()
	if name.Len() > 0 {
		name.WriteString(typeRefName(tr))
		return ast.TypeRef{Name: name.String(), Span: handSpan(start, p.toks[p.pos-1].Span)}
	}
	tr.Span = handSpan(start, p.toks[p.pos-1].Span)
	return tr
}

func (p *handParser) typeRule() ast.TypeRef {
	start := p.cur().Span
	k := p.cur().Kind
	switch {
	case (k == grammar.TokENTITY || k == grammar.TokLIST || k == grammar.TokMAP) && p.peek(1).Kind == grammar.TokLESS:
		return p.genericType()
	case reservedTypeWords[k]:
		return ast.TypeRef{Name: p.advance().Text, Span: handSpan(start, p.toks[p.pos-1].Span)}
	case p.atAnonFuncStart():
		fn := p.anonFuncHeaderDecl()
		return ast.TypeRef{Func: &fn, Span: handSpan(start, p.toks[p.pos-1].Span)}
	case p.atGeneralIdent():
		return ast.TypeRef{Name: p.generalIdent(), Span: handSpan(start, p.toks[p.pos-1].Span)}
	default:
		p.errorAt(p.cur(), "[G-046] expected type")
		return ast.TypeRef{Span: start}
	}
}

// genericType parses List<T>, Map<K,V>, entity<T> in type position (G-049),
// recording normalized spelling in TypeRef.Name.
func (p *handParser) genericType() ast.TypeRef {
	start := p.cur().Span
	head := p.advance().Text
	p.expect(grammar.TokLESS, "G-049")
	var args []ast.TypeRef
	for {
		args = append(args, p.domainType())
		if !p.at(grammar.TokCOMMA) {
			break
		}
		p.advance()
	}
	p.expect(grammar.TokGREATER, "G-049")
	return ast.TypeRef{Name: head, Args: args, Span: handSpan(start, p.toks[p.pos-1].Span)}
}

// typeRefName renders the canonical spelling of a type reference for legacy
// string-keyed consumers; structured Args remain the primary representation.
func typeRefName(t ast.TypeRef) string {
	if len(t.Args) > 0 {
		parts := make([]string, len(t.Args))
		for i, a := range t.Args {
			parts[i] = typeRefName(a)
		}
		return t.Name + "<" + strings.Join(parts, ",") + ">"
	}
	if t.Name != "" {
		return t.Name
	}
	if t.Func != nil {
		return "func"
	}
	return ""
}

func derefType(t *ast.TypeRef) ast.TypeRef {
	if t == nil {
		return ast.TypeRef{}
	}
	return *t
}

func handSpan(first, last contract.Span) contract.Span {
	return contract.Span{File: first.File, Start: first.Start, End: last.End}
}
