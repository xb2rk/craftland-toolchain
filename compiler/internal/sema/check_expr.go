package sema

import (
	"fmt"
	"sort"
	"strings"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// checkExpr checks one expression with no expected type and
// returns its resolved type (invalid when unresolved — the
// diagnostic is already recorded). Every visited node gets a
// Resolved entry.
func (c *checker) checkExpr(e ast.Expr) TypeHandle {
	if e == nil {
		return TypeHandle{}
	}
	return c.checkExprBinding(e, nil).Value.Type
}

// checkExprFull checks one expression and returns its
// operand value (type + form classification produced by the
// node check itself). Operand-consuming sites use this
// instead of reconstructing the value after the fact.
func (c *checker) checkExprFull(e ast.Expr) CastValue {
	if e == nil {
		return RuntimeValue(TypeHandle{})
	}
	return c.checkExprBinding(e, nil).Value
}

// checkExprExpected checks with an expected type for the
// contextual forms: bare list/map/tuple
// literals take their type from expected, int/float literals
// promote to BigFloat under a BigFloat expectation, anon funcs
// take their result from the expected func type.
func (c *checker) checkExprExpected(e ast.Expr, expected TypeHandle) TypeHandle {
	if e == nil {
		return TypeHandle{}
	}
	if !expected.Valid() {
		return c.checkExpr(e)
	}
	return c.checkExprBinding(e, &expected).Value.Type
}

// checkExprExpectedFull is checkExprExpected returning the
// operand value.
func (c *checker) checkExprExpectedFull(e ast.Expr, expected TypeHandle) CastValue {
	if e == nil {
		return RuntimeValue(TypeHandle{})
	}
	if !expected.Valid() {
		return c.checkExprFull(e)
	}
	return c.checkExprBinding(e, &expected).Value
}

func (c *checker) recordType(e ast.Expr, t TypeHandle) {
	c.record(e, Resolved{Type: t, HasType: t.Valid()})
}

// typeNameOf renders an operand's type for diagnostics:
// the registry identity spelling, "nil" for nil forms, and
// "<unresolved>" when the handle carries no identity — so
// messages never print an empty type or a Go type handle.
func (c *checker) typeNameOf(v CastValue) string {
	if v.Form.Kind == FormNil {
		return "nil"
	}
	if v.Type.Valid() {
		if s := c.reg.typeIdentity(v.Type); s != "" {
			return s
		}
	}
	return "<unresolved>"
}

func (c *checker) typeName(h TypeHandle) string {
	return c.typeNameOf(RuntimeValue(h))
}

// humanConstruct renders an AST node kind for diagnostics
// ("*ast.IfStmt" -> "if statement") instead of leaking Go
// type names into user-facing messages.
func humanConstruct(v any) string {
	s := strings.TrimPrefix(fmt.Sprintf("%T", v), "*ast.")
	var sb strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				sb.WriteByte(' ')
			}
			sb.WriteRune(r - 'A' + 'a')
		} else {
			sb.WriteRune(r)
		}
	}
	out := sb.String()
	if out == "" {
		return "construct"
	}
	return out
}

// checkExprBinding is the expression checker core: every
// node returns its binding (operand CastValue produced by
// the node's own check). Form classification at production
// points: literals carry text, enum bindings carry the item
// form, fresh calls carry the constructor target, composite
// literals are composite, everything else is a plain
// runtime value (parentheses included — the inner form does
// not survive a paren).
func (c *checker) checkExprBinding(e ast.Expr, expected *TypeHandle) binding {
	switch v := e.(type) {
	case *ast.LiteralExpr:
		return valBinding(c.checkLiteral(v, expected))
	case *ast.IdentExpr:
		return c.resolveIdentBinding(v, expected)
	case *ast.EntityRefExpr:
		t := GenericType(dialect.FamilyEntity, nil)
		c.record(e, Resolved{Ref: NewEntityRef(v.Global), HasRef: true, Type: t, HasType: true})
		b := valBinding(RuntimeValue(t))
		b.Ref, b.HasRef = NewEntityRef(v.Global), true
		return b
	case *ast.ParenExpr:
		t := c.checkExprBinding(v.Value, expected).Value.Type
		c.recordType(v, t)
		return valBinding(RuntimeValue(t))
	case *ast.UnaryExpr:
		ov := c.checkExprFull(v.Value)
		verdict := c.reg.UnaryType(v.Op, ov)
		if !verdict.OK {
			if verdict.Fail != FailGeneric {
				c.diagk(RuleSemaOperandInvalid, verdict.Fail.DiagKind(), v.Span(), "unary operand invalid: %s ('%s' on %s%s)", verdict.Fail, unaryOpText(v.Op), c.typeNameOf(ov), unaryExpectedText(v.Op))
			} else {
				c.diagk(RuleSemaOperandInvalid, DiagKindOperandGeneric, v.Span(), "unary operand invalid: '%s' on %s%s", unaryOpText(v.Op), c.typeNameOf(ov), unaryExpectedText(v.Op))
			}
			c.recordType(v, TypeHandle{})
			return valBinding(RuntimeValue(TypeHandle{}))
		}
		c.recordType(v, verdict.Result)
		return valBinding(RuntimeValue(verdict.Result))
	case *ast.BinaryExpr:
		lv := c.checkExprFull(v.Left)
		// bindOperator binds the right operand with
		// bindAfter([left], right): out vars produced by the
		// left operand are visible here (and only here — the
		// left operand itself never sees its own outputs).
		c.commitOutputs()
		rv := c.checkExprFull(v.Right)
		verdict := c.reg.BinaryType(v.Op, lv, rv, false)
		if !verdict.OK {
			span := v.Span()
			if verdict.Fail == FailBitwise {
				// Stock anchors bitwise/shift failures at
				// the left operand, not the operator.
				span = v.Left.Span()
			} else if v.OpSpan.StartLine > 0 {
				span = v.OpSpan
			}
			c.diagk(RuleSemaOperandInvalid, verdict.Fail.DiagKind(), span, "binary operands invalid: %s ('%s' on %s and %s)", verdict.Fail, binaryOpText(v.Op), c.typeNameOf(lv), c.typeNameOf(rv))
			c.recordType(v, TypeHandle{})
			return valBinding(RuntimeValue(TypeHandle{}))
		}
		c.recordType(v, verdict.Result)
		return valBinding(RuntimeValue(verdict.Result))
	case *ast.CastExpr:
		target, ok := c.resolveType(v.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown cast target type")
		}
		val := c.checkExprFull(v.Value)
		res := Resolved{Type: target, HasType: target.Valid()}
		if ok {
			cr := c.reg.Cast(target, val)
			if !cr.OK {
				reject := cr.Reject
				// Stock anchors component/tuple cast
				// failures at the target type token, except
				// literal sources which anchor at the literal.
				span := v.Span()
				if (reject == CastRejectComponent || reject == CastRejectTupleSource) && val.Form.Kind != FormLiteral && v.Type.Span().StartLine > 0 {
					span = v.Type.Span()
				}
				switch reject {
				case CastRejectComponent:
					name := ""
					if id, isNamed := namedTarget(target); isNamed {
						name = id.Name
					}
					c.diagk(RuleSemaOperandInvalid, DiagKindCastComponent, span, "The component type cannot be used as the target type. It is recommended to use entity<%s> instead.", name)
				case CastRejectLiteralObject:
					name := "object"
					if id, isNamed := namedTarget(target); isNamed {
						name = id.Name
					}
					c.diagk(RuleSemaOperandInvalid, DiagKindCastNotSupport, v.Span(), "Features not yet supported by the compiler:%s", name)
				case CastRejectLiteralList:
					c.diagk(RuleSemaOperandInvalid, DiagKindCastNotSupport, v.Span(), "Features not yet supported by the compiler:List")
				case CastRejectTupleSource:
					c.diagk(RuleSemaOperandInvalid, DiagKindCastTupleSource, span, "Tuple cast source type invalid, target tuple %s only accepts object or List<object>, actual %s", c.reg.typeIdentity(target), c.reg.typeIdentity(val.Type))
				case CastRejectEnumDiff:
					c.diagk(RuleSemaOperandInvalid, DiagKindCastEnumDiff, v.Span(), "cast rejected: enum-diff")
				default:
					c.diagk(RuleSemaOperandInvalid, DiagKindCastGeneric, v.Span(), "cast rejected: cannot cast %s to %s", c.typeNameOf(val), c.typeName(target))
				}
			}
			if val.Form.Kind == FormLiteral || val.Form.Kind == FormNil {
				res.LitCast = c.reg.litCastAction(target, val, cr)
				res.HasLitCast = true
			}
		}
		c.record(v, res)
		return valBinding(RuntimeValue(target))
	case *ast.TypeofExpr:
		// Stock treats typeof of an unresolvable BARE type
		// name as a dynamic value (probes 2026-12-30:
		// typeof(NopeComp) and HasComponent(e,
		// typeof(NopeComp)) compile, emitting -1), so
		// resolve without the unknown-type diagnostic.
		// A QUALIFIED unresolvable typeof (typeof(e.Nope))
		// still rejects. c.resolveType still records the
		// span for lower on the resolvable paths (including
		// graph-type fallbacks reg.ResolveType alone misses).
		if _, ok := c.resolveType(v.Type); !ok && v.Type.Qualifier != "" {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown type %s.%s", v.Type.Qualifier, v.Type.Type.Name)
		}
		t := ScalarType(dialect.BuiltinTypeType)
		c.recordType(v, t)
		return valBinding(RuntimeValue(t))
	case *ast.MemberExpr:
		return c.resolveMemberValue(v, expected)
	case *ast.IndexExpr:
		objVal := c.checkExprFull(v.Object)
		objT := objVal.Type
		keyVal := c.checkExprFull(v.Index)
		verdict := c.reg.IndexVerdictOf(objT, keyVal)
		idxBinding := func(cv CastValue) binding {
			b := valBinding(cv)
			b.idxObj, b.idxKey = objVal, keyVal
			return b
		}
		switch verdict.Fail {
		case IndexOK:
			c.recordType(v, verdict.Elem)
			return idxBinding(RuntimeValue(verdict.Elem))
		case IndexKeyNotFit:
			// Stock folds a wrong key type into the
			// assignment check at the bracket, in every
			// context (read, var-init, plain and compound
			// assignment); the element type still flows so
			// downstream checks do not cascade.
			span := v.BracketSpan
			if span.StartLine == 0 {
				span = v.Span()
			}
			c.diagk(RuleSemaAssignMismatch, DiagKindIndexKey, span, "index key does not fit expected type %s: actual %s", c.typeName(verdict.KeyType), c.typeNameOf(keyVal))
			c.recordType(v, verdict.Elem)
			return idxBinding(RuntimeValue(verdict.Elem))
		default:
			c.diagk(RuleSemaOperandInvalid, DiagKindIndexInvalid, v.Span(), "index read invalid: cannot index %s with %s", c.typeName(objT), c.typeNameOf(keyVal))
			c.recordType(v, TypeHandle{})
			return idxBinding(RuntimeValue(TypeHandle{}))
		}
	case *ast.GenericPostfixExpr:
		return valBinding(RuntimeValue(c.checkGenericPostfix(v)))
	case *ast.CallExpr:
		return valBinding(c.checkCallNode(v, v.Callee, v.Args, CallExpression))
	case *ast.OutVarArgExpr:
		c.diag(RuleSemaOutArg, v.Span(), "out var %s argument outside a call", v.Name)
		c.record(v, Resolved{})
		return valBinding(RuntimeValue(TypeHandle{}))
	case *ast.AnonFuncExpr:
		return valBinding(RuntimeValue(c.checkAnonFunc(v, expected)))
	case *ast.VectorLitExpr:
		return valBinding(compositeValue(c.checkVectorLit(v)))
	case *ast.ListLitExpr:
		return valBinding(compositeValue(c.checkListLit(v, expected)))
	case *ast.MapLitExpr:
		return valBinding(RuntimeValue(c.checkMapLit(v, expected)))
	case *ast.TupleLitExpr:
		return valBinding(compositeValue(c.checkTupleLit(v, expected)))
	case *ast.LocStringLitExpr:
		textT := c.checkExpr(v.Text)
		if textT.Valid() {
			if car, ok := c.reg.ScalarCarrier(textT); !ok || car != dialect.BuiltinString {
				c.diagk(RuleSemaOperandInvalid, DiagKindLocString, v.Text.Span(), "LocString text must be string, actual %s", c.typeName(textT))
			}
		}
		if v.Args != nil {
			exp := ListType(ScalarType(dialect.BuiltinObject))
			c.checkExprExpected(v.Args, exp)
		}
		t := ScalarType(dialect.BuiltinLocString)
		c.recordType(v, t)
		return valBinding(RuntimeValue(t))
	case *ast.IdentLiteralExpr:
		return valBinding(c.checkIdentLiteral(v))
	default:
		c.diag(RuleSemaUnhandled, e.Span(), "unhandled %s", humanConstruct(e))
		c.record(e, Resolved{})
		return valBinding(RuntimeValue(TypeHandle{}))
	}
}

// compositeValue marks a composite-literal result value
// (vector/list/tuple literal forms are composite operands).
func compositeValue(t TypeHandle) CastValue {
	cv := RuntimeValue(t)
	cv.Form.Composite = true
	return cv
}

func (c *checker) checkLiteral(v *ast.LiteralExpr, expected *TypeHandle) CastValue {
	if v.Kind == ast.LitNil {
		c.record(v, Resolved{})
		return NilCastValue()
	}
	// Stock cannot compile rune literals anywhere
	// (Error_UncompilableValue, probes 2026-12-30: decl,
	// return, object, collection element/key and even enum
	// members). Diagnose but keep the string carrier so
	// checking continues without cascading mismatches.
	if v.Kind == ast.LitRune {
		c.diagk(RuleSemaOperandInvalid, DiagKindUncompilable, v.Span(), "uncompilable rune literal")
	}
	carrier := literalCarrier(v.Kind)
	t := ScalarType(carrier)
	// bindExpectedType: an int/float literal under a
	// BigFloat expectation classifies as BigFloat.
	if expected != nil && expected.Valid() {
		if car, ok := c.reg.ScalarCarrier(*expected); ok && car == dialect.BuiltinBigFloat {
			if v.Kind == ast.LitInt || v.Kind == ast.LitFloat {
				t = ScalarType(dialect.BuiltinBigFloat)
			}
		}
	}
	c.recordType(v, t)
	return LiteralValue(t, v.Value)
}

// resolveIdentBinding resolves a bare identifier in
// bindExpectedType order: frame local, enclosing-graph
// field, event value, import-alias graph reference,
// function value, type name. Recording stays at the steps.
func (c *checker) resolveIdentBinding(v *ast.IdentExpr, expected *TypeHandle) binding {
	name := v.Name
	if lv, ok := c.lookupLocal(name); ok {
		c.record(v, Resolved{Ref: NewLocalRef(lv.declSpan), HasRef: true, Type: lv.typ, HasType: lv.hasType})
		if lv.hasType {
			return valueBinding(NewLocalRef(lv.declSpan), true, lv.typ)
		}
		return binding{Ref: NewLocalRef(lv.declSpan), HasRef: true, Value: RuntimeValue(TypeHandle{})}
	}
	if c.fields != nil {
		if fi, ok := c.fields[name]; ok {
			c.record(v, Resolved{Ref: NewSelfFieldRef(c.graphID, name), HasRef: true, Type: fi.typ, HasType: fi.hasType})
			if fi.hasType {
				return valueBinding(NewSelfFieldRef(c.graphID, name), true, fi.typ)
			}
			return binding{Ref: NewSelfFieldRef(c.graphID, name), HasRef: true, Value: RuntimeValue(TypeHandle{})}
		}
		// On-demand inference for fields not yet seeded by
		// the sequential pre-pass (untyped siblings declared
		// later, rev-order chains): the resolver memoizes
		// and busy-guards cycles (stock probe 2026-12-30:
		// A = B / B = 1 resolves in both declaration orders,
		// own-graph and cross-graph alike).
		if c.hasGraph && c.graphs != nil {
			if h, ok := c.graphs.FieldType(GraphTarget{Module: c.mod, Graph: c.graphID}, name); ok {
				c.fields[name] = fieldInfo{typ: h, hasType: true}
				b := valueBinding(NewSelfFieldRef(c.graphID, name), true, h)
				c.record(v, b.resolved())
				return b
			}
		}
	}
	if name == "thisEntity" || name == "globalEntity" {
		t := GenericType(dialect.FamilyEntity, nil)
		b := valueBinding(NewEntityRef(name == "globalEntity"), true, t)
		c.record(v, b.resolved())
		return b
	}
	// Event names as values (EventID operands).
	if target, ok := c.resolveEventValue("", name, v.Span()); ok {
		t := ScalarType(dialect.BuiltinEventID)
		b := valueBinding(NewEventValueRef(target), true, t)
		c.record(v, b.resolved())
		return b
	}
	// Import-alias graph reference (ScriptID operands).
	owner := c.ownerName()
	if tgt, typ, ok := c.reg.ResolveGraphRef(c.mod, owner, name, false); ok {
		b := valueBinding(NewGraphRef(tgt.Graph, tgt.Static), true, typ)
		c.record(v, b.resolved())
		return b
	}
	// Function value among the enclosing graph's funcs.
	// checkFuncValueIdent records the node itself.
	if t, ok := c.checkFuncValueIdent(v, expected); ok {
		return binding{Type: t, Value: RuntimeValue(t)}
	}
	// Type names as values.
	if h, ok := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: name}}); ok {
		if id, isNamed := namedTarget(h); isNamed && id.Kind == KindGraph {
			t := ScalarType(dialect.BuiltinScriptID)
			b := valueBinding(NewGraphRef(id, false), true, t)
			c.record(v, b.resolved())
			return b
		}
		ref, lr := c.reg.TypeNameRef(c.mod, name, v.Span(), true)
		if lr.Status == LookupFound {
			b := valueBinding(ref, true, h)
			c.record(v, b.resolved())
			return b
		}
		c.record(v, Resolved{Type: h, HasType: true})
		return binding{Type: h, Value: RuntimeValue(h)}
	}
	c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, v.Span(), "unresolved name %s", name)
	c.record(v, Resolved{})
	return binding{Fail: bindUnresolved, Value: RuntimeValue(TypeHandle{})}
}

func (c *checker) ownerName() string {
	if c.graph != nil {
		return c.graph.Name
	}
	return ""
}

// resolveEventValue finds an event header by bare or qualified
// name (project first, then builtin, then editor prelude).
// span is where an ambiguity diagnostic lands.
func (c *checker) resolveEventValue(qualifier, name string, span contract.Span) (SymbolID, bool) {
	qualified := name
	if qualifier != "" {
		qualified = qualifier + "." + name
	}
	for _, origin := range [3]Origin{OriginProject, OriginBuiltin, OriginEditor} {
		res := c.reg.Resolve(c.mod, origin, KindEvent, qualified, origin != OriginProject)
		if res.Status == LookupFound {
			return res.Symbol.ID, true
		}
		if res.Status == LookupAmbiguous {
			c.diag(RuleSemaAmbiguousName, span, "ambiguous event %s", name)
			return SymbolID{}, false
		}
	}
	return SymbolID{}, false
}

// checkFuncValueIdent resolves a bare function name as a value
// among the enclosing graph's funcs,
// disambiguating by expected type when given.
func (c *checker) checkFuncValueIdent(v *ast.IdentExpr, expected *TypeHandle) (TypeHandle, bool) {
	if !c.hasGraph {
		return TypeHandle{}, false
	}
	var cands []FuncValueCandidate
	var targets []SymbolID
	for _, gf := range c.reg.GraphFuncCandidates(c.graphID, v.Name) {
		cands = append(cands, FuncValueCandidate{Slot: gf.slot, Sig: candToFuncPayload(gf.cand)})
		targets = append(targets, gf.cand.Target)
	}
	if len(cands) == 0 {
		return TypeHandle{}, false
	}
	var expPayload *FuncTypePayload
	if expected != nil && expected.Valid() && expected.Class == TypeFunc {
		if p, ok := expected.Payload.(*FuncTypePayload); ok {
			expPayload = p
		}
	}
	idx, status := DisambiguateFuncValue(cands, expPayload)
	if status != MatchFound || idx < 0 || idx >= len(cands) {
		c.diag(RuleSemaAmbiguousName, v.Span(), "ambiguous function value %s", v.Name)
		c.record(v, Resolved{})
		return TypeHandle{}, true
	}
	sig := cands[idx].Sig
	t := FuncType(sig.Async, sig.Params, sig.Result, sig.HasResult)
	c.record(v, Resolved{Ref: NewFuncValueRef(targets[idx], cands[idx].Slot), HasRef: true, Type: t, HasType: true})
	return t, true
}

func candToFuncPayload(cand Candidate) FuncTypePayload {
	p := FuncTypePayload{Async: cand.Async, HasResult: cand.HasResult, Result: cand.Result}
	for _, prm := range cand.Params {
		p.Params = append(p.Params, ParamType{Type: prm.Type, Out: prm.Out})
	}
	return p
}

// resolvePostfixArg resolves one generic-postfix argument
// (expr<Arg>): graph projections bind first — an import alias
// or same-module graph name wins over a same-named prelude
// type (stock probe P9: thisEntity<Bag> reads the aliased
// graph's fields even though a builtin component Bag exists;
// typid.go entityInnerSource graphImport loop). Plain type
// resolution is the fallback for component/tuple arguments.
func (c *checker) resolvePostfixArg(a ast.DomainType) (TypeHandle, bool) {
	if h, ok := c.reg.resolveGraphTypeArg(c.mod, a); ok {
		c.recordTypeSpan(a, h)
		return h, true
	}
	return c.resolveType(a)
}

func (c *checker) checkGenericPostfix(v *ast.GenericPostfixExpr) TypeHandle {
	objT := c.checkExpr(v.Object)
	var argTypes []TypeHandle
	for _, a := range v.Args {
		h, ok := c.resolvePostfixArg(a)
		if !ok {
			c.diag(RuleSemaTypeUnknown, a.Span(), "unknown generic argument type")
			argTypes = append(argTypes, TypeHandle{})
		} else {
			argTypes = append(argTypes, h)
		}
	}
	// entity<T> retarget: bare entity or entity<U> receiver
	// with one argument denotes entity<T>.
	if len(argTypes) == 1 && argTypes[0].Valid() {
		if isEntityType(objT) {
			t := GenericType(dialect.FamilyEntity, argTypes)
			c.recordType(v, t)
			return t
		}
		if !objT.Valid() {
			// Unknown receiver: both still denote the
			// entity view of the argument (expr<Arg> form).
			t := GenericType(dialect.FamilyEntity, argTypes)
			c.recordType(v, t)
			return t
		}
	}
	c.recordType(v, objT)
	return objT
}

func isEntityType(h TypeHandle) bool {
	if car, ok := scalarCarrierOf(h); ok {
		return car == dialect.BuiltinEntity
	}
	if h.Class == TypeGeneric {
		if p, ok := h.Payload.(*GenericTypePayload); ok {
			return p.Family == dialect.FamilyEntity
		}
	}
	return false
}

func (c *checker) checkVectorLit(v *ast.VectorLitExpr) TypeHandle {
	carrier, ok := dialect.CarrierByName(v.Head)
	var t TypeHandle
	if ok {
		t = ScalarType(carrier.Type)
	} else {
		c.diag(RuleSemaTypeUnknown, v.Span(), "unknown vector head %s", v.Head)
	}
	var vals []CastValue
	for _, e := range v.Elems {
		vals = append(vals, c.checkExprFull(e))
	}
	if t.Valid() {
		if !c.reg.VectorLiteralOK(t, vals) {
			names := make([]string, 0, len(vals))
			for _, cv := range vals {
				names = append(names, c.typeNameOf(cv))
			}
			c.diagk(RuleSemaOperandInvalid, DiagKindVectorLiteral, v.Span(), "vector literal invalid: %s components must be numeric (%s)", v.Head, strings.Join(names, ", "))
		}
	}
	c.recordType(v, t)
	return t
}

func (c *checker) checkListLit(v *ast.ListLitExpr, expected *TypeHandle) TypeHandle {
	var declared TypeHandle
	hasDeclared := false
	var elemExp *TypeHandle
	if v.Type != nil {
		h, ok := c.resolveType(*v.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown list type %s", v.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	ctx := declared
	if !hasDeclared && expected != nil {
		ctx = *expected
	}
	if ctx.Valid() {
		if _, _, elem, ok := c.reg.Decompose(ctx); ok {
			e := elem
			elemExp = &e
		}
	}
	var vals []CastValue
	for _, e := range v.Elems {
		if elemExp != nil {
			vals = append(vals, c.checkExprExpectedFull(e, *elemExp))
		} else {
			vals = append(vals, c.checkExprFull(e))
		}
	}
	var result TypeHandle
	if hasDeclared {
		result = declared
	} else if expected != nil && expected.Valid() {
		if r, ok := c.reg.ListLiteralResult(*expected, vals); ok {
			result = r
		} else {
			c.diagk(RuleSemaOperandInvalid, DiagKindListLiteral, v.Span(), "list literal does not fit expected type %s", c.typeName(*expected))
			result = *expected
		}
	} else {
		// Bare-brace literal with no declared or expected
		// type: stock rejects (Error_GenericMissTypeDecl,
		// probe 2026-12-30). Keep the synthesized result so
		// downstream checks stay quiet.
		c.diag(RuleSemaBareCollection, v.Span(), "bare list literal needs a type constraint")
		if len(vals) > 0 && vals[0].Type.Valid() {
			result = ListType(vals[0].Type)
		} else {
			result = ListType(ScalarType(dialect.BuiltinObject))
		}
	}
	c.recordType(v, result)
	return result
}

func (c *checker) checkMapLit(v *ast.MapLitExpr, expected *TypeHandle) TypeHandle {
	var declared TypeHandle
	hasDeclared := false
	if v.Type != nil {
		h, ok := c.resolveType(*v.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Type.Span(), "unknown map type %s", v.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	ctx := declared
	if !hasDeclared && expected != nil {
		ctx = *expected
	}
	var keyExp, elemExp *TypeHandle
	if ctx.Valid() {
		if _, key, elem, ok := c.reg.Decompose(ctx); ok {
			k, e := key, elem
			keyExp, elemExp = &k, &e
		}
	}
	var entries [][2]CastValue
	for _, it := range v.Items {
		var kv, vv CastValue
		if keyExp != nil {
			kv = c.checkExprExpectedFull(it.Key, *keyExp)
		} else {
			kv = c.checkExprFull(it.Key)
		}
		if elemExp != nil {
			vv = c.checkExprExpectedFull(it.Value, *elemExp)
		} else {
			vv = c.checkExprFull(it.Value)
		}
		entries = append(entries, [2]CastValue{kv, vv})
	}
	var result TypeHandle
	if hasDeclared {
		result = declared
	} else if expected != nil && expected.Valid() {
		if r, ok := c.reg.MapLiteralResult(*expected, entries); ok {
			result = r
		} else {
			c.diagk(RuleSemaOperandInvalid, DiagKindMapLiteral, v.Span(), "map literal does not fit expected type %s", c.typeName(*expected))
			result = *expected
		}
	} else {
		c.diag(RuleSemaBareCollection, v.Span(), "bare map literal needs a type constraint")
		if len(entries) > 0 && entries[0][0].Type.Valid() && entries[0][1].Type.Valid() {
			result = MapType(entries[0][0].Type, entries[0][1].Type)
		} else {
			result = MapType(ScalarType(dialect.BuiltinObject), ScalarType(dialect.BuiltinObject))
		}
	}
	c.recordType(v, result)
	return result
}

func (c *checker) checkTupleLit(v *ast.TupleLitExpr, expected *TypeHandle) TypeHandle {
	var target TypeHandle
	// An expected non-tuple type (e.g. object parameter of a
	// builtin collection func) does not retarget the literal:
	// the headed form keeps its declaration type.
	if expected != nil && expected.Valid() {
		if id, isNamed := namedTarget(*expected); isNamed && id.Kind == KindTuple {
			target = *expected
		}
	}
	if !target.Valid() && v.Name != "" {
		h, ok := c.resolveType(ast.DomainType{
			Qualifier: v.Qualifier,
			Type:      ast.TypeRef{Kind: ast.TypeNamed, Name: v.Name},
		})
		if !ok {
			c.diag(RuleSemaTypeUnknown, v.Span(), "unknown tuple type %s", v.Name)
		} else {
			target = h
		}
	}
	// Fields are always named (the parser produces no
	// positional tuple fields); unnamed literals take their
	// target type from expected above.
	var overrides []NamedValue
	for _, f := range v.Fields {
		var ft TypeHandle
		hasFT := false
		if target.Valid() && f.Name != "" {
			if h, _, ok := c.reg.TupleFieldType(target, f.Name); ok {
				ft, hasFT = h, true
			}
		}
		var fv CastValue
		if hasFT {
			fv = c.checkExprExpectedFull(f.Value, ft)
		} else {
			fv = c.checkExprFull(f.Value)
		}
		if f.Name == "" {
			c.diagk(RuleSemaOperandInvalid, DiagKindTupleField, f.Value.Span(), "tuple literal field without a name")
			continue
		}
		overrides = append(overrides, NamedValue{Name: f.Name, Value: fv})
	}
	if target.Valid() {
		if _, ok := c.reg.TupleLiteralPlan(target, overrides); !ok {
			if id, isNamed := namedTarget(target); isNamed && id.Kind == KindEnum {
				// Stock treats an enum head in literal
				// position as an unsupported feature
				// naming the enum.
				c.diagk(RuleSemaOperandInvalid, DiagKindCastNotSupport, v.Span(), "Features not yet supported by the compiler:%s", id.Name)
			} else {
				c.diagk(RuleSemaOperandInvalid, DiagKindTuplePlan, v.Span(), "tuple literal plan rejected for %s", c.typeName(target))
			}
		}
	}
	c.recordType(v, target)
	return target
}

func (c *checker) checkIdentLiteral(v *ast.IdentLiteralExpr) CastValue {
	c.checkDomainType(v.Type)
	t, ok := c.resolveType(v.Type)
	if !ok {
		c.record(v, Resolved{})
		return RuntimeValue(TypeHandle{})
	}
	if id, isNamed := namedTarget(t); isNamed && id.Kind == KindEnum {
		if item, ok2 := c.resolveEnumItem(v.Type.Type.Name, v.Name, c.localShadowed(v.Type.Type.Name)); ok2 {
			// Element-enum facts recorded in resolveEnumItem.
			c.record(v, Resolved{Ref: NewEnumValueRef(item.Enum, v.Name, item.Base, item.Value, v.Type.Qualifier != ""), HasRef: true, Type: t, HasType: true})
			return enumItemCastValue(item, t)
		}
		c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, v.Span(), "enum %s has no member %s", v.Type.Type.Name, v.Name)
	}
	c.recordType(v, t)
	return RuntimeValue(t)
}

// checkAnonFunc checks an anonymous function in a fresh frame
// layered over the enclosing scopes (captures stay visible).
// Its signature is its own; expected (when the context knows
// the func type) only supplies the return contract.
func (c *checker) checkAnonFunc(v *ast.AnonFuncExpr, expected *TypeHandle) TypeHandle {
	sig := c.resolveSignature(v.Sig, v.Async)
	r := sig
	if expected != nil && expected.Valid() && expected.Class == TypeFunc {
		if p, ok := expected.Payload.(*FuncTypePayload); ok && p.HasResult && !r.HasResult {
			r.Result, r.HasResult = p.Result, true
		}
	}
	c.res.Sigs[v] = r
	// Anon bodies see only their own params (stock probe
	// 2026-12-30: enclosing locals/params are undefined
	// inside; graph fields still resolve through the field
	// table). Loop depth is INHERITED from the definition
	// site — break inside an anon func defined in a loop is
	// legal in stock; outside a loop it still rejects.
	savedScopes := c.scopes
	c.scopes = nil
	c.pushScope()
	for _, p := range sig.Params {
		c.defineLocalChecked(p.Name, p.Type, p.HasType, p.NameSpan, p.DeclSpan)
	}
	// bindFunctionBody: anon func async follows signature.
	c.rets = append(c.rets, retCtx{result: r.Result, hasResult: r.HasResult, async: sig.Async})
	if v.Body != nil {
		c.checkBlockShared(v.Body)
	}
	c.rets = c.rets[:len(c.rets)-1]
	c.scopes = savedScopes
	t := funcHandleFromSig(r)
	c.recordType(v, t)
	return t
}

// sortCandidates gives MatchCall a deterministic candidate
// order regardless of map/index iteration inside gathering.
func sortCandidates(cands []Candidate) {
	sort.SliceStable(cands, func(i, j int) bool {
		return cands[i].Target.String() < cands[j].Target.String()
	})
}
