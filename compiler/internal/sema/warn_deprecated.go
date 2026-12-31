package sema

import (
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Stock use-site warnings for [deprecated] / [preview]
// declarations (fcg_parser CheckCustomDecorator, probed
// 2026-12-31): deprecated wins over preview when both
// present; plain type annotation use and own-graph field
// access stay silent; func VALUE references (no call)
// stay silent. Sites mirror stock's five call points:
// func calls, enum member access, component field access
// (typed-receiver and type-head forms), script/graph
// field access through a typed or alias receiver.

// warnDeprecatedPreview emits the stock warning for one
// flagged use. display is stock's %v rendering (func
// signature, member name, or "Field Type").
func (c *checker) warnDeprecatedPreview(deprecated, preview bool, display string, span contract.Span) {
	switch {
	case deprecated:
		c.bag.Warningf(RuleSemaOperandInvalid, contract.PhaseSema, span,
			"Deprecated content is used: %s, it is suggested to recommend the implementation instead", display)
	case preview:
		c.bag.Warningf(RuleSemaOperandInvalid, contract.PhaseSema, span,
			"The content of the preview state is not stable: %s, please use it with caution", display)
	}
}

// warnFlaggedDecl warns when info carries a deprecation
// or preview flag.
func (c *checker) warnFlaggedDecl(info DeclInfo, display string, span contract.Span) {
	c.warnDeprecatedPreview(info.Deprecated, info.Preview, display, span)
}

// warnFlaggedField warns for one field fact, rendering
// "Name Type" as stock does.
func (c *checker) warnFlaggedField(fact DeclFieldFact, span contract.Span) {
	display := fact.Name
	if fact.HasType && fact.Type.Valid() {
		display += " " + c.shortTypeName(fact.Type)
	}
	c.warnDeprecatedPreview(fact.Deprecated, fact.Preview, display, span)
}

// warnFieldOfOwner warns when the named field of owner
// carries a deprecation or preview flag.
func (c *checker) warnFieldOfOwner(owner SymbolID, name string, span contract.Span) {
	if fact, ok := c.reg.fieldFactIn(owner, name); ok {
		c.warnFlaggedField(fact, span)
	}
}

// warnEnumMember warns when the resolved enum member's
// own decl carries a deprecation or preview flag.
func (c *checker) warnEnumMember(item ResolvedEnumItem, span contract.Span) {
	info, ok := c.reg.infoOf(item.Enum)
	if !ok {
		return
	}
	for _, m := range info.EnumMembers {
		if m.Name == item.Name {
			c.warnDeprecatedPreview(m.Deprecated, m.Preview, item.Name, span)
			return
		}
	}
}

// warnCallDeprecated warns for the winning (or uniquely
// flagged) call candidate whose decl is deprecated or
// preview. span is the call node span (stock anchors at
// the callee head).
func (c *checker) warnCallDeprecated(cands []Candidate, winner *Candidate, span contract.Span) {
	pick := winner
	if pick == nil {
		var flagged *Candidate
		count := 0
		for i := range cands {
			if !cands[i].HasTarget {
				continue
			}
			if info, ok := c.reg.infoOf(cands[i].Target); ok && (info.Deprecated || info.Preview) {
				flagged, count = &cands[i], count+1
			}
		}
		if count != 1 {
			return
		}
		pick = flagged
	}
	if pick == nil || !pick.HasTarget {
		return
	}
	info, ok := c.reg.infoOf(pick.Target)
	if !ok || (!info.Deprecated && !info.Preview) {
		return
	}
	c.warnFlaggedDecl(info, c.renderCallSignature(pick), span)
}

// renderCallSignature renders stock's %v shape for a
// callable: Name(param type, ...) result — parameter
// names from the decl, out params rendered plainly
// (stock probes 2026-12-31).
func (c *checker) renderCallSignature(cand *Candidate) string {
	name := cand.Target.Name
	var parts []string
	if params, ok := declSigParams(c.reg.declOf(cand.Target)); ok {
		for i, p := range params {
			typ := ""
			if i < len(cand.Params) {
				typ = c.shortTypeName(cand.Params[i].Type)
			}
			if p.Name != "" {
				parts = append(parts, p.Name+" "+typ)
			} else {
				parts = append(parts, typ)
			}
		}
	} else {
		for _, p := range cand.Params {
			parts = append(parts, c.shortTypeName(p.Type))
		}
	}
	out := name + "(" + strings.Join(parts, ", ") + ")"
	if cand.HasResult {
		out += " " + c.shortTypeName(cand.Result)
	}
	return out
}

// declSigParams extracts signature params from the four
// callable decl forms.
func declSigParams(decl ast.Node) ([]ast.ParamWithOut, bool) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		return d.Sig.Params, true
	case *ast.FuncHeaderDecl:
		return d.Sig.Params, true
	case *ast.DeclareFuncDecl:
		return d.Sig.Params, true
	case *ast.DefineFuncPointDecl:
		return d.Sig.Params, true
	}
	return nil, false
}

// shortTypeName renders a type handle the way stock
// renders %v type arguments: carrier names, bare named
// type names, List/Map/entity generics recursive, func
// types as Func(types)result.
func (c *checker) shortTypeName(h TypeHandle) string {
	if !h.Valid() {
		return "<unresolved>"
	}
	f := c.reg.FactsOf(h)
	switch {
	case f.ExactOK:
		return f.ExactCarrier.Name()
	case f.NamedOK:
		return f.Named.Name
	case f.IsCollection:
		switch f.Family {
		case dialect.FamilyList:
			return "List<" + c.shortTypeName(f.ElemType) + ">"
		case dialect.FamilyMap:
			return "Map<" + c.shortTypeName(f.KeyType) + ", " + c.shortTypeName(f.ElemType) + ">"
		}
	case f.Func != nil:
		parts := make([]string, len(f.Func.Params))
		for i, p := range f.Func.Params {
			parts[i] = c.shortTypeName(p.Type)
		}
		out := "Func(" + strings.Join(parts, ",") + ")"
		if f.Func.HasResult {
			out += c.shortTypeName(f.Func.Result)
		}
		return out
	case f.Family == dialect.FamilyEntity && h.Class == TypeGeneric:
		if len(f.GenericArgs) == 0 {
			return "entity"
		}
		return "entity<" + c.shortTypeName(f.GenericArgs[0]) + ">"
	}
	return c.typeName(h)
}

// memberDotSpan returns the dot span before a member
// name (stock anchors component/script field warnings
// at the dot; enum member warnings anchor at the name).
func memberDotSpan(v *ast.MemberExpr) contract.Span {
	s := v.NameSpan
	if s.StartCol > 1 {
		s.StartCol--
		s.StartByte--
	}
	return s
}
