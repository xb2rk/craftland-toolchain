package sema

import (
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/frontend/ast"
)

// recordEnumMemberFact decodes the resolved enum member literal
// (explicit value or auto-increment) and records it for lowering.
func (c *checker) recordEnumMemberFact(v ast.Node, sym *Symbol, member string) {
	if c.memberFacts == nil {
		return
	}
	fact := MemberFact{Kind: MemberFactEnum, EnumType: sym.ID.Name}
	elem := ""
	if sym.ElementType != nil {
		elem = sym.ElementType.Type.Name
	}
	fact.EnumBoxed = elem == "int64"
	if !fact.EnumBoxed && c.ix.mirror != nil {
		if id, ok := c.ix.mirror.TypesByName[sym.ID.Name]; ok && id != 0 {
			for _, nm := range []string{"Type", "EventID", "Property"} {
				if bid, ok2 := c.ix.mirror.TypesByName[nm]; ok2 && bid == id {
					fact.EnumBoxed = true
				}
			}
		}
	}
	next := int64(0)
	for _, m := range sym.EnumMembers {
		text := ""
		isStr := false
		if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
			text = lit.Text
			isStr = lit.Kind == ast.LitString
			if lit.Kind == ast.LitInt {
				digits := strings.ReplaceAll(strings.TrimPrefix(text, "-"), "_", "")
				if n, err := strconv.ParseInt(digits, 10, 64); err == nil {
					if lit.Neg || strings.HasPrefix(text, "-") {
						n = -n
					}
					next = n + 1
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member {
			fact.EnumText = text
			fact.EnumString = isStr || elem == "string"
			break
		}
	}
	if fact.EnumText != "" {
		c.memberFacts[v] = fact
	}
}

func (c *checker) graphMemberSymbol(graph *Symbol, name string) (*Symbol, bool) {
	for _, s := range c.ix.byOwnerName[ownerKey{module: graph.ID.Module, owner: graph.ID.Name, name: name}] {
		if s.ID.Kind == KindField || s.ID.Kind == KindFunc {
			return s, true
		}
	}
	return nil, false
}

// resolvePropID resolves a component property wire ID from the
// editor snapshot and builtin mirror tables (unique across files).
func (ix *Index) resolvePropID(comp, member string) (uint64, bool) {
	names := []string{comp}
	if i := strings.LastIndex(comp, "."); i >= 0 && i+1 < len(comp) {
		names = append(names, comp[i+1:])
	}
	found := map[uint64]bool{}
	if ix.editor != nil {
		for _, n := range names {
			if id, ok := ix.editor.PropID(n, member); ok {
				found[id] = true
			}
		}
	}
	if ix.mirror != nil {
		for _, file := range sortedKeys(ix.mirror.ComponentsByFile) {
			for _, n := range names {
				c, ok := ix.mirror.ComponentsByFile[file][n]
				if !ok {
					continue
				}
				for _, p := range c.Props {
					if p.Name == member && p.ID != 0 {
						found[uint64(p.ID)] = true
					}
				}
			}
		}
	}
	if len(found) != 1 {
		return 0, false
	}
	for id := range found {
		return id, true
	}
	return 0, false
}

// propertyFact builds a baked property fact for (component, member).
// kind selects receiver-read (MemberFactProperty) vs static-value
// (MemberFactPropertyValue) encoding.
func (c *checker) propertyFact(comp, member string, kind MemberFactKind) MemberFact {
	f := MemberFact{Kind: kind, Component: comp}
	if id, ok := c.ix.resolvePropID(comp, member); ok {
		f.ID, f.HasID = id, true
	}
	return f
}

// recordGenericMemberFact records the static resolution of a
// recv<GraphOrComp>.Member access for lowering.
func (c *checker) recordGenericMemberFact(v *ast.MemberExpr, sym *Symbol) {
	if c.memberFacts == nil {
		return
	}
	switch sym.ID.Kind {
	case KindGraph:
		if fsym, ok := c.graphMemberSymbol(sym, v.Name); ok && fsym.ID.Kind == KindField {
			c.memberFacts[v] = MemberFact{
				Kind:        MemberFactGraphField,
				Graph:       sym.ID.Name,
				GraphModule: sym.ID.Module,
				FieldSpan:   NameSpanOf(fsym),
			}
		} else if ok && fsym.ID.Kind == KindFunc {
			// Graph func used as a value through an entity receiver
			// (recv<Graph>.Func): funcpoint with that receiver.
			var recv ast.Expr
			if gp, ok2 := v.Object.(*ast.GenericPostfixExpr); ok2 {
				recv = gp.Object
			}
			c.recordRef(v, Ref{Kind: RefFuncValue, Module: sym.ID.Module, Graph: sym.ID.Name, FuncName: v.Name, Span: NameSpanOf(fsym), Receiver: recv})
		}
	case KindComponent:
		c.memberFacts[v] = c.propertyFact(sym.ID.Name, v.Name, MemberFactProperty)
	case KindTuple:
		if slot, ok := c.tupleSlot(sym, v.Name); ok {
			c.memberFacts[v] = MemberFact{Kind: MemberFactTuple, Slot: slot}
		}
	}
}

// tupleSlot returns the declaration slot index of a tuple field.
func (c *checker) tupleSlot(sym *Symbol, name string) (int, bool) {
	for i, f := range c.ix.mergedFields(sym) {
		if f.Name == name {
			return i, true
		}
	}
	return 0, false
}

// recordAliasGraphFieldFact records a graph-field fact when the alias
// imports a module declaring a static graph with this field.
func (c *checker) recordAliasGraphFieldFact(v *ast.MemberExpr, imp *ImportRef) {
	if c.memberFacts == nil || imp == nil {
		return
	}
	for _, s := range c.ix.symbols {
		if s.ID.Kind != KindGraph || s.ID.Module != imp.Module {
			continue
		}
		if fsym, ok := c.graphMemberSymbol(s, v.Name); ok && fsym.ID.Kind == KindField {
			c.memberFacts[v] = MemberFact{
				Kind:        MemberFactGraphField,
				Graph:       s.ID.Name,
				GraphModule: s.ID.Module,
				FieldSpan:   NameSpanOf(fsym),
			}
			return
		}
	}
}
