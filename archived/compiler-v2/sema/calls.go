package sema

import (
	"sort"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

// CallModeKind distinguishes ordinary calls from start/wait prefix calls
// (GRAMMAR §7.4).
type CallModeKind uint8

const (
	CallNormal CallModeKind = iota
	CallStart
	CallWait
)

// CallArg is one already-bound call argument descriptor.
type CallArg struct {
	Type           TypeRef
	IsOut          bool
	OutName        string
	Span           contract.Span
	EmptyComposite bool // bare `{}` with no declared type (GRAMMAR §10.3)
	PropertyRef    bool // member access naming a declared property
}

// CallTable resolves call targets, overload ambiguity and positional out
// parameters from the immutable Registry (OB56 V-05, B-05).
type CallTable struct {
	index *Registry
}

func NewCallTable(ix *Registry) *CallTable { return &CallTable{index: ix} }

// Candidates returns every signature a callee expression may denote, in
// deterministic owner order. A same-graph (ownerHint) hit shadows bare names.
func (ct *CallTable) Candidates(path, ownerHint string, callee ast.Expr) []CallSignature {
	if ct == nil || ct.index == nil {
		return nil
	}
	switch c := callee.(type) {
	case *ast.IdentExpr:
		if ownerHint != "" {
			if sig, ok := ct.index.Calls[ownerHint][c.Name]; ok {
				return []CallSignature{sig}
			}
		}
		var out []CallSignature
		owners := make([]string, 0, len(ct.index.Calls))
		for owner := range ct.index.Calls {
			owners = append(owners, owner)
		}
		sort.Strings(owners)
		for _, owner := range owners {
			if sig, ok := ct.index.Calls[owner][c.Name]; ok {
				out = append(out, sig)
			}
		}
		return out
	case *ast.MemberExpr:
		owner := identName(c.Target)
		if owner == "" {
			return nil
		}
		if alias := ct.index.ImportAliases[path][owner]; alias != "" {
			owner = alias
		}
		if sig, ok := ct.index.Calls[owner][c.Name]; ok {
			return []CallSignature{sig}
		}
		return nil
	case *ast.FuncLitExpr:
		sig := CallSignature{Name: "anonymous", Async: c.Func.Async}
		for _, p := range c.Func.Params {
			sig.Params = append(sig.Params, ParamRef{Name: p.Name, Type: p.Type, IsOut: p.IsOut, Default: p.Default})
		}
		if c.Func.Result != nil {
			sig.Result = c.Func.Result
		}
		return []CallSignature{sig}
	}
	return nil
}

// SingleSignature returns the sole candidate signature for a callee, if any.
func (ct *CallTable) SingleSignature(path, ownerHint string, callee ast.Expr) (CallSignature, bool) {
	cands := ct.Candidates(path, ownerHint, callee)
	if len(cands) == 1 {
		return cands[0], true
	}
	return CallSignature{}, false
}

type callFail struct {
	rank int // lower wins: arg-count < out-shape < assignment
	rule contract.RuleID
	args []any
	want string
	got  string
}

// MatchDetail matches args against sig and, on an assignment failure,
// returns the mismatched expected/actual type spellings. Funcpoint-valued
// callees do not receive default filling (OB56 V-05).
func (ct *CallTable) MatchDetail(sig CallSignature, args []CallArg, ts *TypeSystem) (bool, string, string) {
	if f := ct.matchCandidate(sig, args, ts, false); f != nil {
		return false, f.want, f.got
	}
	return true, "", ""
}

// BindCall matches arguments against every candidate (OB56 V-05): defaults
// fill trailing parameters, out arguments must sit on out parameters, and
// each value argument must be assignable in argument context. Exactly one
// match wins; more than one is ambiguous; none reports the best failure.
// found=false means no candidate existed at all.
func (ct *CallTable) BindCall(path, ownerHint string, callee ast.Expr, args []CallArg, mode CallModeKind, ts *TypeSystem, curPlatform Platform) (CallSignature, contract.RuleID, []any, bool) {
	cands := ct.Candidates(path, ownerHint, callee)
	if len(cands) == 0 {
		return CallSignature{}, contract.RuleUnknown, nil, false
	}
	// Platform visibility filters candidates before argument matching:
	// a server graph must not even see client-only APIs (GRAMMAR §4.1).
	if curPlatform == PlatformServer || curPlatform == PlatformClient {
		var visible []CallSignature
		for _, c := range cands {
			if c.Platform == PlatformAny || c.Platform == curPlatform {
				visible = append(visible, c)
			}
		}
		if len(visible) == 0 {
			sig := cands[0]
			if sig.Platform == PlatformClient {
				return sig, contract.RuleCallNonServerMetaWithServer, []any{sig.Name}, true
			}
			return sig, contract.RuleCallNonClientMetaWithClient, []any{sig.Name}, true
		}
		cands = visible
	}
	var matches []CallSignature
	var best *callFail
	for _, cand := range cands {
		if f := ct.matchCandidate(cand, args, ts, true); f == nil {
			matches = append(matches, cand)
		} else if best == nil || f.rank < best.rank {
			best = f
		}
	}
	if len(matches) > 1 {
		owners := make([]string, 0, len(matches))
		seen := map[string]bool{}
		for _, m := range matches {
			if !seen[m.Owner] {
				seen[m.Owner] = true
				owners = append(owners, m.Owner)
			}
		}
		name := matches[0].Name
		hint := name
		if len(owners) > 0 && owners[0] != "" {
			hint = owners[0] + "." + name
		}
		return CallSignature{}, contract.RuleIdentifierAmbiguous, []any{name, "[" + strings.Join(owners, ",") + "]", hint}, true
	}
	if len(matches) == 0 {
		return CallSignature{}, best.rule, best.args, true
	}
	sig := matches[0]
	if curPlatform == PlatformServer && sig.Platform == PlatformClient {
		return sig, contract.RuleCallNonServerMetaWithServer, []any{sig.Name}, true
	}
	if curPlatform == PlatformClient && sig.Platform == PlatformServer {
		return sig, contract.RuleCallNonClientMetaWithClient, []any{sig.Name}, true
	}
	if (mode == CallStart || mode == CallWait) && !sig.Async {
		return sig, contract.RuleAsyncCallFuncWithNotAsync, nil, true
	}
	if mode == CallStart && sig.Result != nil {
		return sig, contract.RuleStartValueFuncInvoke, []any{sig.Name}, true
	}
	return sig, contract.RuleUnknown, nil, true
}

// MatchOne reports whether args satisfy sig (used for funcpoint-valued
// callees such as parameters and fields, which have no registry entry).
func (ct *CallTable) MatchOne(sig CallSignature, args []CallArg, ts *TypeSystem) bool {
	return ct.matchCandidate(sig, args, ts, false) == nil
}

func (ct *CallTable) matchCandidate(sig CallSignature, args []CallArg, ts *TypeSystem, allowDefaults bool) *callFail {
	params := sig.Params
	if len(args) > len(params) {
		return &callFail{rank: 0, rule: contract.RuleArgsCountMissMatch, args: []any{len(params), len(args)}}
	}
	filled := make([]CallArg, len(args), len(params))
	copy(filled, args)
	for i := len(args); i < len(params); i++ {
		p := params[i]
		if !allowDefaults || p.IsOut || p.Default == nil {
			return &callFail{rank: 0, rule: contract.RuleArgsCountMissMatch, args: []any{len(params), len(args)}}
		}
		filled = append(filled, CallArg{Type: ct.index.ParseTypeRef(p.Type, nil)})
	}
	for i, p := range params {
		a := filled[i]
		if a.IsOut != p.IsOut {
			if a.IsOut {
				return &callFail{rank: 1, rule: contract.RuleParamIsNotOut, args: []any{p.Name, sig.Name, a.OutName}}
			}
			return &callFail{rank: 1, rule: contract.RuleParamIsOut, args: []any{p.Name, sig.Name}}
		}
		if a.IsOut {
			continue
		}
		want := ct.index.ParseTypeRef(p.Type, nil)
		if a.EmptyComposite && (want.Family == "List" || want.Family == "Map") {
			continue
		}
		if a.PropertyRef && want.Name == "Property" {
			continue
		}
		if !ts.assignableRefs(want, a.Type, AssignArgument, map[string]bool{}) {
			return &callFail{rank: 2, rule: contract.RuleAssignmentTypeNotMatch,
				args: []any{typeSpelling(p.Type), a.Type.Name},
				want: typeSpelling(p.Type), got: a.Type.Name}
		}
	}
	return nil
}

func identName(e ast.Expr) string {
	if id, ok := e.(*ast.IdentExpr); ok {
		return id.Name
	}
	return ""
}
