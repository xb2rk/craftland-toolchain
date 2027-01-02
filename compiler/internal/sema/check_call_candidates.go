package sema

import (
	"path/filepath"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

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
				c.diagUnresolvedName(qualifiedTypeName(a), a.Span())
			}
		}
		if id, ok := cal.Object.(*ast.IdentExpr); ok {
			return c.resolveIdentCallee(id)
		}
		return binding{Fail: bindUnresolved}
	case *ast.ParenExpr:
		// Parenthesized callees are never direct calls in
		// stock (REA probe 2027-01-02: (F)(), (fp)() and
		// (Math.Abs)() all report
		// Error_CallFuncByInvalidFuncExp at the paren,
		// then stock panics dereferencing the result;
		// candidate rejects cleanly with the same code
		// and span). The inner expression is not checked:
		// stock reports only the invalid-func-exp diag.
		_ = cal
		return binding{Fail: bindInvalidFuncExp}
	default:
		// Expression callee (index/member chain): bind
		// through its func type, named funcpoints
		// included (fs[0](21) / m["k"](1) indirect calls,
		// stock probes 2026-12-31). A valid non-function
		// callee type is stock's invalid-func-exp failure.
		t := c.checkExpr(callee)
		cands := c.candFromValueType(t)
		if len(cands) == 0 && t.Valid() {
			return binding{Fail: bindInvalidFuncExp}
		}
		return binding{Cands: cands}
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
		for _, gf := range c.reg.graphFuncCandidates(c.graphID, id.Name) {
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
		res := c.reg.resolve(c.mod, origin, KindFunc, id.Name, origin == OriginEditor)
		if res.Status == LookupFound {
			if cand, ok := c.reg.candidateFromDecl(res.Symbol.ID); ok {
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
		if cand, ok := c.reg.candidateFromDecl(e.Symbol.ID); ok {
			cand.Builtin = true
			builtin = append(builtin, cand)
		}
	}
	if len(builtin) > 0 {
		visible, ambiguous := c.reg.visibleBuiltinCandidates(c.mod, id.Name, builtin)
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
			if cand, ok := c.reg.candidateFromDecl(id); ok {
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
		info, ok := c.reg.infoOf(id)
		if !ok || !info.IsDefine || !info.DefineTarget.Valid() {
			return nil
		}
		h2 := info.DefineTarget
		if SameType(h2, t) {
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
			gh := c.reg.graphHead(c.mod, c.ownerName(), id.Name, false)
			if gh.HasStatic {
				c.recordGraphHead(id, gh.Static)
				cands := c.reg.projectCandidates(gh.Static, m.Name)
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
		// incl. part imports). The resolved module — never
		// the alias spelling — decides candidacy. Project
		// .fcc header funcs bind the same way (stock binds
		// the call, then rejects at the declaration with
		// Error_UserAPIInFCC; REA probe 2027-01-02).
		if qmod := c.reg.qualifiedImport(c.mod, id.Name, m.Name); qmod.Path != "" &&
			(qmod.Origin == OriginBuiltin || strings.HasSuffix(strings.ToLower(qmod.Path), ".fcc")) {
			var cands []Candidate
			for _, e := range c.reg.Entries(KindFunc, m.Name) {
				if e.Symbol.ID.Module != qmod {
					continue
				}
				if cand, ok2 := c.reg.candidateFromDecl(e.Symbol.ID); ok2 {
					cand.Builtin = qmod.Origin == OriginBuiltin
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
				if info, isGraph := c.reg.infoOf(target); isGraph && info.GraphDecl && !info.Static {
					c.recordRefType(id, h)
					c.diagk(RuleSemaCallNone, DiagKindCallMemberNonstatic, m.NameSpan, "direct call to member of non-static graph %s", id.Name)
					return binding{Fail: bindNonstatic}
				}
				c.recordRefType(id, h)
				tgt := GraphTarget{Module: target.Module, Graph: target}
				cands := c.reg.projectCandidates(tgt, m.Name)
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
	for _, gf := range c.reg.graphFuncCandidates(owner, m.Name) {
		cand := gf.cand
		if info, isDeclare := c.reg.infoOf(cand.Target); isDeclare && info.DeclareFunc {
			cand.Platform = c.declPlatform(owner)
		} else if cand.Platform == PlatformAny && owner.Kind == KindGraph && owner != c.graphID {
			// Cross-graph typed receivers carry the
			// containing graph's platform (stock probe
			// 2026-12-30); own-graph calls stay Any.
			cand.Platform = c.declPlatform(owner)
		}
		cands = append(cands, cand)
	}
	if len(cands) == 0 {
		// Member resolved to a field, not a func: stock
		// rejects the call as NotAGraph naming the owner
		// type (probe 2026-12-31, e<Comp>.Field()).
		if _, isField := c.reg.fieldFactIn(owner, m.Name); isField {
			c.diagk(RuleSemaCallNone, DiagKindNotAGraph, m.NameSpan,
				"Features not yet supported by the compiler:%s, should be a script", c.ownerDisplayName(owner))
			c.record(m, Resolved{})
			return binding{Fail: bindNoMember}
		}
	}
	c.recordCalleeMember(m, cands)
	return binding{Cands: cands}
}

// ownerDisplayName renders an owner type as stock does in
// NotAGraph messages: import alias + name when the owner
// module is imported under an alias, else the bare name.
func (c *checker) ownerDisplayName(owner SymbolID) string {
	for _, im := range c.reg.ImportsOf(c.mod) {
		if im.Module.Path == owner.Module.Path && im.Import != nil && im.Import.Alias != "" {
			return im.Import.Alias + "." + owner.Name
		}
	}
	return owner.Name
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
