package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

// checkMember resolves a member access. Precedence stages, in
// order (each stage is locked by a fixture; reordering requires
// updating the stage list here and the fixtures):
//
//  1. import-alias head (checkMemberAlias): graph-field fact,
//     event value, aliased graph field (wins over same-named
//     type), type/graph-ref value, aliased-graph member.
//  2. unqualified event value (Qual.Event).
//  3. enum member on a type-name head.
//  4. local/field receiver members (lookupLocal, fields).
//  5. graph-typed owner members (Graph.Field/Func).
//  6. static property on component type name.
//  7. three-part qualified enum/property (Qual.Type.Member).
//  8. receiver expression members (typed symbol, tuple slot).
//  9. entity-generic receiver (recv<Comp>.Prop, alias graphs,
//     builtin prop IDs).
//  10. syntactic postfix fallback (bare-entity recv<Comp>.Prop).
//  11. vector axis read.
//  12. unknown (accepted silently for corpus compat).
func (c *checker) checkMember(v *ast.MemberExpr) TypeInfo {
	// Module-qualified type access: Game.E (then .A chains onto it).
	if id, ok := v.Object.(*ast.IdentExpr); ok {
		if imp, isAlias := c.ix.importByAlias(c.fid(), id.Name); isAlias {
			return c.checkMemberAlias(v, id, imp)
		}
		// Qualified event value: Qual.Event (V1 bindEvent qualifier path).
		if res := c.ix.ResolveCallable(c.fid(), id.Name, v.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEvent {
			c.recordEventRef(v, res.Symbol)
			return c.classify(builtinTypeRef(dialect.BuiltinEventID))
		}
		// Enum member: Object is a type name resolving to an enum.
		typeRes := c.ix.ResolveType(c.fid(), "", id.Name)
		if typeRes.Found && typeRes.Symbol != nil && typeRes.Symbol.ID.Kind == KindEnum {
			for _, m := range typeRes.Symbol.EnumMembers {
				if m.Name == v.Name {
					c.recordEnumRef(v, typeRes.Symbol, v.Name)
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: id.Name}})
				}
			}
			c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", id.Name, v.Name)
			return TypeInfo{Class: ClassUnknown}
		}
		if t, ok := c.lookupLocal(id.Name); ok {
			// Record the object type for lowering: this IdentExpr node
			// is never revisited through checkExpr on these paths.
			if c.exprTypes != nil {
				c.exprTypes[v.Object] = t
			}
			c.recordRef(v.Object, Ref{Kind: RefLocalSlot})
			if t.Symbol != nil {
				if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
					if t.Symbol.ID.Kind == KindTuple || t.Symbol.ID.Kind == KindComponent || t.Symbol.ID.Kind == KindGraph {
						c.recordGenericMemberRef(v, t.Symbol)
					}
					return ft
				}
			}
		}
		if c.fields != nil {
			if t, ok := c.fields[id.Name]; ok {
				if c.exprTypes != nil {
					c.exprTypes[v.Object] = t
				}
				c.recordRef(v.Object, Ref{Kind: RefSelfField, Span: selfFieldSpan(c.graph, id.Name)})
				if t.Symbol != nil {
					if ft, found := c.fieldTypeOf(t.Symbol, v.Name); found {
						if t.Symbol.ID.Kind == KindTuple || t.Symbol.ID.Kind == KindComponent || t.Symbol.ID.Kind == KindGraph {
							c.recordGenericMemberRef(v, t.Symbol)
						}
						return ft
					}
				}
			}
		}
		if typeRes.Found && typeRes.Symbol != nil {
			// Graph-typed owner: OtherGraph.Field / OtherGraph.Func()
			if typeRes.Symbol.ID.Kind == KindGraph {
				if ft, found := c.graphMemberType(typeRes.Symbol, v.Name); found {
					if fsym, ok := c.graphMemberSymbol(typeRes.Symbol, v.Name); ok && fsym.ID.Kind == KindFunc {
						c.recordRef(v, Ref{Kind: RefFuncValue, Module: typeRes.Symbol.ID.Module, Graph: typeRes.Symbol.ID.Name, FuncName: v.Name, Span: NameSpanOf(fsym)})
					} else if ok && fsym.ID.Kind == KindField {
						c.recordRef(v, Ref{Kind: RefGraphField, Graph: typeRes.Symbol.ID.Name, Module: typeRes.Symbol.ID.Module, Span: NameSpanOf(fsym)})
					}
					return ft
				}
			}
			// Static property access on a component/tuple type name
			// (Transform.Position, SkyBox.LightColor) yields a Property
			// handle, not the field value type (V1 bindPropertyValue
			// static path; V2 expr.go:137-142).
			if typeRes.Symbol.ID.Kind == KindComponent {
				if _, found := c.fieldTypeOf(typeRes.Symbol, v.Name); found {
					c.recordRef(v, c.propertyRef(typeRes.Symbol.ID.Name, v.Name, RefPropertyValue))
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
				}
			}
		}
	}
	// Three-part qualified enum: Qual.Enum.Member (e.g.
	// Camera.CameraTransitionType.Smooth).
	if inner, ok := v.Object.(*ast.MemberExpr); ok {
		if head, ok := inner.Object.(*ast.IdentExpr); ok {
			if res := c.ix.ResolveType(c.fid(), head.Name, inner.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEnum {
				for _, m := range res.Symbol.EnumMembers {
					if m.Name == v.Name {
						c.recordEnumRef(v, res.Symbol, v.Name)
						return c.classify(ast.DomainType{Type: ast.TypeRef{Name: inner.Name}})
					}
				}
				c.diag(contract.RuleSemaUnresolvedName, v.Span_, "enum %s has no member %s", inner.Name, v.Name)
				return TypeInfo{Class: ClassUnknown}
			}
			if res := c.ix.ResolveType(c.fid(), head.Name, inner.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindComponent {
				if _, found := c.fieldTypeOf(res.Symbol, v.Name); found {
					c.recordRef(v, c.propertyRef(res.Symbol.ID.Name, v.Name, RefPropertyValue))
					return c.classify(ast.DomainType{Type: ast.TypeRef{Name: "Property"}})
				}
			}
		}
	}
	objT := c.checkExpr(v.Object)
	if objT.Symbol != nil {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			if objT.Symbol.ID.Kind == KindTuple || objT.Symbol.ID.Kind == KindComponent || objT.Symbol.ID.Kind == KindGraph {
				c.recordGenericMemberRef(v, objT.Symbol)
			}
			return ft
		}
	}
	// Tuple element member: obj.Field where obj type is a tuple.
	if objT.Symbol != nil && objT.Symbol.ID.Kind == KindTuple {
		if ft, found := c.fieldTypeOf(objT.Symbol, v.Name); found {
			c.recordGenericMemberRef(v, objT.Symbol)
			return ft
		}
	}
	// Entity-generic receiver: recv<Comp>.Prop — the component symbol
	// rides on the generic argument, not on the entity TypeInfo.
	if objT.Class == ClassGeneric && objT.Family == ast.FamilyEntity && len(objT.Args) > 0 {
		sym := objT.Args[0].Symbol
		if sym != nil {
			if ft, found := c.fieldTypeOf(sym, v.Name); found {
				c.recordGenericMemberRef(v, sym)
				return ft
			}
		}
		// The generic arg may have resolved to an unrelated same-named
		// editor/mirror symbol while the written name is an import
		// alias for a graph (player<Bag>.Bag_BottomList).
		if g, ok := c.ix.graphOfAlias(c.fid(), objT.Args[0].Name); ok && (sym == nil || g.ID != sym.ID) {
			if ft, found := c.fieldTypeOf(g, v.Name); found {
				c.recordGenericMemberRef(v, g)
				return ft
			}
		}
		// Builtin component property (Transform.Position): the mirror
		// component carries the prop ID but no declared type here, so
		// fieldTypeOf misses; the baked ID is still the resolution.
		if pid, ok := c.ix.resolvePropID(objT.Args[0].Name, v.Name); ok {
			c.recordRef(v, Ref{Kind: RefPropertyRead, Component: objT.Args[0].Name, ID: pid, HasID: true})
			return TypeInfo{Class: ClassUnknown}
		}
	}
	// Syntactic postfix fallback: recv<Comp>.Prop where recv is a bare
	// entity (not entity<...>), so the generic-postfix type retarget
	// above never produced an entity-generic objT. Resolve through the
	// written generic argument directly (same precedence as the
	// entity-generic branch: alias graph, declared symbol, prop ID).
	if gp, ok := v.Object.(*ast.GenericPostfixExpr); ok && len(gp.Args) == 1 {
		arg := gp.Args[0]
		argName := arg.Type.Name
		if arg.Qualifier == "" {
			if g, ok2 := c.ix.graphOfAlias(c.fid(), argName); ok2 {
				if ft, found := c.fieldTypeOf(g, v.Name); found {
					c.recordGenericMemberRef(v, g)
					return ft
				}
			}
		}
		if res := c.ix.ResolveType(c.fid(), arg.Qualifier, argName); res.Found && res.Symbol != nil {
			if ft, found := c.fieldTypeOf(res.Symbol, v.Name); found {
				c.recordGenericMemberRef(v, res.Symbol)
				return ft
			}
		}
		if pid, ok2 := c.ix.resolvePropID(argName, v.Name); ok2 {
			c.recordRef(v, Ref{Kind: RefPropertyRead, Component: argName, ID: pid, HasID: true})
			return TypeInfo{Class: ClassUnknown}
		}
	}
	// Vector axis read on a typed vector value: obj.X/Y/Z.
	if ax, ok := vectorAxisOf(objT, v.Name); ok {
		c.recordRef(v, Ref{Kind: RefVectorAxis, VectorHead: objT.Builtin, Axis: ax})
		info, _ := builtinScalarInfo(dialect.BuiltinFloat)
		return info
	}
	// Unknown members on entity/editor values are not modeled in
	// this slice; accepting them here keeps the corpus gate at
	// zero false positives while member resolution is completed.
	return TypeInfo{Class: ClassUnknown}
}

// checkMemberAlias resolves `Alias.Member` where Alias is an import
// alias. Stage order (locked by fixtures; see checkMember doc):
//  1. record aliased graph-field fact for emit;
//  2. event value;
//  3. aliased graph field type (wins over same-named type);
//  4. type-name / graph-ref value;
//  5. aliased-graph member via graphOfAlias;
//  6. editor/lib alias field scan (same source as stage 1).
func (c *checker) checkMemberAlias(v *ast.MemberExpr, id *ast.IdentExpr, imp *ImportRef) TypeInfo {
	// Stage 1: Alias-qualified graph field (Res.Prefab, Notify.STYLE_X):
	// record the typed fact so emit can lower GetGraphProperty
	// without re-resolving the alias.
	c.recordAliasGraphFieldFact(v, imp)
	// Stage 2: Alias-qualified event value (GraphAlias.OnShowDialog).
	if res := c.ix.ResolveCallable(c.fid(), id.Name, v.Name); res.Found && res.Symbol != nil && res.Symbol.ID.Kind == KindEvent {
		c.recordEventRef(v, res.Symbol)
		return c.classify(builtinTypeRef(dialect.BuiltinEventID))
	}
	// Stage 3: Graph field wins over a same-named type in the aliased
	// module (Res.Tooltip is both a component and a Res graph
	// field; in value position it denotes the field — the
	// fact recorded above). Type-name values fall through.
	if ft, found := c.aliasGraphFieldType(imp, v.Name); found {
		return ft
	}
	// Stage 4: type-name / graph-ref value in the aliased module.
	if res := c.ix.ResolveType(c.fid(), id.Name, v.Name); res.Found {
		if res.Symbol != nil && res.Symbol.ID.Kind == KindGraph {
			c.recordRef(v, Ref{Kind: RefGraphRef, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
		} else if res.Symbol != nil {
			c.recordRef(v, Ref{Kind: RefTypeName, Module: res.Symbol.ID.Module, Graph: res.Symbol.ID.Name})
		}
		return c.classify(ast.DomainType{Qualifier: id.Name, Type: ast.TypeRef{Name: v.Name}})
	}
	// Stage 5: Graph field/func of the aliased graph (Config.Spots): the
	// member is a field, not a type in that module.
	if g, ok := c.ix.graphOfAlias(c.fid(), id.Name); ok {
		if ft, found := c.graphMemberType(g, v.Name); found {
			if fsym, ok2 := c.graphMemberSymbol(g, v.Name); ok2 && fsym.ID.Kind == KindFunc {
				c.recordRef(v, Ref{Kind: RefFuncValue, Module: g.ID.Module, Graph: g.ID.Name, FuncName: v.Name, Span: NameSpanOf(fsym)})
			}
			return ft
		}
	}
	// Stage 6: Editor/lib alias graphs (Res.Sprite) are not reachable via
	// graphOfAlias: recover the field type from the same symbol
	// scan that recorded the RefGraphField fact.
	if ft, found := c.aliasGraphFieldType(imp, v.Name); found {
		return ft
	}
	return TypeInfo{Class: ClassUnknown}
}
