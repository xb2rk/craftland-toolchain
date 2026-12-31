package sema

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// CallMode is the invocation shape of a call site, mirroring
// the irpkg.CallMode acceptance rules (acceptCallMode).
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
// literal defaults, matching the bindCall fill rule that a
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
// is pure and mutates nothing, replacing the temporary-scope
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
// outcome, kept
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

// matchCall binds args to exactly one candidate, following
// bindCall's acceptance order:
//
// 1. duplicate out-var names never match;
// 2. candidates are filtered by arity (params >= args) and
// call-mode acceptance (acceptCallMode);
// 3. missing trailing parameters fill only from non-out
// defaults, in order;
// 4. every parameter must have a resolved type, out flags
// must pair exactly, and value arguments must satisfy
// callArgumentAssignable;
// 5. the first matching candidate wins unless a second also
// matches, which is Ambiguous (never first-wins).
//
// Expected-type re-binding of unbound arguments (
// bindAfterType) and platform checks belong to the expression
// checker families that construct the resolved args; this
// function is the pure matching core they share.
func (r *Registry) matchCall(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) MatchResult {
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
			// callArgumentAssignable: erased builtin
			// collections, func-signature equivalence, and
			// nil-to-nullable ride the call-arg context.
			if !p.Out && !r.compatibleValue(p.Type, a.Value, CallCompat(c.Builtin)) {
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
		return c.Async && (ctx.AsyncContext || c.Target.Module.Origin != OriginBuiltin)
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

// visibleBuiltinCandidates filters builtin candidates to the
// caller's imported modules. Package resolution precedes
// argument checks: two imported modules exporting the name is
// ambiguous-package even if the arguments fit only one (
// visibleBuiltinCalls). A single candidate is filtered too:
// a bare builtin name is visible only when its module is
// imported (stock probe: bare ToString without importing
// Convert.fcc is undefined; importing any other module does
// not help).
func (r *Registry) visibleBuiltinCandidates(from Module, name string, cands []Candidate) (visible []Candidate, ambiguousPackage bool) {
	module := ""
	for _, c := range cands {
		if !r.visible(from, Module{Origin: OriginBuiltin, Path: c.Module}, "", name) {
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

// candidateFromDecl returns the candidate precomputed into
// the target's DeclInfo at Build (func, func header,
// declare func, or funcpoint). The returned Params slice is
// a copy; callers may stamp Builtin/Platform on the result.
func (r *Registry) candidateFromDecl(target SymbolID) (Candidate, bool) {
	info, ok := r.infoOf(target)
	if !ok || !info.HasCandidate {
		return Candidate{}, false
	}
	cand := info.Candidate
	cand.Params = append([]CallParam(nil), cand.Params...)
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

// graphFunc is one named graph func candidate plus its
// graph-local slot (index among the owner's funcs).
type graphFunc struct {
	cand Candidate
	slot int
}

// graphFuncCandidates is the single owner scan for "funcs
// named name declared on owner": members in declaration
// order, CandidateFromDecl facts, func-local slots. Value
// disambiguation and call gathering both consume it — the
// per-consumer differences (platform stamping at call
// position, recording) stay at the consumers.
func (r *Registry) graphFuncCandidates(owner SymbolID, name string) []graphFunc {
	var out []graphFunc
	slot := 0
	for _, m := range r.membersOf(owner) {
		if m.ID.Kind != KindFunc {
			continue
		}
		if m.ID.Name == name {
			if cand, ok := r.candidateFromDecl(m.ID); ok {
				out = append(out, graphFunc{cand: cand, slot: slot})
			}
		}
		slot++
	}
	return out
}

// hasGraphFunc reports whether owner declares any func
// member of this name, candidate-shaped or not (a func
// whose signature types failed to resolve still exists
// for call diagnostics: stock reports the sig errors
// only, never "unresolved name" at its call sites).
func (r *Registry) hasGraphFunc(owner SymbolID, name string) bool {
	for _, m := range r.membersOf(owner) {
		if m.ID.Kind == KindFunc && m.ID.Name == name {
			return true
		}
	}
	return false
}

// FuncValueCandidate is one named function usable as a value,
// with its graph-local slot (index among the graph's funcs in
// declaration order, bindFunctionValue).
type FuncValueCandidate struct {
	Slot int
	Sig  FuncTypePayload
}

// DisambiguateFuncValue selects the overload for a function
// value: with an expected type, candidates whose signatures
// are equivalent compete; without one, the name alone must be
// unique. Zero matches is None, more than one is Ambiguous.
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
