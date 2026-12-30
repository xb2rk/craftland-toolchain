package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// CallMode is the invocation shape of a call site, mirroring
// V1's irpkg.CallMode acceptance rules (acceptCallMode).
type CallMode uint8

const (
	CallPlain CallMode = iota
	CallStart
	CallWait
	CallExpression
)

func (m CallMode) String() string {
	switch m {
	case CallStart:
		return "start"
	case CallWait:
		return "wait"
	case CallExpression:
		return "expression"
	case CallPlain:
		return "plain"
	}
	return "unknown"
}

// CallParam is one resolved parameter of a callable candidate.
// HasDefault marks a basicLit default (the OB56 default-param
// shape, GRAMMAR §6.3); candidate builders set it only for
// literal defaults, matching V1's bindCall fill rule that a
// default must bind as a literal or nil.
type CallParam struct {
	Type       TypeHandle
	Out        bool
	HasDefault bool
}

// Candidate is one callable a call site may bind to: a resolved
// signature plus identity facts matching needs. Module is the
// declaring module path (builtin package filtering); Builtin
// marks mirror callables, whose erased-collection argument
// rules differ from source callables.
type Candidate struct {
	Target    SymbolID
	HasTarget bool
	Module    string
	Async     bool
	Params    []CallParam
	Result    TypeHandle
	HasResult bool
	Builtin   bool
	Platform  Platform
}

// CallArg is one already-resolved argument. OutName is set for
// `out var name` arguments (Value then carries no type yet;
// the winning candidate's param type becomes the variable's
// type, assigned by the checker after matching — this is also
// why failed candidates cannot leak out-var declarations: Match
// is pure and mutates nothing, replacing V1's temporary-scope
// overlay with construction order).
type CallArg struct {
	Value   CastValue
	OutName string
}

// MatchContext carries call-site facts acceptance depends on.
type MatchContext struct {
	AsyncContext bool
}

// MatchStatus is a MatchCall outcome. Ambiguous is a failure
// outcome (V1 returns false on the second match), kept
// distinct so diagnostics can say "ambiguous" instead of the
// misleading "no candidate".
type MatchStatus uint8

const (
	MatchNone MatchStatus = iota
	MatchFound
	MatchAmbiguous
)

func (s MatchStatus) String() string {
	switch s {
	case MatchFound:
		return "found"
	case MatchAmbiguous:
		return "ambiguous"
	}
	return "none"
}

// MatchResult identifies the winning candidate and how many
// trailing defaults were filled.
type MatchResult struct {
	Status         MatchStatus
	Index          int
	FilledDefaults int
}

// MatchCall binds args to exactly one candidate, following
// V1 bindCall's acceptance order:
//
//  1. duplicate out-var names never match;
//  2. candidates are filtered by arity (params >= args) and
//     call-mode acceptance (acceptCallMode);
//  3. missing trailing parameters fill only from non-out
//     defaults, in order;
//  4. every parameter must have a resolved type, out flags
//     must pair exactly, and value arguments must satisfy
//     callArgumentAssignable;
//  5. the first matching candidate wins unless a second also
//     matches, which is Ambiguous (never first-wins).
//
// Expected-type re-binding of unbound arguments (V1
// bindAfterType) and platform checks belong to the expression
// checker families that construct the resolved args; this
// function is the pure matching core they share.
func (r *Registry) MatchCall(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) MatchResult {
	seen := map[string]bool{}
	for _, a := range args {
		if a.OutName == "" {
			continue
		}
		if seen[a.OutName] {
			return MatchResult{Status: MatchNone}
		}
		seen[a.OutName] = true
	}
	found := -1
	filled := 0
	for i, c := range cands {
		if len(c.Params) < len(args) || !acceptCallMode(c, mode, ctx) {
			continue
		}
		f := 0
		ok := true
		for j := len(args); j < len(c.Params); j++ {
			p := c.Params[j]
			if !p.HasDefault || p.Out {
				ok = false
				break
			}
			f++
		}
		if !ok {
			continue
		}
		for j, p := range c.Params {
			if !p.Type.Valid() {
				ok = false
				break
			}
			if j >= len(args) {
				continue
			}
			a := args[j]
			if (a.OutName != "") != p.Out {
				ok = false
				break
			}
			// V1 callArgumentAssignable: erased builtin
			// collections, func-signature equivalence, and
			// nil-to-nullable ride the call-arg context.
			if !p.Out && !r.CompatibleValue(p.Type, a.Value, CallCompat(c.Builtin)) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if found >= 0 {
			return MatchResult{Status: MatchAmbiguous}
		}
		found, filled = i, f
	}
	if found < 0 {
		return MatchResult{Status: MatchNone}
	}
	return MatchResult{Status: MatchFound, Index: found, FilledDefaults: filled}
}

func acceptCallMode(c Candidate, mode CallMode, ctx MatchContext) bool {
	switch mode {
	case CallStart:
		// Stock: start on a BUILTIN async process from a
		// sync context rejects (Error_FuncDefMissAsync);
		// user async funcs spawn from sync contexts
		// (probes 2026-12-30 a10/a11).
		return c.Async && (ctx.AsyncContext || c.Target.Origin != OriginBuiltin)
	case CallWait:
		return c.Async && ctx.AsyncContext
	case CallExpression:
		return !c.Async && c.HasResult
	default: // CallPlain (statement position)
		return !c.Async || ctx.AsyncContext
	}
}

func isObjectScalar(h TypeHandle) bool {
	c, ok := scalarCarrierOf(h)
	return ok && c == dialect.BuiltinObject
}

func isNamedKind(h TypeHandle, k Kind) bool {
	p, ok := h.Payload.(*NamedTypePayload)
	return ok && p.Target.Kind == k
}

// VisibleBuiltinCandidates filters builtin candidates to the
// caller's imported modules. Package resolution precedes
// argument checks: two imported modules exporting the name is
// ambiguous-package even if the arguments fit only one (V1
// visibleBuiltinCalls). The V1 single-candidate passthrough
// (len < 2 returned untouched) is preserved.
func (r *Registry) VisibleBuiltinCandidates(from Module, name string, cands []Candidate) (visible []Candidate, ambiguousPackage bool) {
	if len(cands) < 2 {
		return cands, false
	}
	module := ""
	for _, c := range cands {
		if !r.Visible(from, Module{Origin: OriginBuiltin, Path: c.Module}, "", name) {
			continue
		}
		if module != "" && module != c.Module {
			return nil, true
		}
		module = c.Module
		visible = append(visible, c)
	}
	return visible, false
}

// CandidateFromDecl builds a candidate from a registered
// callable declaration (func, func header, declare func, or
// funcpoint). Parameter/result types resolve from the
// declaration's module; HasDefault is set only for basicLit
// defaults (GRAMMAR §6.3), so non-literal defaults fail to
// fill during matching, as in V1.
func (r *Registry) CandidateFromDecl(target SymbolID) (Candidate, bool) {
	from := moduleOf(target)
	var sig ast.Signature
	var async bool
	var platform Platform
	switch d := r.declOf(target).(type) {
	case *ast.FuncDecl:
		sig, async, platform = d.Sig, d.Async, PlatformFromDecorators(d.Decorators)
	case *ast.FuncHeaderDecl:
		sig, async, platform = d.Sig, d.Async, PlatformFromDecorators(d.Decorators)
	case *ast.DeclareFuncDecl:
		// Declare members carry no decorator slot in the AST;
		// their declaring graph's platform applies (checker).
		sig, async = d.Sig, d.Async
	case *ast.DefineFuncPointDecl:
		sig, async = d.Sig, d.Async
	default:
		return Candidate{}, false
	}
	cand := Candidate{Target: target, HasTarget: true, Module: target.Module, Async: async, Platform: platform}
	for _, p := range sig.Params {
		h, ok := r.ResolveType(from, p.Type)
		if !ok {
			return Candidate{}, false
		}
		cand.Params = append(cand.Params, CallParam{
			Type: h, Out: p.Out, HasDefault: isBasicLitDefault(p.Default),
		})
	}
	if sig.Result != nil {
		h, ok := r.ResolveType(from, *sig.Result)
		if !ok {
			return Candidate{}, false
		}
		cand.Result, cand.HasResult = h, true
	}
	return cand, true
}

func isBasicLitDefault(e ast.Expr) bool {
	if e == nil {
		return false
	}
	switch e.(type) {
	case *ast.LiteralExpr, *ast.VectorLitExpr:
		return true
	}
	return false
}

// FuncValueCandidate is one named function usable as a value,
// with its graph-local slot (index among the graph's funcs in
// declaration order, V1 bindFunctionValue).
type FuncValueCandidate struct {
	Slot int
	Sig  FuncTypePayload
}

// DisambiguateFuncValue selects the overload for a function
// value: with an expected type, candidates whose signatures
// are equivalent compete; without one, the name alone must be
// unique. Zero matches is None, more than one is Ambiguous
// (V1 returns false in both cases; we keep them distinct).
// Exception (stock probe 2026-12-30): a single candidate binds
// even when its signature differs from the expected type —
// stock binds the unique func value and lets the write-site
// compatibility decide (strict positions still reject).
func DisambiguateFuncValue(cands []FuncValueCandidate, expected *FuncTypePayload) (int, MatchStatus) {
	found := -1
	for i := range cands {
		if expected != nil && !sameFuncSignature(expected, &cands[i].Sig) {
			continue
		}
		if found >= 0 {
			return -1, MatchAmbiguous
		}
		found = i
	}
	if found < 0 {
		if expected != nil && len(cands) == 1 {
			return 0, MatchFound
		}
		return -1, MatchNone
	}
	return found, MatchFound
}
