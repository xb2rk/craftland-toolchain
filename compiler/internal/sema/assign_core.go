package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// assignCtx is the per-question input of the assignable rule
// table: the two handles plus the recursion guards.
// noStringRule suppresses the want==string row. Alias leaf
// evaluation passes it set: V1 aliasAccepts checks leaves with
// operandAssignable, which has no string rule, while direct
// assignment (and container element checks, which recurse
// through assignmentCompatibleAtMode) do apply it.
type assignCtx struct {
	r            *Registry
	want, actual TypeHandle
	inContainer  bool
	noStringRule bool
	seen         map[SymbolID]bool
}

// assignableRules is the ordered assignability decision table
// (Phase 10.6; formerly one sequential if-chain in assignable).
// Order is semantics: the first deciding row wins, and rows
// whose Try reports a decision return their result even when
// false (the alias cycle guards and the func-signature row are
// deciding rows). seen-guard mutation stays inside the rows
// that own it. Undecided at the end means not assignable.
var assignableRules []contract.Row[assignCtx, bool]

// init populates the table (rather than a var initializer)
// because rows recurse through assignable, which reads the
// table — a var initializer would be an initialization cycle.
func init() {
	assignableRules = []contract.Row[assignCtx, bool]{
		{
			Rule: contract.Rule{ID: "assign.same-type", Why: "identical handles assign reflectively", Source: "identity (pre-table first check)"},
			Try: func(c assignCtx) (bool, bool) {
				if SameType(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.mirror-alias", Why: "builtin named parts sharing one mirror ID are the same type (stock deprecated aliases CustomHudWidgetID/CustomUIWidgetID, PlayerUISwitchType/DefaultUIType)", Source: "V1 sameBuiltinType; stock probes P2/P4"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.sameMirrorNamed(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.object-root", Why: "object accepts any valid actual", Source: "V1 canAssign top-of-operandAssignable; stock probes P3b/P3c"},
			Try: func(c assignCtx) (bool, bool) {
				if wp, ok := c.want.Payload.(*ScalarTypePayload); ok && c.want.Class == TypeScalar && wp.Carrier == dialect.BuiltinObject {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.number-union", Why: "Number accepts the numeric carriers; stock probes widen V1's int/float/Number set with int64 and BigFloat (Number is the numeric union)", Source: "V1 canAssign; stock probes P5d/P5f"},
			Try: func(c assignCtx) (bool, bool) {
				wp, ok := c.want.Payload.(*ScalarTypePayload)
				if !ok || c.want.Class != TypeScalar || wp.Carrier != dialect.BuiltinNumber {
					return false, false
				}
				if ac, ok := scalarCarrierOf(c.actual); ok {
					switch ac {
					case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
						return true, true
					}
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.bare-entity", Why: "bare entity accepts any entity-view actual, never the reverse", Source: "V1 canAssign rootEntityType rule; Phase 7 stock probe rejected bare -> entity<Comp>"},
			Try: func(c assignCtx) (bool, bool) {
				if isBareEntity(c.want) && isEntityGeneric(c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.entity-view", Why: "entity<Entity> is the root view accepting every entity view, and a [combine Base] component view assigns to its base view transitively; reverse directions reject", Source: "V1 canAssign rootEntityType + entityComponentAssignable"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.entityViewAssignable(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.string-any", Why: "string accepts any valid actual before alias expansion on either side (a binary-alias actual such as StringOrLocString flows to string); suppressed for alias leaves via noStringRule", Source: "V1 assignmentCompatibleAtMode string check"},
			Try: func(c assignCtx) (bool, bool) {
				if wp, ok := c.want.Payload.(*ScalarTypePayload); ok && !c.noStringRule && wp.Carrier == dialect.BuiltinString && c.want.Class == TypeScalar {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.alias-want", Why: "alias on the want side evaluates the alias expression against the actual type; a cyclic or undeclared alias decides false", Source: "V1 aliasAccepts"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.want.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindAlias {
					return false, false
				}
				d, ok := c.r.declOf(p.Target).(*ast.AliasDecl)
				if !ok || c.seen[p.Target] {
					return false, true
				}
				c.seen[p.Target] = true
				defer delete(c.seen, p.Target)
				return c.r.aliasAcceptsTypes(d, moduleOf(p.Target), d.Type, c.actual, c.inContainer, true, c.seen), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.alias-actual", Why: "alias on the actual side expands single-leaf aliases to their target and recurses; binary aliases have no single target; cyclic pairs fail closed", Source: "V1 aliasAccepts operandAssignable; Phase 7 audit seen guard"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.actual.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindAlias {
					return false, false
				}
				if c.seen[p.Target] {
					return false, true
				}
				d, ok := c.r.declOf(p.Target).(*ast.AliasDecl)
				if !ok {
					return false, true
				}
				c.seen[p.Target] = true
				defer delete(c.seen, p.Target)
				target, ok := c.r.aliasLeafHandle(d, moduleOf(p.Target))
				if !ok {
					return false, true
				}
				return c.r.assignable(c.want, target, c.inContainer, c.noStringRule, c.seen), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.func-signature", Why: "function types compare by signature; this row DECIDES whenever either side is func-shaped, even on mismatch", Source: "V1 sameFunctionType"},
			Try: func(c assignCtx) (bool, bool) {
				wf, wok := c.r.funcSignatureOf(c.want)
				if !wok && !isFuncish(c.actual) {
					return false, false
				}
				af, aok := c.r.funcSignatureOf(c.actual)
				return wok && aok && sameFuncSignature(wf, af), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.enum-carrier", Why: "enum value flows to its storage carrier; nominal chains reach the same rule through ScalarCarrier on the way to object roots", Source: "V1 enumScalar branch"},
			Try: func(c assignCtx) (bool, bool) {
				if wp, ok := c.want.Payload.(*ScalarTypePayload); ok && c.want.Class == TypeScalar {
					if sc, sok := c.r.ScalarCarrier(c.actual); sok && sc == wp.Carrier {
						return true, true
					}
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.strict-id-pair", Why: "strict ID-pair conversions by dialect pin", Source: "dialect strict ID pairs"},
			Try: func(c assignCtx) (bool, bool) {
				if strictIDPair(c.want, c.actual, c.inContainer) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.nominal-chain", Why: "want appears in actual's parent chain (nominal inheritance)", Source: "V1 nominal assignment"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.nominalAssignable(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.enum-element", Why: "enum values flow to their element type, covering [element T] define targets the carrier row cannot see; failure falls through (seen guard keeps cyclic element decorators fail-closed)", Source: "V1 declarationValueAssignable enumElementType branch"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.actual.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindEnum || c.seen[p.Target] {
					return false, false
				}
				elem, ok := c.r.enumElementHandle(c.actual)
				if !ok {
					return false, false
				}
				c.seen[p.Target] = true
				defer delete(c.seen, p.Target)
				if c.r.assignable(c.want, elem, c.inContainer, c.noStringRule, c.seen) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.collection-recurse", Why: "collections recurse element-wise inside the container (string rule applies to elements too: noStringRule resets to false, matching V1 recursion through assignmentCompatibleAtMode)", Source: "V1 assignmentCompatibleAtMode recursion"},
			Try: func(c assignCtx) (bool, bool) {
				switch wp := c.want.Payload.(type) {
				case *ListTypePayload:
					if ap, ok := c.actual.Payload.(*ListTypePayload); ok && c.want.Class == TypeList && c.actual.Class == TypeList {
						return c.r.assignable(wp.Elem, ap.Elem, true, false, c.seen), true
					}
				case *MapTypePayload:
					if ap, ok := c.actual.Payload.(*MapTypePayload); ok && c.want.Class == TypeMap && c.actual.Class == TypeMap {
						return c.r.assignable(wp.Key, ap.Key, true, false, c.seen) &&
							c.r.assignable(wp.Elem, ap.Elem, true, false, c.seen), true
					}
				}
				return false, false
			},
		},
	}
}

func (r *Registry) assignable(want, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	if !want.Valid() || !actual.Valid() {
		return false
	}
	result, _, _ := contract.RunOrdered(assignCtx{r: r, want: want, actual: actual, inContainer: inContainer, noStringRule: noStringRule, seen: seen}, assignableRules)
	return result
}

// aliasAcceptsTypes evaluates an alias expression against the
// actual type: leaves recurse through assignable, "|" is any,
// "&" is all (V1 aliasAccepts accepts()).
func (r *Registry) aliasAcceptsTypes(d *ast.AliasDecl, from Module, expr ast.AliasExpr, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	switch e := expr.(type) {
	case *ast.AliasParenExpr:
		return r.aliasAcceptsTypes(d, from, e.Inner, actual, inContainer, noStringRule, seen)
	case *ast.AliasTypeExpr:
		leaf, ok := r.ResolveType(from, e.Type)
		if !ok {
			return false
		}
		return r.assignable(leaf, actual, inContainer, noStringRule, seen)
	case *ast.AliasBinaryExpr:
		left := r.aliasAcceptsTypes(d, from, e.Left, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr && left {
			return true
		}
		right := r.aliasAcceptsTypes(d, from, e.Right, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr {
			return right
		}
		return left && right
	}
	return false
}

func isFuncish(h TypeHandle) bool {
	if h.Class == TypeFunc {
		return true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == KindFuncPoint
}

// funcSignatureOf normalizes an inline func handle or a named
// funcpoint declaration to its signature payload.
func (r *Registry) funcSignatureOf(h TypeHandle) (*FuncTypePayload, bool) {
	if p, ok := h.Payload.(*FuncTypePayload); ok && h.Class == TypeFunc {
		return p, true
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindFuncPoint {
		return nil, false
	}
	d, ok := r.declOf(p.Target).(*ast.DefineFuncPointDecl)
	if !ok {
		return nil, false
	}
	resolved, ok := r.ResolveType(moduleOf(p.Target), ast.DomainType{Type: ast.TypeRef{
		Kind: ast.TypeFunc,
		Func: &ast.FuncTypeRef{Async: d.Async, Sig: d.Sig},
	}})
	if !ok {
		return nil, false
	}
	fp, ok := resolved.Payload.(*FuncTypePayload)
	return fp, ok
}

func sameFuncSignature(a, b *FuncTypePayload) bool {
	return a.Async == b.Async && sameParams(a.Params, b.Params) &&
		a.HasResult == b.HasResult && (!a.HasResult || SameType(a.Result, b.Result))
}
