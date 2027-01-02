package sema

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler/internal/contract"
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
		mres = c.reg.matchCall(cands, callArgs, mode, ctx)
		if mres.Status == MatchFound {
			winner = &cands[mres.Index]
		}
	}
	c.warnCallDeprecated(cands, winner, node.Span())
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
		if len(cands) == 0 && !pkgAmbiguous && mres.Status != MatchAmbiguous && !gatherDiagged && cb.Fail != bindInvalidFuncExp {
			if id := calleeIdent(callee); id != nil {
				if c.isValueIdent(id.Name) {
					// The name resolves to a non-callable
					// value (local/param/field): stock
					// reports CallUndefAPI naming the
					// builtin packages that could supply
					// a function of that name.
					c.diagk(RuleSemaCallNone, DiagKindCallUndefAPI, id.Span(),
						"Cannot call undefined built-in API:%s, it is speculated that the package that may need to be imported: %s",
						id.Name, c.builtinFuncPackages(id.Name))
				} else if c.hasGraph && c.reg.hasGraphFunc(c.graphID, id.Name) {
					// The func exists but its signature
					// types failed to resolve (already
					// diagnosed at the declaration);
					// stock emits no call diagnostic.
					c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
					return RuntimeValue(TypeHandle{})
				} else {
					c.diagUnresolvedName(id.Name, id.Span())
				}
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
		if cb.Fail == bindInvalidFuncExp {
			// Callee expression is a valid non-function
			// value (index/call result): stock
			// Error_CallFuncByInvalidFuncExp at the
			// callee (index callees anchor at the
			// bracket; probes 2026-12-31 v1/v2).
			span := callee.Span()
			if ix, isIndex := callee.(*ast.IndexExpr); isIndex && ix.BracketSpan.StartLine > 0 {
				span = ix.BracketSpan
			}
			c.diagk(RuleSemaCallNone, DiagKindCallFuncByInvalidFuncExp, span, "call through a non-function expression")
			c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
			return RuntimeValue(TypeHandle{})
		}
		rule := RuleSemaCallNone
		kind := DiagKindCallGeneric
		name := calleeName(callee)
		msg := fmt.Sprintf("call to %s does not bind", name)
		// Anchor policy (stock probes): argument-fit
		// failures anchor at the offending argument;
		// method-style calls on a value anchor at the
		// member name; every other bind failure anchors
		// at the call head (node span).
		diagSpan := node.Span()
		if m, isMember := callee.(*ast.MemberExpr); isMember {
			if _, isLib := c.memberCallLibrary(m); !isLib && m.NameSpan.StartLine > 0 {
				diagSpan = m.NameSpan
			}
		}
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
				if c.reg.matchCall([]Candidate{cand}, callArgs, mode, ctx).Status == MatchFound {
					n++
				}
			}
			if n < 2 {
				n = 2
			}
			msg = fmt.Sprintf("call to %s does not bind: ambiguous (%d candidates)", name, n)
		case c.callModeRejected(cands, len(args), mode, ctx):
			msg += fmt.Sprintf(": mode %s not accepted", mode)
			// Expression-position call to a result-less
			// callee is stock's ValueFuncNonValue.
			if mode == CallExpression && len(cands) > 0 && !cands[0].HasResult {
				kind = DiagKindValueFuncNonValue
				msg = fmt.Sprintf("Function '%s' is declared to return a value but doesn't have a return statement. Add a return statement with appropriate value type", name)
			}
			// Stock splits mode failures by async shape
			// (probes 2026-12-31): start/wait on a
			// non-async callee is AsyncCallFuncWithNotAsync;
			// an async callee reached without async
			// context (plain/expression call from a sync
			// caller, or builtin async start from sync)
			// is FuncDefMissAsync naming the caller.
			if kind == DiagKindValueFuncNonValue {
				// already classified above
			} else if mode == CallStart || mode == CallWait {
				// Async-shape failures present under the
				// call-mode rule in stock presentation
				// (REA probe 2027-01-02: start/wait on a
				// non-async callee renders
				// Error_AsyncCallFuncWithNotAsync).
				rule = RuleSemaCallMode
				if anyAsyncCandidate(cands) {
					kind = DiagKindFuncDefMissAsync
					diagSpan = c.callerSpan(diagSpan)
					msg = fmt.Sprintf("A function with an asynchronous process must be declared as async: %s", c.callerDisplay())
				} else {
					kind = DiagKindAsyncCallNotAsync
					msg = "A non-async function cannot be declared with an async call."
				}
			} else if anyAsyncCandidate(cands) {
				rule = RuleSemaCallMode
				kind = DiagKindFuncDefMissAsync
				diagSpan = c.callerSpan(diagSpan)
				msg = fmt.Sprintf("A function with an asynchronous process must be declared as async: %s", c.callerDisplay())
			}
		case c.callArityMismatch(cands, callArgs, mode):
			msg += ": arity"
			kind = DiagKindCallArity
		default:
			if idx, param, paramOut, ok := c.callArgMismatch(cands, callArgs, mode, ctx); ok {
				kind = DiagKindCallArgNotFit
				actual := c.typeNameOf(callArgs[idx].Value)
				if callArgs[idx].OutName != "" {
					actual = "out var " + callArgs[idx].OutName
				}
				msg = fmt.Sprintf("call to %s does not bind: argument %d does not fit (expected %s, actual %s)", name, idx+1, c.typeName(param), actual)
				if idx < len(args) && args[idx].Span().StartLine > 0 {
					diagSpan = args[idx].Span()
				}
				// Out-shape mismatches present distinctly
				// in stock (probes 2026-12-31 o1/o2): a
				// value for an out parameter anchors at
				// the argument; an out var for a plain
				// parameter anchors at the variable name.
				if paramOut && callArgs[idx].OutName == "" {
					kind = DiagKindParamIsOut
				} else if !paramOut && callArgs[idx].OutName != "" {
					kind = DiagKindParamIsNotOut
					if ov, isOut := args[idx].(*ast.OutVarArgExpr); isOut && ov.NameSpan.StartLine > 0 {
						diagSpan = ov.NameSpan
					}
				}
			}
		}
		// When every bind failure is explained by
		// invalid-typed arguments (already diagnosed at
		// their sites), stock stays silent about the call.
		if (kind == DiagKindCallGeneric || kind == DiagKindCallArgNotFit) &&
			c.explainedByInvalidArgs(cands, callArgs, mode, ctx) {
			c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
			return RuntimeValue(TypeHandle{})
		}
		c.diagk(rule, kind, diagSpan, "%s", msg)
		c.record(node, Resolved{Ref: NewCallRef(SymbolID{}, false, mode, TypeHandle{}, false), HasRef: true})
		return RuntimeValue(TypeHandle{})
	}
	// Calls into opposite-platform imported graphs were
	// already diagnosed at the import; stock adds no
	// per-call platform diag for them (probe cs1).
	if !c.remotePlatform[winner.Target.Module] {
		c.platformDiag(winner.Platform, PointCall, calleeName(callee), node.Span())
	}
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
			if argVals[i].Type.Valid() && SameType(argVals[i].Type, winner.Params[i].Type) {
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

// calleeIdent unwraps parens (and a generic postfix head) to
// the identifier naming a zero-candidate callee, or nil.
// isValueIdent reports whether name resolves to a plain
// local/param/field value (not a callable declaration).
func (c *checker) isValueIdent(name string) bool {
	if _, ok := c.lookupLocal(name); ok {
		return true
	}
	if c.fields != nil {
		_, isField := c.fields[name]
		return isField
	}
	return false
}

// builtinFuncPackages renders the Go-slice style list of
// builtin module files exporting a func of this name
// ([] when none), for CallUndefAPI diagnostics.
func (c *checker) builtinFuncPackages(name string) string {
	seen := map[string]bool{}
	var pkgs []string
	for _, e := range c.reg.Entries(KindFunc, name) {
		mod := e.Symbol.ID.Module
		if mod.Origin != OriginBuiltin {
			continue
		}
		base := filepath.Base(mod.Path)
		if !seen[base] {
			seen[base] = true
			pkgs = append(pkgs, base)
		}
	}
	sort.Strings(pkgs)
	return "[" + strings.Join(pkgs, " ") + "]"
}

// anyAsyncCandidate reports whether any gathered
// candidate is async (mode-failure classification).
func anyAsyncCandidate(cands []Candidate) bool {
	for _, cand := range cands {
		if cand.Async {
			return true
		}
	}
	return false
}

// callerSpan returns the enclosing function's span for
// FuncDefMissAsync diagnostics (stock anchors at the
// caller's func keyword), falling back to the call span
// outside any function body.
func (c *checker) callerSpan(fallback contract.Span) contract.Span {
	if c.fnSpan.StartLine > 0 {
		return c.fnSpan
	}
	return fallback
}

// callerDisplay names the enclosing function for
// FuncDefMissAsync messages: the func name, AnonFunc:L:C
// inside anon funcs, else the enclosing graph name.
func (c *checker) callerDisplay() string {
	if c.fnName != "" {
		return c.fnName
	}
	if c.graph != nil {
		return c.graph.Name
	}
	return "<unknown>"
}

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
	if qmod := c.reg.qualifiedImport(c.mod, id.Name, m.Name); qmod.Path != "" {
		return display(qmod), true
	}
	if im, isAlias := c.importAliasOf(id.Name); isAlias {
		return display(im.Module), true
	}
	return "", false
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
