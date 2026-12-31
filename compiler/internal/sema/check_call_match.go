package sema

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
// position, the first viable candidate's parameter type,
// and its out flag (for ParamIsOut/NotOut presentation).
func (c *checker) callArgMismatch(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) (int, TypeHandle, bool, bool) {
	viable := c.viableCallCandidates(cands, args, mode, ctx)
	if len(viable) == 0 {
		return 0, TypeHandle{}, false, false
	}
	for idx := range args {
		// An invalid-typed argument was already diagnosed
		// at its own site (unresolved name, failed operator);
		// stock never reports it as an argument mismatch —
		// later valid mismatches still report (probes
		// 2026-12-31 k1-k3).
		if args[idx].OutName == "" && !args[idx].Value.Type.Valid() &&
			args[idx].Value.Form.Kind != FormNil {
			continue
		}
		allReject := true
		for _, ci := range viable {
			cand := cands[ci]
			p := cand.Params[idx]
			a := args[idx]
			rejected := (a.OutName != "") != p.Out ||
				(!p.Out && !c.reg.compatibleValue(p.Type, a.Value, CallCompat(cand.Builtin)))
			if !rejected {
				allReject = false
				break
			}
		}
		if allReject {
			p := cands[viable[0]].Params[idx]
			return idx, p.Type, p.Out, true
		}
	}
	return 0, TypeHandle{}, false, false
}

// explainedByInvalidArgs reports whether some candidate
// would bind if every invalid-typed argument (already
// diagnosed at its own site) fitted its parameter. When it
// does, stock emits no call diagnostic at all (probes
// 2026-12-31: Sink(Nope), Sink(Quaternion+Quaternion)).
func (c *checker) explainedByInvalidArgs(cands []Candidate, args []CallArg, mode CallMode, ctx MatchContext) bool {
	for i := range cands {
		cand := &cands[i]
		if len(args) > len(cand.Params) {
			continue
		}
		aug := make([]CallArg, len(args))
		changed := false
		for j := range args {
			aug[j] = args[j]
			v := args[j].Value
			if args[j].OutName == "" && !v.Type.Valid() && v.Form.Kind != FormNil {
				aug[j].Value = RuntimeValue(cand.Params[j].Type)
				changed = true
			}
		}
		if !changed {
			continue
		}
		if res := c.reg.matchCall([]Candidate{*cand}, aug, mode, ctx); res.Status == MatchFound {
			return true
		}
	}
	return false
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
