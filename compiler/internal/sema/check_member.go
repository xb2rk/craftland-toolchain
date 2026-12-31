package sema

import (
	"path/filepath"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Member resolution: one checker-owned precedence algorithm
// in bindExpectedType/bindProperty order. The head is
// classified once (pure registry probes, no recording); the
// steps below then run in stock order, recording exactly as
// the former per-rule implementations did — a step that owns
// the member records and returns, a step that does not owns
// nothing and the next runs. expected carries the write-site
// type for func-value disambiguation (stock probe
// 2026-12-30). Sources per step: graphImport/
// bindEditorGraphField (alias steps), bindEvent, bindEnum,
// bindPropertyValue, bindGraphField/bindProperty (type head),
// bindProperty/bindVectorAxis/bindTupleField (typed object).

// memberHead is the one-time classification of a member
// expression's object. Probes are pure (ResolveTypeFull
// without span recording); owning steps re-resolve through
// c.resolveType at the same points the former rules did, so
// TypesBySpan/TypeOrder recording is unchanged.
type memberHead struct {
	id       *ast.IdentExpr // object ident, when the object is one
	shadowed bool
	isField  bool

	namedType   TypeHandle
	namedTarget SymbolID
	namedOK     bool // named-type probe resolved to a named target

	threeInner  *ast.MemberExpr
	threeHead   *ast.IdentExpr
	threeType   TypeHandle
	threeTarget SymbolID
	threeOK     bool
}

func (c *checker) classifyMemberHead(v *ast.MemberExpr) memberHead {
	var h memberHead
	if id, ok := v.Object.(*ast.IdentExpr); ok {
		h.id = id
		h.shadowed = c.localShadowed(id.Name)
		if c.fields != nil {
			_, h.isField = c.fields[id.Name]
		}
		if !h.shadowed && !h.isField {
			if th, ok := c.reg.resolveTypeFull(c.mod, ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: id.Name}}); ok {
				if target, isNamed := namedTarget(th); isNamed {
					h.namedType, h.namedTarget, h.namedOK = th, target, true
				}
			}
		}
	}
	if inner, ok := v.Object.(*ast.MemberExpr); ok {
		if head, ok2 := inner.Object.(*ast.IdentExpr); ok2 {
			h.threeInner, h.threeHead = inner, head
			if th, ok3 := c.reg.resolveTypeFull(c.mod, ast.DomainType{
				Qualifier: head.Name,
				Type:      ast.TypeRef{Kind: ast.TypeNamed, Name: inner.Name},
			}); ok3 {
				if target, isNamed := namedTarget(th); isNamed {
					h.threeType, h.threeTarget, h.threeOK = th, target, true
				}
			}
		}
	}
	return h
}

func (c *checker) resolveMemberValue(v *ast.MemberExpr, expected *TypeHandle) binding {
	head := c.classifyMemberHead(v)

	// Step 1: import-alias graph member (lib .fcg imports).
	// Instance projection preferred, static second; a found
	// graph missing the member diagnoses here.
	if head.id != nil && !head.shadowed {
		if im, isAlias := c.importAliasOf(head.id.Name); isAlias &&
			im.Module.Origin == OriginProject && filepath.Ext(im.Module.Path) == ".fcg" {
			gh := c.reg.graphHead(c.mod, c.ownerName(), head.id.Name, false)
			var tgt GraphTarget
			var found bool
			switch {
			case gh.HasInstance:
				tgt, found = gh.Instance, true
			case gh.HasStatic:
				tgt, found = gh.Static, true
			}
			if found {
				c.recordGraphHead(head.id, tgt)
				return c.graphMemberTail(v, head.id.Name, tgt, false, false, false, expected)
			}
		}
	}

	// Step 2: editor part-import alias to a declare graph.
	// Part imports carry a Name, so step 1 skipped them.
	if head.id != nil && !head.shadowed && !head.isField {
		if tgt, ok := c.reg.resolvePartImportGraph(c.mod, head.id.Name); ok {
			c.recordGraphHead(head.id, tgt)
			return c.graphMemberTail(v, head.id.Name, tgt, true, true, false, expected)
		}
	}

	// Step 3: qualified event value.
	if head.id != nil && !head.shadowed {
		if target, ok := c.resolveEventValue(head.id.Name, v.Name, v.NameSpan); ok {
			c.record(head.id, Resolved{})
			t := ScalarType(dialect.BuiltinEventID)
			b := valueBinding(NewEventValueRef(target), true, t)
			c.record(v, b.resolved())
			return b
		}
	}

	// Step 4: enum type head (Enum.Member). The recording
	// resolveType runs here even when the head turns out not
	// to be an enum, exactly as the former enum rule did;
	// step 6 records again on its own path.
	if head.id != nil && head.namedOK {
		if h, ok := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: head.id.Name}}); ok && head.namedTarget.Kind == KindEnum {
			c.recordRefType(head.id, h)
			return c.enumMemberBinding(v, head.id.Name, h, false)
		}
	}

	// Step 5: three-part Qual.Enum.Member / Qual.Component.Member.
	if head.threeInner != nil && head.threeOK {
		if h, ok := c.resolveType(ast.DomainType{
			Qualifier: head.threeHead.Name,
			Type:      ast.TypeRef{Kind: ast.TypeNamed, Name: head.threeInner.Name},
		}); ok {
			switch head.threeTarget.Kind {
			case KindEnum:
				c.record(head.threeInner, Resolved{Ref: NewTypeNameRef(head.threeTarget, head.threeInner.NameSpan), HasRef: true, Type: h, HasType: true})
				c.record(head.threeHead, Resolved{Type: h, HasType: true})
				return c.enumMemberBinding(v, head.threeInner.Name, h, true)
			case KindComponent:
				if _, ok2 := c.fieldOf(head.threeTarget, v.Name); ok2 {
					c.record(head.threeInner, Resolved{Ref: NewTypeNameRef(head.threeTarget, head.threeInner.NameSpan), HasRef: true, Type: h, HasType: true})
					c.record(head.threeHead, Resolved{Type: h, HasType: true})
					c.warnFieldOfOwner(head.threeTarget, v.Name, memberDotSpan(v))
					c.platformDiag(c.fieldPlatform(head.threeTarget, v.Name), PointPropertyRead, v.Name, v.NameSpan)
					t := ScalarType(dialect.BuiltinProperty)
					b := valueBinding(NewPropertyRef(head.threeTarget, v.Name, true), true, t)
					c.record(v, b.resolved())
					return b
				}
			}
		}
	}

	// Step 6: type head — Graph.Field / Component.Field on a
	// type-name head (static property reads).
	if head.id != nil && head.namedOK {
		if h, ok := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: head.id.Name}}); ok {
			switch head.namedTarget.Kind {
			case KindGraph:
				tgt := GraphTarget{Module: head.namedTarget.Module, Graph: head.namedTarget}
				if info, ok2 := c.reg.infoOf(head.namedTarget); ok2 && info.GraphDecl {
					tgt.Static = info.Static
				}
				c.recordRefType(head.id, h)
				return c.graphMemberTail(v, head.id.Name, tgt, false, false, true, expected)
			case KindComponent:
				if _, ok2 := c.fieldOf(head.namedTarget, v.Name); ok2 {
					c.recordRefType(head.id, h)
					c.warnFieldOfOwner(head.namedTarget, v.Name, memberDotSpan(v))
					c.platformDiag(c.fieldPlatform(head.namedTarget, v.Name), PointPropertyRead, v.Name, v.NameSpan)
					t := ScalarType(dialect.BuiltinProperty)
					b := valueBinding(NewPropertyRef(head.namedTarget, v.Name, true), true, t)
					c.record(v, b.resolved())
					return b
				}
			}
		}
	}

	// Step 6a: domain-as-value: Alias.Component in value
	// position resolves to a component declaration used
	// as a value (stock Error_DomainPassedAsValue at the
	// component name token, probe 2026-12-31 dp3). Enum
	// tails bind above as enum values; func tails bind
	// as func values through their own steps.
	if head.id != nil && !head.shadowed {
		if im, isAlias := c.importAliasOf(head.id.Name); isAlias {
			for _, e := range c.reg.Entries(KindComponent, v.Name) {
				if e.Symbol.ID.Module == im.Module {
					c.diagk(RuleSemaOperandInvalid, DiagKindDomainPassedAsValue, v.NameSpan, "Domain cannot be passed as a value: %s", v.Name)
					c.record(v, Resolved{})
					return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}
				}
			}
		}
	}

	// Step 6b: script func head (F.X member access on a
	// declared function name): stock ModifyScriptFunc at
	// the dot (probe 2026-12-31 da2).
	if head.id != nil && !head.shadowed && !head.isField && c.isScriptFuncName(head.id.Name) {
		c.diagk(RuleSemaAssignMismatch, DiagKindModifyScriptFunc, memberDotSpan(v), "Functions defined by scripts cannot be modified: %s", head.id.Name)
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}
	}

	// Step 7: typed receiver (tuple/vector/entity/named).
	if b, ok := c.memberOfTypedObject(v, expected); ok {
		return b
	}

	// Same per-function unresolved gate as bare names: a
	// failed head already consumed the function's one
	// unresolved diagnostic (stock probes 2026-12-31 u2).
	if !c.unresolvedSeen {
		c.unresolvedSeen = true
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.NameSpan, "unresolved member %s", v.Name)
	}
	c.record(v, Resolved{})
	return binding{Fail: bindUnresolved, Value: RuntimeValue(TypeHandle{})}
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

// graphMemberTail is the shared graph-member ending: field
// read, then (editor part-imports only) the snapshot field
// fallback, then func-as-value, else the missing-member
// diagnostic. keepSlot distinguishes alias paths (slot -1:
// member callees dispatch through the ref target) from
// type-head/typed-receiver paths (real graph func slot).
// The caller records the head node before calling.
func (c *checker) graphMemberTail(v *ast.MemberExpr, headName string, tgt GraphTarget, editor, editorFallback, keepSlot bool, expected *TypeHandle) binding {
	if ft, ok := c.graphFieldType(tgt, v.Name); ok {
		c.warnFieldOfOwner(tgt.Graph, v.Name, memberDotSpan(v))
		b := valueBinding(NewGraphFieldRef(tgt.Graph, v.Name, editor), true, ft)
		c.record(v, b.resolved())
		return b
	}
	if editorFallback {
		if _, ft, ok := c.reg.EditorGraphFieldByTarget(tgt.Graph, v.Name); ok && ft.Valid() {
			b := valueBinding(NewGraphFieldRef(tgt.Graph, v.Name, true), true, ft)
			c.record(v, b.resolved())
			return b
		}
	}
	if t, slot, ok := c.memberFuncValue(tgt.Graph, v.Name, expected); ok {
		if !keepSlot {
			slot = -1
		}
		b := valueBinding(NewFuncValueRef(tgt.Graph, slot), true, t)
		c.record(v, b.resolved())
		return b
	}
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.NameSpan, "graph %s has no member %s", headName, v.Name)
	c.record(v, Resolved{})
	return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}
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
	for _, gf := range c.reg.graphFuncCandidates(owner, name) {
		cands = append(cands, FuncValueCandidate{Slot: gf.slot, Sig: candToFuncPayload(gf.cand)})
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

// enumMissKey scopes the per-(file, function, enum)
// member-miss cap.
type enumMissKey struct {
	mod  Module
	enum SymbolID
	fn   contract.Span
}

// diagEnumMemberMiss reports a missing enum member at
// most once per (current file module, function, enum):
// later misses of the same enum in the same function
// stay silent, but each function reports its own first
// miss (stock probes 2026-12-31 e1/e3/f1-f3). The
// invalid-typed value still cascades downstream at
// later uses.
func (c *checker) diagEnumMemberMiss(enumID SymbolID, typeName, member string, span contract.Span) {
	if enumID.Module.Path != "" || enumID.Name != "" {
		if c.enumMissSeen == nil {
			c.enumMissSeen = map[enumMissKey]bool{}
		}
		key := enumMissKey{mod: c.mod, enum: enumID, fn: c.fnSpan}
		if c.enumMissSeen[key] {
			return
		}
		c.enumMissSeen[key] = true
	}
	// An enum miss is also a function-abort unresolved
	// failure: later decl-init cascades in this function
	// stay silent (probes 2026-12-31 e1/e3).
	c.unresolvedSeen = true
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, span, "enum %s has no member %s", typeName, member)
}

// enumMemberBinding resolves Type.Member against an enum
// type handle and records the RefEnumValue + element-enum
// fact. qualified marks three-part (Alias.Enum.Member)
// references: stock registers Enums only for those (probe
// 2026-12-30). The binding value carries the enum-item
// operand form.
func (c *checker) enumMemberBinding(v *ast.MemberExpr, typeName string, enumType TypeHandle, qualified bool) binding {
	item, ok := c.resolveEnumItem(typeName, v.Name, c.localShadowed(typeName))
	if !ok {
		enumID, _ := namedTarget(enumType)
		c.diagEnumMemberMiss(enumID, typeName, v.Name, v.NameSpan)
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}
	}
	// Element-enum facts are recorded centrally in
	// resolveEnumItem; no local record here.
	c.warnEnumMember(item, v.NameSpan)
	b := valueBinding(NewEnumValueRef(item.Enum, v.Name, item.Base, item.Value, qualified), true, enumType)
	b.Value = enumItemCastValue(item, enumType)
	c.record(v, b.resolved())
	return b
}

// fieldPlatform derives a property's platform from the
// declaring FIELD decorator. Component lookup unions across
// same-named cross-origin parts (Pattern A single owner in
// Registry.FieldPlatform).
func (c *checker) fieldPlatform(owner SymbolID, name string) Platform {
	return c.reg.fieldPlatform(owner, name)
}

func (c *checker) declPlatform(id SymbolID) Platform {
	info, ok := c.reg.infoOf(id)
	if !ok {
		return PlatformAny
	}
	return info.Platform
}

// fieldOf returns the declared type of a member field. Component
// lookup unions across same-named cross-origin parts (Pattern A
// single owner in Registry.FieldDecl).
func (c *checker) fieldOf(owner SymbolID, name string) (TypeHandle, bool) {
	declOwner, _, ok := c.reg.fieldDecl(owner, name)
	if !ok {
		return TypeHandle{}, false
	}
	fact, ok := c.reg.fieldFactIn(declOwner, name)
	if !ok || !fact.HasType {
		return TypeHandle{}, false
	}
	return fact.Type, true
}

// memberOfTypedObject is the typed-receiver step: tuple
// field, vector axis, entity-view accessor rules, then the
// named component/graph instance member.
func (c *checker) memberOfTypedObject(v *ast.MemberExpr, expected *TypeHandle) (binding, bool) {
	objT := c.checkExpr(v.Object)
	if !objT.Valid() {
		return binding{}, false
	}
	// Tuple field by declaration slot. A miss on a tuple
	// receiver is stock's specialized TupleFieldUndefined,
	// not a generic unresolved member.
	if target, isNamed := namedTarget(objT); isNamed && target.Kind == KindTuple {
		if ft, slot, ok := c.reg.tupleFieldType(objT, v.Name); ok {
			b := valueBinding(NewTupleFieldRef(target, v.Name, slot), true, ft)
			c.record(v, b.resolved())
			return b, true
		}
		c.diagk(RuleSemaOperandInvalid, DiagKindTupleFieldUndefined, v.NameSpan, "Tuple field is undefined:'%s' in tuple '%s'", v.Name, target.Name)
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
	}
	// Vector axis read.
	if car, ok := scalarCarrierOf(objT); ok {
		if axis, ok2 := dialect.ParseVectorAxis(v.Name); ok2 {
			if ft, ok3 := c.reg.vectorAxisType(objT, axis); ok3 {
				b := valueBinding(NewVectorAxisRef(car, axis), true, ft)
				c.record(v, b.resolved())
				return b, true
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
					return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
				}
				if argTarget.Kind != KindComponent && argTarget.Kind != KindGraph {
					// entity<Arg> where Arg is neither a
					// graph nor a component (enum, tuple,
					// funcpoint, alias...): stock
					// Error_NotAGraphOrComponent at the
					// Arg type token (probes 2026-12-31).
					span := memberDotSpan(v)
					if gp := unwrapGenericPostfix(v.Object); gp != nil && len(gp.Args) == 1 {
						span = gp.Args[0].Span()
					}
					c.diagk(RuleSemaUnresolvedName, DiagKindNotAGraphOrComponent, span, "%s should be a script or component", c.reg.typeIdentity(p.Args[0]))
					c.record(v, Resolved{})
					return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
				}
				return c.memberOfNamedBinding(v, argTarget, expected)
			}
		}
	}
	// Named component/graph instance member.
	if target, isNamed := namedTarget(objT); isNamed {
		return c.memberOfNamedBinding(v, target, expected)
	}
	// Any other valid receiver (scalar, bare entity,
	// collection): stock rejects the access itself as an
	// unsupported dynamic reference rather than an
	// unresolved name (probes 2026-12-31).
	c.diagk(RuleSemaUnresolvedName, DiagKindUnsupportedDynamicRef, memberDotSpan(v),
		"Unsupported attribute access method, did you miss the component declaration? eg: entityVarName<ComponentType>.Prop or ComponentType.Prop, %s",
		renderMemberChain(v.Object)+"."+v.Name)
	c.record(v, Resolved{})
	return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
}

// renderMemberChain renders ident-chain object expressions
// for diagnostic messages (n.Foo, a.b[0].Foo shapes).
func renderMemberChain(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.IdentExpr:
		return t.Name
	case *ast.MemberExpr:
		return renderMemberChain(t.Object) + "." + t.Name
	case *ast.IndexExpr:
		return renderMemberChain(t.Object) + "[...]"
	case *ast.ParenExpr:
		return renderMemberChain(t.Value)
	case *ast.GenericPostfixExpr:
		return renderMemberChain(t.Object) + "<...>"
	}
	return "?"
}

// unwrapGenericPostfix returns the GenericPostfixExpr
// under any parentheses, or nil.
func unwrapGenericPostfix(e ast.Expr) *ast.GenericPostfixExpr {
	for {
		if p, ok := e.(*ast.ParenExpr); ok {
			e = p.Value
			continue
		}
		gp, _ := e.(*ast.GenericPostfixExpr)
		return gp
	}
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

// memberOfNamedBinding resolves a member on a named
// component/graph target reached through a typed receiver.
// Unmatched members stay unhandled (the caller diagnoses).
func (c *checker) memberOfNamedBinding(v *ast.MemberExpr, target SymbolID, expected *TypeHandle) (binding, bool) {
	switch target.Kind {
	case KindComponent:
		if ft, ok := c.fieldOf(target, v.Name); ok {
			c.warnFieldOfOwner(target, v.Name, memberDotSpan(v))
			c.platformDiag(c.fieldPlatform(target, v.Name), PointPropertyRead, v.Name, v.NameSpan)
			b := valueBinding(NewPropertyRef(target, v.Name, false), true, ft)
			c.record(v, b.resolved())
			return b, true
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.NameSpan, "The identifier is undefined:'%s' in component '%s'", v.Name, target.Name)
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
	case KindGraph:
		tgt := GraphTarget{Module: target.Module, Graph: target}
		if info, ok := c.reg.infoOf(target); ok && info.GraphDecl {
			tgt.Static = info.Static
		}
		if ft, ok := c.graphFieldType(tgt, v.Name); ok {
			c.warnFieldOfOwner(target, v.Name, memberDotSpan(v))
			b := valueBinding(NewGraphFieldRef(target, v.Name, false), true, ft)
			c.record(v, b.resolved())
			return b, true
		}
		if t, slot, ok := c.memberFuncValue(target, v.Name, expected); ok {
			b := valueBinding(NewFuncValueRef(target, slot), true, t)
			c.record(v, b.resolved())
			return b, true
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.NameSpan, "The identifier is undefined:'%s' in graph '%s'", v.Name, target.Name)
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
	case KindEnum:
		// Member access on an enum-typed VALUE (e.A where
		// e is an enum var): stock NotSupportFeature at
		// the dot (probe 2026-12-31 da4); the anchor is
		// the member name span (parser spans for typed
		// receivers place it one past the dot helper).
		c.diagk(RuleSemaOperandInvalid, DiagKindEnumValueAccess, v.NameSpan, "enum value member access is not supported")
		c.record(v, Resolved{})
		return binding{Fail: bindNoMember, Value: RuntimeValue(TypeHandle{})}, true
	}
	return binding{}, false
}
