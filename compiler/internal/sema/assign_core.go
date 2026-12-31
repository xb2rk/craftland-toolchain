package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// assignCtx is the per-question input of the assignable rule
// table: the two handles plus the recursion guards.
// noStringRule suppresses the want==string row. Alias leaf
// evaluation passes it set: aliasAccepts checks leaves with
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

// assignableRules is the ordered assignability decision table.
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
			Rule: contract.Rule{ID: "assign.mirror-alias", Why: "builtin named parts sharing one mirror ID are the same type (stock deprecated aliases CustomHudWidgetID/CustomUIWidgetID, PlayerUISwitchType/DefaultUIType)", Source: "sameBuiltinType; stock probes P2/P4"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.sameMirrorNamed(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.object-root", Why: "object accepts any valid actual", Source: "canAssign top-of-operandAssignable; stock probes P3b/P3c"},
			Try: func(c assignCtx) (bool, bool) {
				if wp, ok := c.want.Payload.(*ScalarTypePayload); ok && c.want.Class == TypeScalar && wp.Carrier == dialect.BuiltinObject {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.number-union", Why: "Number accepts the numeric carriers; stock probes widen the int/float/Number set with int64 and BigFloat (Number is the numeric union)", Source: "canAssign; stock probes P5d/P5f"},
			Try: func(c assignCtx) (bool, bool) {
				wp, ok := c.want.Payload.(*ScalarTypePayload)
				if !ok || c.want.Class != TypeScalar || wp.Carrier != dialect.BuiltinNumber {
					return false, false
				}
				// Registry.ScalarCarrier walks enums/defines
				// to their storage carrier (plain enums
				// reach Number through their int base;
				// gx-decl-enumvar-to-number).
				if ac, ok := c.r.ScalarCarrier(c.actual); ok {
					switch ac {
					case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinFloat, dialect.BuiltinNumber, dialect.BuiltinBigFloat:
						return true, true
					}
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.bare-entity", Why: "bare entity accepts any entity-view actual, never the reverse", Source: "canAssign rootEntityType rule; stock probe rejected bare -> entity<Comp>"},
			Try: func(c assignCtx) (bool, bool) {
				if isBareEntity(c.want) && isEntityGeneric(c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.entity-view", Why: "entity<Entity> is the root view accepting every entity view, and a [combine Base] component view assigns to its base view transitively; reverse directions reject", Source: "canAssign rootEntityType + entityComponentAssignable"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.entityViewAssignable(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.string-any", Why: "string accepts any valid actual before alias expansion on either side (a binary-alias actual such as StringOrLocString flows to string); suppressed for alias leaves via noStringRule", Source: "assignmentCompatibleAtMode string check"},
			Try: func(c assignCtx) (bool, bool) {
				if wp, ok := c.want.Payload.(*ScalarTypePayload); ok && !c.noStringRule && wp.Carrier == dialect.BuiltinString && c.want.Class == TypeScalar {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.alias-want", Why: "alias on the want side evaluates the alias expression against the actual type; a cyclic or undeclared alias decides false", Source: "aliasAccepts"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.want.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindAlias {
					return false, false
				}
				info, ok := c.r.infoOf(p.Target)
				if !ok || info.AliasExpr == nil || c.seen[p.Target] {
					return false, true
				}
				c.seen[p.Target] = true
				defer delete(c.seen, p.Target)
				return c.r.aliasAcceptsTypes(p.Target.Module, info.AliasExpr, c.actual, c.inContainer, true, c.seen), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.alias-actual", Why: "alias on the actual side expands single-leaf aliases to their target and recurses; binary aliases have no single target; cyclic pairs fail closed", Source: "aliasAccepts operandAssignable; seen guard"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.actual.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindAlias {
					return false, false
				}
				if c.seen[p.Target] {
					return false, true
				}
				info, ok := c.r.infoOf(p.Target)
				if !ok || info.AliasExpr == nil {
					return false, true
				}
				c.seen[p.Target] = true
				defer delete(c.seen, p.Target)
				if !info.AliasLeaf.Valid() {
					return false, true
				}
				return c.r.assignable(c.want, info.AliasLeaf, c.inContainer, c.noStringRule, c.seen), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.func-signature", Why: "function types compare by signature; this row DECIDES whenever either side is func-shaped, even on mismatch", Source: "sameFunctionType"},
			Try: func(c assignCtx) (bool, bool) {
				wf, wok := c.r.funcSignatureOf(c.want)
				if !wok && !isFuncish(c.actual) {
					return false, false
				}
				af, aok := c.r.funcSignatureOf(c.actual)
				return wok && aok && c.r.sameFuncSignatureForFit(wf, af), true
			},
		},
		{
			Rule: contract.Rule{ID: "assign.enum-carrier", Why: "enum value flows to its storage carrier; nominal chains reach the same rule through ScalarCarrier on the way to object roots", Source: "enumScalar branch"},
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
			Rule: contract.Rule{ID: "assign.nominal-chain", Why: "want appears in actual's parent chain (nominal inheritance)", Source: "nominal assignment"},
			Try: func(c assignCtx) (bool, bool) {
				if c.r.nominalAssignable(c.want, c.actual) {
					return true, true
				}
				return false, false
			},
		},
		{
			Rule: contract.Rule{ID: "assign.enum-element", Why: "enum values flow to their element type, covering [element T] define targets the carrier row cannot see; failure falls through (seen guard keeps cyclic element decorators fail-closed)", Source: "declarationValueAssignable enumElementType branch"},
			Try: func(c assignCtx) (bool, bool) {
				p, ok := c.actual.Payload.(*NamedTypePayload)
				if !ok || p.Target.Kind != KindEnum || c.seen[p.Target] {
					return false, false
				}
				// Only [element T] enums flow through their
				// element type; plain enums reach targets
				// only via the carrier row above (stock
				// rejects plain enum -> int64/float/
				// BigFloat widens, generator matrix
				// gx-decl-enumvar-to-*).
				if info, ok := c.r.infoOf(p.Target); !ok || !info.EnumHasElement {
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
			Rule: contract.Rule{ID: "assign.collection-recurse", Why: "collections recurse element-wise inside the container (string rule applies to elements too: noStringRule resets to false, matching recursion through assignmentCompatibleAtMode)", Source: "assignmentCompatibleAtMode recursion"},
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
// "&" is all (aliasAccepts accepts).
func (r *Registry) aliasAcceptsTypes(from Module, expr ast.AliasExpr, actual TypeHandle, inContainer, noStringRule bool, seen map[SymbolID]bool) bool {
	switch e := expr.(type) {
	case *ast.AliasParenExpr:
		return r.aliasAcceptsTypes(from, e.Inner, actual, inContainer, noStringRule, seen)
	case *ast.AliasTypeExpr:
		leaf, ok := r.resolveType(from, e.Type)
		if !ok {
			return false
		}
		return r.assignable(leaf, actual, inContainer, noStringRule, seen)
	case *ast.AliasBinaryExpr:
		left := r.aliasAcceptsTypes(from, e.Left, actual, inContainer, noStringRule, seen)
		if e.Op == ast.AliasOr && left {
			return true
		}
		right := r.aliasAcceptsTypes(from, e.Right, actual, inContainer, noStringRule, seen)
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
	cand, ok := r.candidateFromDecl(p.Target)
	if !ok {
		return nil, false
	}
	fp := candToFuncPayload(cand)
	return &fp, true
}

func sameFuncSignature(a, b *FuncTypePayload) bool {
	return a.Async == b.Async && sameParams(a.Params, b.Params) &&
		a.HasResult == b.HasResult && (!a.HasResult || SameType(a.Result, b.Result))
}

// sameFuncSignatureForFit is sameFuncSignature with
// mirror-alias equivalence on parameter/result types:
// deprecated mirror aliases (CustomHudWidgetID ≡
// CustomUIWidgetID, one wire ID) are distinct named types
// but interchangeable in signatures at assignment fit
// (probe v1carrier_accept line 40). DisambiguateFuncValue
// keeps the strict free form for overload filtering.
func (r *Registry) sameFuncSignatureForFit(a, b *FuncTypePayload) bool {
	if a.Async != b.Async || len(a.Params) != len(b.Params) || a.HasResult != b.HasResult {
		return false
	}
	for i := range a.Params {
		if a.Params[i].Out != b.Params[i].Out || !r.sameParamType(a.Params[i].Type, b.Params[i].Type) {
			return false
		}
	}
	return !a.HasResult || r.sameParamType(a.Result, b.Result)
}

func (r *Registry) sameParamType(a, b TypeHandle) bool {
	return SameType(a, b) || r.sameMirrorNamed(a, b)
}
