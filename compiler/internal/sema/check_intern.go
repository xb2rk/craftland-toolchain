package sema

import (
	"sort"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

// SpaceForKind exposes the symbol-phase allocation space for a
// declaration kind so lower can look up numeric IDs without
// duplicating the kind→space table.
func SpaceForKind(k Kind) (alloc.Space, bool) {
	return namedSpace(k)
}

// InternDerivedTypes pre-interns every structural type shape
// reachable from a CheckResult into al, in deterministic
// traversal order (span order). Session calls it after
// AllocateNamedSymbols and before FreezeTypes: afterwards the
// TypeIDs projections (declared/storage/return) for these
// shapes hit, and any shape the walker produced but this pass
// missed surfaces as an alloc.MissingTypes failure at lower
// instead of a silent 0. The visit resolves the full TypeIDs
// set, not just DerivedTypeID: entity<T> return keys are
// interned only by the return projection, so a declared-only
// walk missed them and lower fell back to storage silently
// (A-UIW root cause, D2). Scalar and named handles intern
// nothing (pins/allocated IDs already exist); recursion covers
// nested shapes (func params, collection elements).
func (r *Registry) InternDerivedTypes(res *CheckResult, al *alloc.Allocator) {
	if res == nil || al == nil {
		return
	}
	// Receiver singleton return IDs pre-intern here, in the
	// symbol phase, so lower's post-freeze lookups hit (the
	// bare-entity handles themselves never intern). No editor
	// snapshot: ReceiverReturnID is a no-op (Phase 8 C3).
	r.ReceiverReturnID(false, al)
	r.ReceiverReturnID(true, al)
	seen := map[TypeHandle]bool{}
	var visit func(h TypeHandle)
	visit = func(h TypeHandle) {
		if !h.Valid() || seen[h] {
			return
		}
		seen[h] = true
		r.TypeIDs(h, al)
		switch p := h.Payload.(type) {
		case *ListTypePayload:
			visit(p.Elem)
		case *MapTypePayload:
			visit(p.Key)
			visit(p.Elem)
		case *FuncTypePayload:
			for _, prm := range p.Params {
				visit(prm.Type)
			}
			if p.HasResult {
				visit(p.Result)
			}
		case *GenericTypePayload:
			for _, a := range p.Args {
				visit(a)
			}
		}
	}
	nodes := make([]ast.Node, 0, len(res.ByNode))
	for n := range res.ByNode {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		si, sj := nodes[i].Span(), nodes[j].Span()
		if si.Path != sj.Path {
			return si.Path < sj.Path
		}
		if si.StartByte != sj.StartByte {
			return si.StartByte < sj.StartByte
		}
		if si.EndByte != sj.EndByte {
			return si.EndByte < sj.EndByte
		}
		return false
	})
	for _, n := range nodes {
		if rv := res.ByNode[n]; rv.HasType {
			visit(rv.Type)
		}
	}
	sigNodes := make([]ast.Node, 0, len(res.Sigs))
	for n := range res.Sigs {
		sigNodes = append(sigNodes, n)
	}
	sort.Slice(sigNodes, func(i, j int) bool {
		si, sj := sigNodes[i].Span(), sigNodes[j].Span()
		if si.Path != sj.Path {
			return si.Path < sj.Path
		}
		return si.StartByte < sj.StartByte
	})
	for _, n := range sigNodes {
		sig := res.Sigs[n]
		for _, p := range sig.Params {
			visit(p.Type)
		}
		if sig.HasResult {
			visit(sig.Result)
		}
	}
	fields := make([]*ast.FieldDecl, 0, len(res.Fields))
	for fd := range res.Fields {
		fields = append(fields, fd)
	}
	sort.Slice(fields, func(i, j int) bool {
		si, sj := fields[i].Span(), fields[j].Span()
		if si.Path != sj.Path {
			return si.Path < sj.Path
		}
		return si.StartByte < sj.StartByte
	})
	for _, fd := range fields {
		if rf := res.Fields[fd]; rf.HasType {
			visit(rf.Type)
		}
	}
	// Type-position handles (TypesBySpan) can carry derived
	// shapes no node verdict references (cast/generic targets).
	spans := make([]contract.Span, 0, len(res.TypesBySpan))
	for sp := range res.TypesBySpan {
		spans = append(spans, sp)
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].Path != spans[j].Path {
			return spans[i].Path < spans[j].Path
		}
		if spans[i].StartByte != spans[j].StartByte {
			return spans[i].StartByte < spans[j].StartByte
		}
		return spans[i].EndByte < spans[j].EndByte
	})
	for _, sp := range spans {
		visit(res.TypesBySpan[sp])
	}
}
