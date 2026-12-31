package sema

import (
	"path/filepath"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// memberCtx is the per-question input of member resolution:
// the checker plus the member expression being resolved.
// expected carries the write-site type when the member is
// checked against one (return/decl-init/call-arg): func-value
// members disambiguate against it (stock probe 2026-12-30).
type memberCtx struct {
	c        *checker
	v        *ast.MemberExpr
	expected *TypeHandle
}

// memberRulesList is the ordered table of member resolution on
// the shared contract runner, in
// bindExpectedType/bindProperty order. A row reports handled
// when it owns the member (even when it diagnoses); the first
// handling row wins. The table is built per call: a package
// var would form an initialization cycle through checkExpr.
func memberRulesList() []contract.Row[memberCtx, TypeHandle] {
	return []contract.Row[memberCtx, TypeHandle]{
		{Rule: contract.Rule{ID: "member-import-alias", Why: "alias-qualified project/editor graph member", Source: "graphImport/bindEditorGraphField"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberImportAlias(x.v, x.expected) }},
		{Rule: contract.Rule{ID: "member-editor-part-import", Why: "part-import alias to an editor declare graph", Source: "bindEditorGraphField"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberEditorPartImport(x.v, x.expected) }},
		{Rule: contract.Rule{ID: "member-qualified-event", Why: "qualified event value", Source: "bindEvent"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberQualifiedEvent(x.v) }},
		{Rule: contract.Rule{ID: "member-enum-head", Why: "Enum.Member on a type-name head", Source: "bindEnum"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberEnumHead(x.v) }},
		{Rule: contract.Rule{ID: "member-three-part", Why: "Qual.Enum.Member / Qual.Component.Member", Source: "bindEnum/bindPropertyValue"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberThreePart(x.v) }},
		{Rule: contract.Rule{ID: "member-type-head", Why: "Graph.Field / Component.Field on a type-name head", Source: "bindGraphField/bindPropertyValue static"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberTypeHead(x.v, x.expected) }},
		{Rule: contract.Rule{ID: "member-typed-object", Why: "field/property/axis on a typed receiver", Source: "bindProperty/bindVectorAxis/bindTupleField/bindGraphField"}, Try: func(x memberCtx) (TypeHandle, bool) { return x.c.ruleMemberTypedObject(x.v, x.expected) }},
	}
}

// checkMember resolves a member expression through the ordered
// rule table. Unresolved members are diagnostics, never a
// silent unknown type (the corpus-gate fallback deliberately
// not taken).
func (c *checker) checkMember(v *ast.MemberExpr) TypeHandle {
	return c.checkMemberExpected(v, nil)
}

// checkMemberExpected is checkMember with the write-site
// expected type threaded to the func-value rules.
func (c *checker) checkMemberExpected(v *ast.MemberExpr, expected *TypeHandle) TypeHandle {
	if t, _, handled := contract.RunOrdered(memberCtx{c: c, v: v, expected: expected}, memberRulesList()); handled {
		return t
	}
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.NameSpan, "unresolved member %s", v.Name)
	c.record(v, Resolved{})
	return TypeHandle{}
}

func (c *checker) recordRefType(e ast.Expr, t TypeHandle) {
	c.record(e, Resolved{Type: t, HasType: t.Valid()})
}

// importAliasOf returns the unique library import bound to
// alias in the current module, when it is a lib (not part)
// import.
func (c *checker) importAliasOf(alias string) (ResolvedImport, bool) {
	var found *ResolvedImport
	for _, im := range c.reg.ImportsOf(c.mod) {
		if im.Import == nil || im.Import.Alias != alias || im.Import.Name != "" {
			continue
		}
		if found != nil {
			return ResolvedImport{}, false
		}
		cp := im
		found = &cp
	}
	if found == nil {
		return ResolvedImport{}, false
	}
	return *found, true
}

func (c *checker) ruleMemberImportAlias(v *ast.MemberExpr, expected *TypeHandle) (TypeHandle, bool) {
	id, ok := v.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return TypeHandle{}, false
	}
	im, isAlias := c.importAliasOf(id.Name)
	if !isAlias {
		return TypeHandle{}, false
	}
	// Editor part-imports are handled by ruleMemberEditorPartImport
	// below (part imports carry a Name, so importAliasOf skipped
	// them); lib imports here.
	if im.Module.Origin != OriginProject || filepath.Ext(im.Module.Path) != ".fcg" {
		return TypeHandle{}, false
	}
	owner := c.ownerName()
	for _, instance := range []bool{true, false} {
		tgt, ok := c.reg.ResolveGraphImport(c.mod, owner, id.Name, instance, false)
		if !ok {
			continue
		}
		c.recordGraphHead(id, tgt)
		if ft, ok2 := c.graphFieldType(tgt, v.Name); ok2 {
			c.record(v, Resolved{Ref: NewGraphFieldRef(tgt.Graph, v.Name, false), HasRef: true, Type: ft, HasType: true})
			return ft, true
		}
		if t, _, ok2 := c.memberFuncValue(tgt.Graph, v.Name, expected); ok2 {
			c.record(v, Resolved{Ref: NewFuncValueRef(tgt.Graph, -1), HasRef: true, Type: t, HasType: true})
			return t, true
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.NameSpan, "graph %s has no member %s", id.Name, v.Name)
		c.record(v, Resolved{})
		return TypeHandle{}, true
	}
	return TypeHandle{}, false
}

// ruleMemberEditorPartImport owns `Alias.Field` where Alias is
// a part-import alias to an editor declare graph (stock
// EditorGenLib graphs such as AnimRes): the head resolves
// through the registry's part-import binding, the field type
// through the GraphResolver (declare-prop source), falling
// back to the Build-time snapshot join (Pattern C). A missing
// member diagnoses here ("graph %s has no member") rather than
// falling through to later rules that would misread the alias
// as a type head. bindEditorGraphField.
func (c *checker) ruleMemberEditorPartImport(v *ast.MemberExpr, expected *TypeHandle) (TypeHandle, bool) {
	id, ok := v.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return TypeHandle{}, false
	}
	if c.fields != nil {
		if _, isField := c.fields[id.Name]; isField {
			return TypeHandle{}, false
		}
	}
	tgt, ok := c.reg.ResolvePartImportGraph(c.mod, id.Name)
	if !ok {
		return TypeHandle{}, false
	}
	c.recordGraphHead(id, tgt)
	if ft, ok2 := c.graphFieldType(tgt, v.Name); ok2 {
		c.record(v, Resolved{Ref: NewGraphFieldRef(tgt.Graph, v.Name, true), HasRef: true, Type: ft, HasType: true})
		return ft, true
	}
	if _, ft, ok2 := c.reg.EditorGraphFieldByTarget(tgt.Graph, v.Name); ok2 && ft.Valid() {
		c.record(v, Resolved{Ref: NewGraphFieldRef(tgt.Graph, v.Name, true), HasRef: true, Type: ft, HasType: true})
		return ft, true
	}
	if t, _, ok2 := c.memberFuncValue(tgt.Graph, v.Name, expected); ok2 {
		c.record(v, Resolved{Ref: NewFuncValueRef(tgt.Graph, -1), HasRef: true, Type: t, HasType: true})
		return t, true
	}
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.NameSpan, "graph %s has no member %s", id.Name, v.Name)
	c.record(v, Resolved{})
	return TypeHandle{}, true
}

func (c *checker) recordGraphHead(id *ast.IdentExpr, tgt GraphTarget) {
	t := ScalarType(dialect.BuiltinScriptID)
	if tgt.Static {
		t = ScalarType(dialect.BuiltinStaticScriptID)
	}
	c.record(id, Resolved{Ref: NewGraphRef(tgt.Graph, tgt.Static), HasRef: true, Type: t, HasType: true})
}

// memberFuncValue resolves a graph member func used as a
// value: func type + slot among the graph's funcs. Selection
// mirrors DisambiguateFuncValue (stock probe 2026-12-30): an
// expected func type filters candidates by signature, a
// unique candidate binds even when its signature differs
// (strict write positions reject later), and multiple
// unfiltered matches fail closed instead of silently taking
// the first overload.
func (c *checker) memberFuncValue(owner SymbolID, name string, expected *TypeHandle) (TypeHandle, int, bool) {
	var cands []FuncValueCandidate
	slot := 0
	for _, m := range c.reg.MembersOf(owner) {
		if m.ID.Kind != KindFunc {
			continue
		}
		if m.ID.Name == name {
			if cand, ok := c.reg.CandidateFromDecl(m.ID); ok {
				cands = append(cands, FuncValueCandidate{Slot: slot, Sig: candToFuncPayload(cand)})
			}
		}
		slot++
	}
	if len(cands) == 0 {
		return TypeHandle{}, -1, false
	}
	var expPayload *FuncTypePayload
	if expected != nil && expected.Valid() && expected.Class == TypeFunc {
		if p, ok := expected.Payload.(*FuncTypePayload); ok {
			expPayload = p
		}
	}
	idx, status := DisambiguateFuncValue(cands, expPayload)
	if status != MatchFound || idx < 0 || idx >= len(cands) {
		return TypeHandle{}, -1, false
	}
	sig := cands[idx].Sig
	return FuncType(sig.Async, sig.Params, sig.Result, sig.HasResult), cands[idx].Slot, true
}

func (c *checker) ruleMemberQualifiedEvent(v *ast.MemberExpr) (TypeHandle, bool) {
	id, ok := v.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return TypeHandle{}, false
	}
	target, ok := c.resolveEventValue(id.Name, v.Name, v.NameSpan)
	if !ok {
		return TypeHandle{}, false
	}
	c.record(id, Resolved{})
	t := ScalarType(dialect.BuiltinEventID)
	c.record(v, Resolved{Ref: NewEventValueRef(target), HasRef: true, Type: t, HasType: true})
	return t, true
}

// enumMember resolves Type.Member against an enum type handle
// and records the RefEnumValue + element-enum fact. qualified
// marks three-part (Alias.Enum.Member) references: stock
// registers Enums only for those (probe 2026-12-30).
func (c *checker) enumMember(v *ast.MemberExpr, typeName string, enumType TypeHandle, qualified bool) (TypeHandle, bool) {
	item, ok := c.resolveEnumItem(typeName, v.Name, c.localShadowed(typeName))
	if !ok {
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.NameSpan, "enum %s has no member %s", typeName, v.Name)
		c.record(v, Resolved{})
		return TypeHandle{}, true
	}
	// Element-enum facts are recorded centrally in
	// resolveEnumItem; no local record here.
	c.record(v, Resolved{Ref: NewEnumValueRef(item.Enum, v.Name, item.Base, item.Value, qualified), HasRef: true, Type: enumType, HasType: true})
	return enumType, true
}

func (c *checker) ruleMemberEnumHead(v *ast.MemberExpr) (TypeHandle, bool) {
	id, ok := v.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return TypeHandle{}, false
	}
	if c.fields != nil {
		if _, isField := c.fields[id.Name]; isField {
			return TypeHandle{}, false
		}
	}
	h, ok := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: id.Name}})
	if !ok {
		return TypeHandle{}, false
	}
	target, isNamed := namedTarget(h)
	if !isNamed || target.Kind != KindEnum {
		return TypeHandle{}, false
	}
	c.recordRefType(id, h)
	return c.enumMember(v, id.Name, h, false)
}

func (c *checker) ruleMemberThreePart(v *ast.MemberExpr) (TypeHandle, bool) {
	inner, ok := v.Object.(*ast.MemberExpr)
	if !ok {
		return TypeHandle{}, false
	}
	head, ok := inner.Object.(*ast.IdentExpr)
	if !ok {
		return TypeHandle{}, false
	}
	h, ok := c.resolveType(ast.DomainType{
		Qualifier: head.Name,
		Type:      ast.TypeRef{Kind: ast.TypeNamed, Name: inner.Name},
	})
	if !ok {
		return TypeHandle{}, false
	}
	target, isNamed := namedTarget(h)
	if !isNamed {
		return TypeHandle{}, false
	}
	if target.Kind == KindEnum {
		c.record(inner, Resolved{Ref: NewTypeNameRef(target, inner.NameSpan), HasRef: true, Type: h, HasType: true})
		c.record(head, Resolved{Type: h, HasType: true})
		return c.enumMember(v, inner.Name, h, true)
	}
	if target.Kind == KindComponent {
		if _, ok2 := c.fieldOf(target, v.Name); ok2 {
			c.record(inner, Resolved{Ref: NewTypeNameRef(target, inner.NameSpan), HasRef: true, Type: h, HasType: true})
			c.record(head, Resolved{Type: h, HasType: true})
			c.platformDiag(c.fieldPlatform(target, v.Name), PointPropertyRead, v.Name, v.NameSpan)
			t := ScalarType(dialect.BuiltinProperty)
			c.record(v, Resolved{Ref: NewPropertyRef(target, v.Name, true), HasRef: true, Type: t, HasType: true})
			return t, true
		}
	}
	return TypeHandle{}, false
}

// fieldPlatform derives a property's platform from the
// declaring FIELD decorator. Component lookup unions across
// same-named cross-origin parts (Pattern A single owner in
// Registry.FieldPlatform).
func (c *checker) fieldPlatform(owner SymbolID, name string) Platform {
	return c.reg.FieldPlatform(owner, name)
}

func (c *checker) declPlatform(id SymbolID) Platform {
	switch d := c.reg.declOf(id).(type) {
	case *ast.ComponentDecl:
		return PlatformFromDecorators(d.Decorators)
	case *ast.GraphDecl:
		return GraphPlatform(d.Decorators)
	case *ast.FuncDecl:
		return PlatformFromDecorators(d.Decorators)
	case *ast.FuncHeaderDecl:
		return PlatformFromDecorators(d.Decorators)
	}
	return PlatformAny
}

// fieldOf returns the declared type of a member field. Component
// lookup unions across same-named cross-origin parts (Pattern A
// single owner in Registry.FieldDecl).
func (c *checker) fieldOf(owner SymbolID, name string) (TypeHandle, bool) {
	declOwner, fd, ok := c.reg.FieldDecl(owner, name)
	if !ok {
		return TypeHandle{}, false
	}
	return c.reg.ResolveTypeFull(moduleOf(declOwner), *fd.Type)
}

func (c *checker) ruleMemberTypeHead(v *ast.MemberExpr, expected *TypeHandle) (TypeHandle, bool) {
	id, ok := v.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return TypeHandle{}, false
	}
	if c.fields != nil {
		if _, isField := c.fields[id.Name]; isField {
			return TypeHandle{}, false
		}
	}
	h, ok := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: id.Name}})
	if !ok {
		return TypeHandle{}, false
	}
	target, isNamed := namedTarget(h)
	if !isNamed {
		return TypeHandle{}, false
	}
	switch target.Kind {
	case KindGraph:
		tgt := GraphTarget{Module: moduleOf(target), Graph: target}
		if d, ok2 := c.reg.declOf(target).(*ast.GraphDecl); ok2 {
			tgt.Static = d.Static
		}
		c.recordRefType(id, h)
		if ft, ok2 := c.graphFieldType(tgt, v.Name); ok2 {
			c.record(v, Resolved{Ref: NewGraphFieldRef(target, v.Name, false), HasRef: true, Type: ft, HasType: true})
			return ft, true
		}
		if t, slot, ok2 := c.memberFuncValue(target, v.Name, expected); ok2 {
			c.record(v, Resolved{Ref: NewFuncValueRef(target, slot), HasRef: true, Type: t, HasType: true})
			return t, true
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.NameSpan, "graph %s has no member %s", id.Name, v.Name)
		c.record(v, Resolved{})
		return TypeHandle{}, true
	case KindComponent:
		if _, ok2 := c.fieldOf(target, v.Name); ok2 {
			c.recordRefType(id, h)
			c.platformDiag(c.fieldPlatform(target, v.Name), PointPropertyRead, v.Name, v.NameSpan)
			t := ScalarType(dialect.BuiltinProperty)
			c.record(v, Resolved{Ref: NewPropertyRef(target, v.Name, true), HasRef: true, Type: t, HasType: true})
			return t, true
		}
	}
	return TypeHandle{}, false
}

func (c *checker) ruleMemberTypedObject(v *ast.MemberExpr, expected *TypeHandle) (TypeHandle, bool) {
	objT := c.checkExpr(v.Object)
	if !objT.Valid() {
		return TypeHandle{}, false
	}
	// Tuple field by declaration slot.
	if _, isNamed := namedTarget(objT); isNamed {
		if ft, slot, ok := c.reg.TupleFieldType(objT, v.Name); ok {
			target, _ := namedTarget(objT)
			c.record(v, Resolved{Ref: NewTupleFieldRef(target, v.Name, slot), HasRef: true, Type: ft, HasType: true})
			return ft, true
		}
	}
	// Vector axis read.
	if car, ok := scalarCarrierOf(objT); ok {
		if axis, ok2 := dialect.ParseVectorAxis(v.Name); ok2 {
			if ft, ok3 := c.reg.VectorAxisType(objT, axis); ok3 {
				_ = car
				c.record(v, Resolved{Ref: NewVectorAxisRef(car, axis), HasRef: true, Type: ft, HasType: true})
				return ft, true
			}
		}
	}
	// Entity-view receivers: entity<Comp>.Prop / entity<Graph>.F.
	if objT.Class == TypeGeneric {
		if p, ok := objT.Payload.(*GenericTypePayload); ok && p.Family == dialect.FamilyEntity && len(p.Args) == 1 {
			if argTarget, isNamed := namedTarget(p.Args[0]); isNamed {
				// Component fields are reachable only through
				// the accessor form e<Comp>.Field; a plain
				// e.Field on an entity<Comp> value is stock
				// Error_UnsupportedDynamicRef (probe
				// 2026-12-30). The accessor object is a
				// GenericPostfixExpr (possibly parenthesized);
				// both forms otherwise share the same handle.
				if argTarget.Kind == KindComponent && !isAccessorObject(v.Object) {
					c.diagk(RuleSemaOperandInvalid, DiagKindComponentAccess, v.NameSpan, "component field %s requires the <Comp> accessor", v.Name)
					c.record(v, Resolved{})
					return TypeHandle{}, true
				}
				return c.memberOfNamed(v, argTarget, v.Object, expected)
			}
		}
	}
	// Named component/graph instance member.
	if target, isNamed := namedTarget(objT); isNamed {
		return c.memberOfNamed(v, target, v.Object, expected)
	}
	return TypeHandle{}, false
}

// isAccessorObject reports whether a member object is in
// accessor form (e<Comp>, possibly parenthesized) as opposed
// to a plain entity-typed value.
func isAccessorObject(e ast.Expr) bool {
	for {
		if p, ok := e.(*ast.ParenExpr); ok {
			e = p.Value
			continue
		}
		_, ok := e.(*ast.GenericPostfixExpr)
		return ok
	}
}

// memberOfNamed resolves a member on a named component/graph
// target reached through a typed receiver.
func (c *checker) memberOfNamed(v *ast.MemberExpr, target SymbolID, receiver ast.Expr, expected *TypeHandle) (TypeHandle, bool) {
	switch target.Kind {
	case KindComponent:
		if ft, ok := c.fieldOf(target, v.Name); ok {
			c.platformDiag(c.fieldPlatform(target, v.Name), PointPropertyRead, v.Name, v.NameSpan)
			c.record(v, Resolved{Ref: NewPropertyRef(target, v.Name, false), HasRef: true, Type: ft, HasType: true})
			return ft, true
		}
	case KindGraph:
		tgt := GraphTarget{Module: moduleOf(target), Graph: target}
		if d, ok := c.reg.declOf(target).(*ast.GraphDecl); ok {
			tgt.Static = d.Static
		}
		if ft, ok := c.graphFieldType(tgt, v.Name); ok {
			c.record(v, Resolved{Ref: NewGraphFieldRef(target, v.Name, false), HasRef: true, Type: ft, HasType: true})
			return ft, true
		}
		if t, slot, ok := c.memberFuncValue(target, v.Name, expected); ok {
			c.record(v, Resolved{Ref: NewFuncValueRef(target, slot), HasRef: true, Type: t, HasType: true})
			return t, true
		}
	case KindTuple:
		// Tuple receivers are handled by TupleFieldType in
		// the caller (needs the receiver handle, not just id).
		_ = receiver
	}
	return TypeHandle{}, false
}
