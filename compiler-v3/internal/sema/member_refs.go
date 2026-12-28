package sema

import (
	"path/filepath"
	"strconv"
	"strings"

	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/toolchain"
)

func (c *checker) recordElementEnumValue(sym *Symbol, raw string, isStr bool) {
	if sym == nil || sym.ElementType == nil || raw == "" {
		return
	}
	enumID := uint64(0)
	if sym.HasWireID && sym.WireID > 0 {
		enumID = uint64(sym.WireID)
	}
	if enumID == 0 && c.ix != nil && c.ix.mirror != nil {
		if id := c.ix.mirror.EnumsByName[sym.ID.Name]; id > 0 {
			enumID = uint64(id)
		}
	}
	if enumID == 0 {
		return
	}
	var val any
	if isStr {
		s := raw
		if len(s) >= 2 && s[0] == '"' {
			if u, err := strconv.Unquote(s); err == nil {
				s = u
			}
		}
		val = s
	} else {
		digits := strings.ReplaceAll(strings.TrimSpace(raw), "_", "")
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return
		}
		val = n
	}
	if c.elementEnumValues == nil {
		c.elementEnumValues = map[uint64][]any{}
	}
	c.elementEnumValues[enumID] = append(c.elementEnumValues[enumID], val)
}

// recordEnumRef decodes the resolved enum member literal
// (explicit value or auto-increment) and records it as a Ref for
// lowering.
func (c *checker) recordEnumRef(v ast.Node, sym *Symbol, member string) {
	elem := ""
	if sym.ElementType != nil {
		elem = sym.ElementType.Type.Name
	}
	elemBT, _ := dialect.BuiltinByName(elem)
	boxed := false
	// Boxed iff the [element T] carrier encodes as boxed int64:
	// int64 itself, or the ID carriers Type/EventID/Property
	// (V1 EnumWireValue boxed semantics). Declaration-driven, not
	// mirror-ID equality.
	switch elemBT {
	case dialect.BuiltinInt64, dialect.BuiltinTypeType, dialect.BuiltinEventID, dialect.BuiltinProperty:
		boxed = true
	}
	// Mirror enum tables carry authoritative member values that can
	// differ from header auto-increment (e.g. ItemIDType.USP=3 in
	// BuiltinSymbol.json vs index 8 in StdLibrary.fcc). Mirror wins
	// (V1 qualifiedEnumValue order), header decode is the fallback.
	if c.ix.mirror != nil {
		if raw, ok := mirrorEnumItem(c.ix.mirror, sym.ID.Module, sym.ID.Name, member); ok {
			isStr := strings.HasPrefix(raw, "\"")
			c.recordRef(v, Ref{
				Kind:       RefEnumValue,
				EnumType:   sym.ID.Name,
				EnumText:   raw,
				EnumString: isStr,
				EnumBoxed:  boxed,
			})
			c.recordElementEnumValue(sym, raw, isStr)
			return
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
						// The recorded text must carry the sign:
						// parser folds `-19` to Neg+Text("19").
						text = "-" + digits
					}
					next = n + 1
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member {
			if text != "" {
				isString := isStr || elemBT == dialect.BuiltinString
				c.recordRef(v, Ref{
					Kind:       RefEnumValue,
					EnumType:   sym.ID.Name,
					EnumText:   text,
					EnumString: isString,
					EnumBoxed:  boxed,
				})
				c.recordElementEnumValue(sym, text, isString)
			}
			break
		}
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
		for _, file := range contract.SortedKeys(ix.mirror.ComponentsByFile) {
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

// propertyRef builds a baked property Ref for (component, member).
// kind selects receiver-read (RefPropertyRead) vs static-value
// (RefPropertyValue) encoding.
func (c *checker) propertyRef(module, comp, member string, kind RefKind) Ref {
	r := Ref{Kind: kind, Component: comp, Module: module}
	if id, ok := c.ix.resolvePropID(comp, member); ok {
		r.ID, r.HasID = id, true
	}
	return r
}

// recordGenericMemberRef records the static resolution of a
// recv<GraphOrComp>.Member access for lowering.
func (c *checker) recordGenericMemberRef(v *ast.MemberExpr, sym *Symbol) {
	switch sym.ID.Kind {
	case KindGraph:
		if fsym, ok := c.graphMemberSymbol(sym, v.Name); ok && fsym.ID.Kind == KindField {
			c.recordRef(v, Ref{
				Kind:   RefGraphField,
				Graph:  sym.ID.Name,
				Module: sym.ID.Module,
				Span:   NameSpanOf(fsym),
			})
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
		c.recordRef(v, c.propertyRef(sym.ID.Module, sym.ID.Name, v.Name, RefPropertyRead))
	case KindTuple:
		if slot, ok := c.tupleSlot(sym, v.Name); ok {
			c.recordRef(v, Ref{Kind: RefTupleField, Slot: slot})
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

// aliasGraphFieldType returns the classified type of a graph field
// declared by a graph in the aliased module (editor/lib graphs that
// graphOfAlias cannot reach). Deterministic symbol order.
func (c *checker) aliasGraphFieldType(imp *ImportRef, name string) (TypeInfo, bool) {
	if imp == nil {
		return TypeInfo{}, false
	}
	for _, s := range c.ix.Symbols() {
		if s.ID.Kind != KindGraph || s.ID.Module != imp.Module {
			continue
		}
		if fsym, ok := c.graphMemberSymbol(s, name); ok && fsym.ID.Kind == KindField {
			if fsym.Domain != nil {
				return c.classifyInFile(fsym.FileID, *fsym.Domain), true
			}
			if fsym.Init != nil {
				return c.inferredInitType(fsym, fsym.Init)
			}
			return TypeInfo{Class: ClassUnknown}, true
		}
	}
	return TypeInfo{}, false
}

// recordAliasGraphFieldFact records a graph-field Ref when the alias
// imports a module declaring a static graph with this field.
func (c *checker) recordAliasGraphFieldFact(v *ast.MemberExpr, imp *ImportRef) {
	if imp == nil {
		return
	}
	for _, s := range c.ix.Symbols() {
		if s.ID.Kind != KindGraph || s.ID.Module != imp.Module {
			continue
		}
		if fsym, ok := c.graphMemberSymbol(s, v.Name); ok && fsym.ID.Kind == KindField {
			c.recordRef(v, Ref{
				Kind:   RefGraphField,
				Graph:  s.ID.Name,
				Module: s.ID.Module,
				Span:   NameSpanOf(fsym),
			})
			return
		}
	}
}

func mirrorEnumItem(m *toolchain.Mirror, module, enumName, member string) (string, bool) {
	if m == nil || enumName == "" || member == "" {
		return "", false
	}
	// Prefer file-scoped values. Symbol/module identity may be basename-like
	// ("One", "One.fcc") or a path.
	if module != "" {
		cands := []string{module, filepath.Base(module), strings.TrimSuffix(filepath.Base(module), filepath.Ext(module))}
		seen := map[string]bool{}
		for _, c := range cands {
			if c == "" || seen[c] {
				continue
			}
			seen[c] = true
			if byFile, ok := m.EnumItemsByFile[c]; ok {
				if items, ok2 := byFile[enumName]; ok2 {
					if raw, ok3 := items[member]; ok3 && raw != "" {
						return raw, true
					}
				}
			}
			// Some callers store with .fcc suffix key.
			if !strings.HasSuffix(c, ".fcc") {
				if byFile, ok := m.EnumItemsByFile[c+".fcc"]; ok {
					if items, ok2 := byFile[enumName]; ok2 {
						if raw, ok3 := items[member]; ok3 && raw != "" {
							return raw, true
						}
					}
				}
			}
		}
	}
	if items, ok := m.EnumItems[enumName]; ok {
		if raw, ok2 := items[member]; ok2 && raw != "" {
			return raw, true
		}
	}
	return "", false
}
