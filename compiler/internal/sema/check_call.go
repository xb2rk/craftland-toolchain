package sema

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// checkCallNode binds one call (expression or statement form).
// Candidate sources are gathered in callCandidates order
// (func-typed value, own-graph funcs, visible builtin package,
// visible headers, qualified graph projections); MatchCall
// then decides. Args are checked before matching so their
// CastValues feed the pure matcher; out vars are defined only
// for the winner, so failed candidates cannot leak locals.
func (c *checker) checkCallNode(node ast.Node, callee ast.Expr, args []ast.Expr, mode CallMode) CastValue {
	diagsBeforeCallee := len(c.bag.Items())
	cb := c.resolveCalleeBinding(callee)
	cands, pkgAmbiguous := cb.Cands, cb.BuiltinAmbig
	gatherDiagged := len(c.bag.Items()) > diagsBeforeCallee
	argVals := make([]CastValue, len(args))
	for i, a := range args {
		if _, isOut := a.(*ast.OutVarArgExpr); isOut {
			c.record(a, Resolved{})
			continue
		}
		// Contextual literals (bare braces, unnamed tuples)
		// take their type from the parameter. When every
		// candidate agrees on that parameter's type, thắp
		// expected before matching so the literal's CastValue
		// carries a real type; disagreement falls back to a
		// plain check and the winner pass below re-checks.
		if isContextualLiteral(a) {
			if h, ok := c.agreedParamType(cands, i, len(args), mode); ok {
				argVals[i] = c.checkExprExpectedFull(a, h)
				continue
			}
		}
		argVals[i] = c.checkExprFull(a)
	}
	callArgs := make([]CallArg, len(args))
	for i, a := range args {
		if ov, isOut := a.(*ast.OutVarArgExpr); isOut {
			callArgs[i] = CallArg{OutName: ov.Name}
		} else {
			callArgs[i] = CallArg{Value: argVals[i]}
		}
	}
	ctx := MatchContext{AsyncContext: c.asyncContext()}
	var winner *Candidate
	var mres MatchResult
	if len(cands) > 0 {
		sortCandidates(cands)
		mres = c.reg.MatchCall(cands, callArgs, mode, ctx)
		if mres.Status == MatchFound {
			winner = &cands[mres.Index]
		}
	}
	if winner == nil {
		for _, a := range args {
			if ov, isOut := a.(*ast.OutVarArgExpr); isOut {
				c.defineLocal(ov.Name, TypeHandle{}, false)
			}
		}
		// Zero candidates: the callee itself did not resolve.
		// Report exactly that (bare name undefined at its
		// span, member undefined in its library at the member
		// span) instead of a generic bind failure — and never
		// cascade a second diagnostic when gathering already
		// diagnosed the head (unknown object, non-static
		// graph direct call).
		if len(cands) == 0 && !pkgAmbiguous && mres.Status != MatchAmbiguous && !gatherDiagged {
			if id := calleeIdent(callee); id != nil {
				c.diagk(RuleSemaUnresolvedName, DiagKindUndefined, id.Span(), "unresolved name %s", id.Name)
				c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
				return RuntimeValue(TypeHandle{})
			}
			if m, isMember := callee.(*ast.MemberExpr); isMember {
				if lib, ok := c.memberCallLibrary(m); ok {
					c.diagk(RuleSemaUnresolvedName, DiagKindUndefinedDomain, m.NameSpan, "unresolved member %s in library %s", m.Name, lib)
					c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
					return RuntimeValue(TypeHandle{})
				}
			}
		}
		rule := RuleSemaCallNone
		kind := DiagKindCallGeneric
		name := calleeName(callee)
		msg := fmt.Sprintf("call to %s does not bind", name)
		switch {
		case len(cands) == 0 && gatherDiagged:
			// The head diagnostic already says it; record
			// the failed call without a second error.
			c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
			return RuntimeValue(TypeHandle{})
		case pkgAmbiguous || mres.Status == MatchAmbiguous:
			rule = RuleSemaCallAmbiguous
			n := 0
			for _, cand := range cands {
				if c.reg.MatchCall([]Candidate{cand}, callArgs, mode, ctx).Status == MatchFound {
					n++
				}
			}
			if n < 2 {
				n = 2
			}
			msg = fmt.Sprintf("call to %s does not bind: ambiguous (%d candidates)", name, n)
		case c.callModeRejected(cands, len(args), mode, ctx):
			msg += fmt.Sprintf(": mode %s not accepted", mode)
		case c.callArityMismatch(cands, callArgs, mode):
			msg += ": arity"
			kind = DiagKindCallArity
		default:
			if idx, param, ok := c.callArgMismatch(cands, callArgs, mode, ctx); ok {
				actual := c.typeNameOf(callArgs[idx].Value)
				if callArgs[idx].OutName != "" {
					actual = "out var " + callArgs[idx].OutName
				}
				msg = fmt.Sprintf("call to %s does not bind: argument %d does not fit (expected %s, actual %s)", name, idx+1, c.typeName(param), actual)
			}
		}
		c.diagk(rule, kind, node.Span(), "%s", msg)
		c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
		return RuntimeValue(TypeHandle{})
	}
	c.platformDiag(winner.Platform, PointCall, calleeName(callee), node.Span())
	// Contextual literal args take their type from the
	// winning parameter (bare braces, unnamed tuples). Args
	// already checked against this exact type in the agreed-
	// param pre-pass are not re-checked (re-checking would
	// re-run side-effecting subexpressions like out-var calls).
	for i, a := range args {
		if i >= len(winner.Params) || winner.Params[i].Out {
			continue
		}
		if isContextualLiteral(a) {
			if r, ok := c.res.ByNode[a]; ok && r.HasType && SameType(r.Type, winner.Params[i].Type) {
				continue
			}
			c.checkExprExpected(a, winner.Params[i].Type)
		}
	}
	for i, a := range args {
		ov, isOut := a.(*ast.OutVarArgExpr)
		if !isOut {
			continue
		}
		if i < len(winner.Params) {
			pt := winner.Params[i].Type
			c.defineOutLocal(ov.Name, pt, pt.Valid(), ov.NameSpan)
			c.record(ov, Resolved{Type: pt, HasType: pt.Valid()})
		} else {
			c.defineLocal(ov.Name, TypeHandle{}, false)
		}
	}
	result := winner.Result
	c.record(node, Resolved{
		Ref:    NewCallRef(winner.Target, winner.HasTarget, mode, result, winner.HasResult),
		HasRef: true, Type: result, HasType: winner.HasResult,
	})
	if !winner.HasResult {
		return RuntimeValue(TypeHandle{})
	}
	if winner.HasTarget {
		// Fresh-call identity for the constructor rule.
		return CastValue{Type: result, Form: ValueForm{
			Kind: FormRuntime, CtorTarget: winner.Target, HasCtor: true,
		}}
	}
	return RuntimeValue(result)
}

// callArityMismatch reports whether no candidate survives
// MatchCall's arity/mode/defaults filter (steps 2-3) — the
// failure stock reports as an argument-count mismatch. It
// mirrors agreedParamType's viability exactly; duplicate
// out-var names are not arity failures.
func (c *checker) callArityMismatch(cands []Candidate, args []CallArg, mode CallMode) bool {
	if len(cands) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, a := range args {
		if a.OutName == "" {
			continue
		}
		if seen[a.OutName] {
			return false
		}
		seen[a.OutName] = true
	}
	for _, cand := range cands {
		if len(cand.Params) < len(args) || !acceptCallMode(cand, mode, MatchContext{AsyncContext: c.asyncContext()}) {
			continue
		}
		viable := true
		for j := len(args); j < len(cand.Params); j++ {
			p := cand.Params[j]
			if !p.HasDefault || p.Out {
				viable = false
				break
			}
		}
		if viable {
			return false
		}
	}
	return true
}

// calleeIdent unwraps parens (and a generic postfix head) to
// the identifier naming a zero-candidate callee, or nil.
func calleeIdent(e ast.Expr) *ast.IdentExpr {
	switch v := e.(type) {
	case *ast.IdentExpr:
		return v
	case *ast.ParenExpr:
		return calleeIdent(v.Value)
	case *ast.GenericPostfixExpr:
		if id, ok := v.Object.(*ast.IdentExpr); ok {
			return id
		}
	}
	return nil
}

// memberCallLibrary resolves a member callee's object to the
// library display name when the object head is an import
// alias: builtin modules by bare file name, project modules
// project-relative ("./Assets/Lib.fcc"), matching stock's
// IdentifierUndefinedInDomain template.
func (c *checker) memberCallLibrary(m *ast.MemberExpr) (string, bool) {
	id, ok := m.Object.(*ast.IdentExpr)
	if !ok || c.localShadowed(id.Name) {
		return "", false
	}
	display := func(mod Module) string {
		if mod.Origin == OriginBuiltin {
			return mod.Path
		}
		p := mod.Path
		if p == "" || strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") {
			return p
		}
		return "./" + p
	}
	if qmod := c.reg.QualifiedImport(c.mod, id.Name, m.Name); qmod.Path != "" {
		return display(qmod), true
	}
	if im, isAlias := c.importAliasOf(id.Name); isAlias {
		return display(im.Module), true
	}
	return "", false
}

// viableCallCandidates returns indexes of candidates passing
// MatchCall's arity/mode/defaults filter (steps 2-3), in
// candidate order. Duplicate out-var names void the call, so
// no candidate is viable then.
func (c *checker) viableCallCandidates(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) []int {
	seen := map[string]bool{}
	for _, a := range args {
		if a.OutName == "" {
			continue
		}
		if seen[a.OutName] {
			return nil
		}
		seen[a.OutName] = true
	}
	var out []int
	for i, cand := range cands {
		if len(cand.Params) < len(args) || !acceptCallMode(cand, mode, ctx) {
			continue
		}
		viable := true
		for j := len(args); j < len(cand.Params); j++ {
			p := cand.Params[j]
			if !p.HasDefault || p.Out {
				viable = false
				break
			}
		}
		if viable {
			out = append(out, i)
		}
	}
	return out
}

// callModeRejected reports whether candidates exist with
// fitting arity/defaults (mode ignored) but every one is
// rejected by the call mode (start/wait/expression
// acceptance).
func (c *checker) callModeRejected(cands []Candidate, nargs int, mode CallMode, ctx MatchContext) bool {
	fitting := 0
	for _, cand := range cands {
		if len(cand.Params) < nargs {
			continue
		}
		viable := true
		for j := nargs; j < len(cand.Params); j++ {
			p := cand.Params[j]
			if !p.HasDefault || p.Out {
				viable = false
				break
			}
		}
		if !viable {
			continue
		}
		fitting++
		if acceptCallMode(cand, mode, ctx) {
			return false
		}
	}
	return fitting > 0
}

// callArgMismatch finds the first argument position rejected
// by every viable candidate (out-shape mismatch or value not
// compatible with the parameter type), reporting that
// position and the first viable candidate's parameter type.
func (c *checker) callArgMismatch(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) (int, TypeHandle, bool) {
	viable := c.viableCallCandidates(cands, args, mode, ctx)
	if len(viable) == 0 {
		return 0, TypeHandle{}, false
	}
	for idx := range args {
		allReject := true
		for _, ci := range viable {
			cand := cands[ci]
			p := cand.Params[idx]
			a := args[idx]
			rejected := (a.OutName != "") != p.Out ||
				(!p.Out && !c.reg.CompatibleValue(p.Type, a.Value, CallCompat(cand.Builtin)))
			if !rejected {
				allReject = false
				break
			}
		}
		if allReject {
			return idx, cands[viable[0]].Params[idx].Type, true
		}
	}
	return 0, TypeHandle{}, false
}

// agreedParamType reports the parameter type at position i
// when every VIABLE candidate agrees on it (structurally).
// Viability mirrors MatchCall steps 2-3: arity must fit (with
// trailing non-out defaults fillable) and the call mode must
// accept the candidate — a candidate that cannot take this
// call never votes, so its parameter type cannot veto the
// expected-type retype of a contextual literal.
func (c *checker) agreedParamType(cands []Candidate, i, nargs int, mode CallMode) (TypeHandle, bool) {
	var found TypeHandle
	seen := false
	for _, cand := range cands {
		if len(cand.Params) < nargs || !acceptCallMode(cand, mode, MatchContext{AsyncContext: c.asyncContext()}) {
			continue
		}
		viable := true
		for j := nargs; j < len(cand.Params); j++ {
			if !cand.Params[j].HasDefault || cand.Params[j].Out {
				viable = false
				break
			}
		}
		if !viable || i >= len(cand.Params) || cand.Params[i].Out {
			continue
		}
		t := cand.Params[i].Type
		if !t.Valid() {
			continue
		}
		if !seen {
			found, seen = t, true
			continue
		}
		if !SameType(found, t) {
			return TypeHandle{}, false
		}
	}
	return found, seen
}

func isContextualLiteral(e ast.Expr) bool {
	switch e.(type) {
	case *ast.ListLitExpr, *ast.MapLitExpr, *ast.TupleLitExpr:
		return true
	}
	return false
}

func calleeName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.IdentExpr:
		return v.Name
	case *ast.MemberExpr:
		return v.Name
	case *ast.ParenExpr:
		return calleeName(v.Value)
	}
	return ""
}

// resolveCalleeBinding resolves a callee shape to its
// candidate binding. BuiltinAmbig reports the builtin
// package ambiguity that stock surfaces before argument
// checks.
func (c *checker) resolveCalleeBinding(callee ast.Expr) binding {
	switch cal := callee.(type) {
	case *ast.IdentExpr:
		return c.resolveIdentCallee(cal)
	case *ast.MemberExpr:
		return c.resolveMemberCallee(cal)
	case *ast.GenericPostfixExpr:
		c.checkExpr(cal.Object)
		for _, a := range cal.Args {
			if _, ok := c.resolveType(a); !ok {
				c.diag(RuleSemaTypeUnknown, a.Span(), "unknown generic argument type")
			}
		}
		if id, ok := cal.Object.(*ast.IdentExpr); ok {
			return c.resolveIdentCallee(id)
		}
		return binding{Fail: bindUnresolved}
	case *ast.ParenExpr:
		return c.resolveCalleeBinding(cal.Value)
	default:
		t := c.checkExpr(callee)
		return binding{Cands: candFromFuncType(t)}
	}
}

func (c *checker) resolveIdentCallee(id *ast.IdentExpr) binding {
	// Func-typed local/field first.
	if _, isLocal := c.lookupLocal(id.Name); isLocal {
		t := c.checkExpr(id)
		return binding{Cands: c.candFromValueType(t)}
	}
	if c.fields != nil {
		if _, isField := c.fields[id.Name]; isField {
			t := c.checkExpr(id)
			return binding{Cands: c.candFromValueType(t)}
		}
	}
	// Own-graph funcs shadow everything (callCandidates
	// local branch).
	if c.hasGraph {
		var own []Candidate
		var slots []int
		for _, gf := range c.reg.GraphFuncCandidates(c.graphID, id.Name) {
			own = append(own, gf.cand)
			slots = append(slots, gf.slot)
		}
		if len(own) == 1 {
			t := funcHandleFromCand(own[0])
			c.record(id, Resolved{Ref: NewFuncValueRef(own[0].Target, slots[0]), HasRef: true, Type: t, HasType: true})
		} else if len(own) > 1 {
			t := funcHandleFromCand(own[0])
			c.record(id, Resolved{Type: t, HasType: true})
		}
		if len(own) > 0 {
			return binding{Cands: own}
		}
	}
	// Visible project/editor header funcs.
	for _, origin := range [2]Origin{OriginProject, OriginEditor} {
		res := c.reg.Resolve(c.mod, origin, KindFunc, id.Name, origin == OriginEditor)
		if res.Status == LookupFound {
			if cand, ok := c.reg.CandidateFromDecl(res.Symbol.ID); ok {
				cand.Builtin = origin == OriginBuiltin
				t := funcHandleFromCand(cand)
				c.record(id, Resolved{Ref: NewFuncValueRef(cand.Target, -1), HasRef: true, Type: t, HasType: true})
				return binding{Cands: []Candidate{cand}}
			}
		}
	}
	// Builtin mirror package (single-candidate passthrough is
	// inside VisibleBuiltinCandidates, per).
	var builtin []Candidate
	for _, e := range c.reg.Entries(KindFunc, id.Name) {
		if e.Symbol.ID.Module.Origin != OriginBuiltin {
			continue
		}
		if cand, ok := c.reg.CandidateFromDecl(e.Symbol.ID); ok {
			cand.Builtin = true
			builtin = append(builtin, cand)
		}
	}
	if len(builtin) > 0 {
		visible, ambiguous := c.reg.VisibleBuiltinCandidates(c.mod, id.Name, builtin)
		if ambiguous {
			c.record(id, Resolved{})
			return binding{Fail: bindAmbiguous, BuiltinAmbig: true}
		}
		if len(visible) == 1 {
			t := funcHandleFromCand(visible[0])
			c.record(id, Resolved{Ref: NewFuncValueRef(visible[0].Target, -1), HasRef: true, Type: t, HasType: true})
		} else if len(visible) > 1 {
			t := funcHandleFromCand(visible[0])
			c.record(id, Resolved{Type: t, HasType: true})
		}
		return binding{Cands: visible}
	}
	c.record(id, Resolved{})
	return binding{Fail: bindUnresolved}
}

// candFromValueType builds the indirect-call candidate for a
// func-typed value: inline func payloads convert directly;
// named funcpoint types (identity stays named by design)
// resolve through their declaration.
func (c *checker) candFromValueType(t TypeHandle) []Candidate {
	// Unfold define aliases (define F2: func(...) int) to the
	// underlying func/funcpoint type so calls through a
	// define-typed local bind as indirect func-value calls
	// (stock accepts; probes 2026-12-30). Depth-capped
	// against cyclic defines.
	for depth := 0; depth < 8; depth++ {
		if cands := candFromFuncType(t); len(cands) > 0 {
			return cands
		}
		id, isNamed := namedTarget(t)
		if !isNamed {
			return nil
		}
		if id.Kind == KindFuncPoint {
			if cand, ok := c.reg.CandidateFromDecl(id); ok {
				// Value call through a funcpoint-typed
				// local/field is indirect, exactly like a
				// plain func-typed var: carrying the
				// funcpoint decl as a project-call target
				// makes emit demand a graph-func decl pos
				// that does not exist (probe 2026-12-30).
				cand.Target = SymbolID{}
				cand.HasTarget = false
				return []Candidate{cand}
			}
			return nil
		}
		dd, ok := c.reg.declOf(id).(*ast.DefineTypeDecl)
		if !ok || dd.Domain == nil {
			return nil
		}
		h2, ok := c.reg.ResolveTypeFull(id.Module, *dd.Domain)
		if !ok || SameType(h2, t) {
			return nil
		}
		t = h2
	}
	return nil
}

func candFromFuncType(t TypeHandle) []Candidate {
	p, ok := t.Payload.(*FuncTypePayload)
	if !ok || !t.Valid() {
		return nil
	}
	cand := Candidate{Async: p.Async, HasResult: p.HasResult, Result: p.Result}
	for _, prm := range p.Params {
		cand.Params = append(cand.Params, CallParam{Type: prm.Type, Out: prm.Out})
	}
	return []Candidate{cand}
}

func funcHandleFromCand(cand Candidate) TypeHandle {
	return FuncType(cand.Async, candToFuncPayload(cand).Params, cand.Result, cand.HasResult)
}

func (c *checker) resolveMemberCallee(m *ast.MemberExpr) binding {
	// Import-alias qualified: Other.Func(...) / Lib.Func(...).
	if id, ok := m.Object.(*ast.IdentExpr); ok && !c.localShadowed(id.Name) {
		// Direct calls resolve static graphs only (stock
		// Error_CallMemberNotStatic for instance graphs,
		// probe 2026-12-30); field reads through the same
		// alias still bind instance graphs (member value
		// resolver). One GraphHead lookup serves both: the
		// call position picks the static projection. The
		// lib-import gate stays: an own-graph name is not an
		// alias and reaches the type-head step below instead.
		if im, isAlias := c.importAliasOf(id.Name); isAlias &&
			im.Module.Origin == OriginProject && filepath.Ext(im.Module.Path) == ".fcg" {
			gh := c.reg.GraphHead(c.mod, c.ownerName(), id.Name, false)
			if gh.HasStatic {
				c.recordGraphHead(id, gh.Static)
				cands := c.reg.ProjectCandidates(gh.Static, m.Name)
				c.recordCalleeMember(m, cands)
				return binding{Cands: cands}
			}
			if gh.HasInstance {
				c.record(id, Resolved{})
				c.diagk(RuleSemaCallNone, DiagKindCallMemberNonstatic, m.NameSpan, "direct call to member of non-static graph %s", id.Name)
				return binding{Fail: bindNonstatic}
			}
		}
		// Stock-library qualified calls (e.g. ListLib.New where
		// ListLib aliases List.fcc): alias resolution has one
		// owner, Registry.QualifiedImport (qualifiedImport,
		// incl. part imports). The resolved builtin-tier
		// module — never the alias spelling — decides candidacy.
		if qmod := c.reg.QualifiedImport(c.mod, id.Name, m.Name); qmod.Origin == OriginBuiltin {
			var cands []Candidate
			for _, e := range c.reg.Entries(KindFunc, m.Name) {
				if e.Symbol.ID.Module != qmod {
					continue
				}
				if cand, ok2 := c.reg.CandidateFromDecl(e.Symbol.ID); ok2 {
					cand.Builtin = true
					cands = append(cands, cand)
				}
			}
			c.record(id, Resolved{})
			c.recordCalleeMember(m, cands)
			return binding{Cands: cands}
		}
		if _, isAlias := c.importAliasOf(id.Name); isAlias {
			c.record(id, Resolved{})
			return binding{Fail: bindUnresolved}
		}
		// Graph type head: GraphName.Func(...). Instance
		// graphs reject direct calls here too (the static
		// check lives in ProjectCandidates' caller).
		if h, ok2 := c.resolveType(ast.DomainType{Type: ast.TypeRef{Kind: ast.TypeNamed, Name: id.Name}}); ok2 {
			if target, isNamed := namedTarget(h); isNamed && target.Kind == KindGraph {
				if gd, isGraph := c.reg.declOf(target).(*ast.GraphDecl); isGraph && !gd.Static {
					c.recordRefType(id, h)
					c.diagk(RuleSemaCallNone, DiagKindCallMemberNonstatic, m.NameSpan, "direct call to member of non-static graph %s", id.Name)
					return binding{Fail: bindNonstatic}
				}
				c.recordRefType(id, h)
				tgt := GraphTarget{Module: target.Module, Graph: target}
				cands := c.reg.ProjectCandidates(tgt, m.Name)
				c.recordCalleeMember(m, cands)
				return binding{Cands: cands}
			}
		}
	}
	// recv<Type>.Func(...) and generic typed receivers.
	objT := c.checkExpr(m.Object)
	owner, ok := c.memberOwnerOf(objT, m.Object)
	if !ok {
		return binding{Fail: bindUnresolved}
	}
	var cands []Candidate
	for _, gf := range c.reg.GraphFuncCandidates(owner, m.Name) {
		cand := gf.cand
		if _, isDeclare := c.reg.declOf(cand.Target).(*ast.DeclareFuncDecl); isDeclare {
			cand.Platform = c.declPlatform(owner)
		} else if cand.Platform == PlatformAny && owner.Kind == KindGraph && owner != c.graphID {
			// Cross-graph typed receivers carry the
			// containing graph's platform (stock probe
			// 2026-12-30); own-graph calls stay Any.
			cand.Platform = c.declPlatform(owner)
		}
		cands = append(cands, cand)
	}
	c.recordCalleeMember(m, cands)
	return binding{Cands: cands}
}

// memberOwnerOf finds the named owner whose members m may call
// on: a named component/graph type, or the argument of an
// entity<Type> receiver (syntactic postfix included).
func (c *checker) memberOwnerOf(objT TypeHandle, obj ast.Expr) (SymbolID, bool) {
	if target, ok := namedTarget(objT); ok {
		return target, true
	}
	if objT.Class == TypeGeneric {
		if p, ok := objT.Payload.(*GenericTypePayload); ok && p.Family == dialect.FamilyEntity && len(p.Args) == 1 {
			if target, ok2 := namedTarget(p.Args[0]); ok2 {
				return target, true
			}
		}
	}
	if gp, ok := obj.(*ast.GenericPostfixExpr); ok && len(gp.Args) == 1 {
		if h, ok2 := c.resolvePostfixArg(gp.Args[0]); ok2 {
			if target, ok3 := namedTarget(h); ok3 {
				return target, true
			}
		}
	}
	return SymbolID{}, false
}

func (c *checker) recordCalleeMember(m *ast.MemberExpr, cands []Candidate) {
	if len(cands) == 0 {
		c.record(m, Resolved{})
		return
	}
	t := funcHandleFromCand(cands[0])
	if len(cands) == 1 && cands[0].HasTarget {
		// Slot is graph-local; member callees dispatch through
		// the CallRef target, so -1 (no graph slot) is honest.
		c.record(m, Resolved{Ref: NewFuncValueRef(cands[0].Target, -1), HasRef: true, Type: t, HasType: true})
		return
	}
	c.record(m, Resolved{Type: t, HasType: true})
}
