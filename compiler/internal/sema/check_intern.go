package sema

import (
	"cmp"
	"slices"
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
// reachable from a CheckResult into the attached allocator, in deterministic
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
func (r *Registry) InternDerivedTypes(res *CheckResult) {
	if res == nil || r.alloc == nil {
		return
	}
	// Receiver singleton return IDs pre-intern here, in the
	// symbol phase, so lower's post-freeze lookups hit (the
	// bare-entity handles themselves never intern). No editor
	// snapshot: ReceiverReturnID is a no-op (Phase 8 C3).
	r.ReceiverReturnID(false)
	r.ReceiverReturnID(true)
	seen := map[TypeHandle]bool{}
	var visit func(h TypeHandle)
	visit = func(h TypeHandle) {
		if !h.Valid() || seen[h] {
			return
		}
		seen[h] = true
		r.TypeIDs(h)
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
	// Span order visitation (deterministic intern order):
	// spans are materialized once per node — recomputing
	// Span() inside the sort comparator dominated the
	// profile (650ms cum on PVZ).
	type spannedNode struct {
		node ast.Node
		span contract.Span
	}
	bySpan := func(a, b spannedNode) int {
		if c := cmp.Compare(a.span.Path, b.span.Path); c != 0 {
			return c
		}
		if c := cmp.Compare(a.span.StartByte, b.span.StartByte); c != 0 {
			return c
		}
		return cmp.Compare(a.span.EndByte, b.span.EndByte)
	}
	nodes := make([]spannedNode, 0, len(res.ByNode))
	for n := range res.ByNode {
		nodes = append(nodes, spannedNode{node: n, span: n.Span()})
	}
	slices.SortFunc(nodes, bySpan)
	for _, sn := range nodes {
		if rv := res.ByNode[sn.node]; rv.HasType {
			visit(rv.Type)
		}
	}
	sigNodes := make([]spannedNode, 0, len(res.Sigs))
	for n := range res.Sigs {
		sigNodes = append(sigNodes, spannedNode{node: n, span: n.Span()})
	}
	slices.SortFunc(sigNodes, bySpan)
	for _, sn := range sigNodes {
		sig := res.Sigs[sn.node]
		for _, p := range sig.Params {
			visit(p.Type)
		}
		if sig.HasResult {
			visit(sig.Result)
		}
	}
	fields := make([]spannedNode, 0, len(res.Fields))
	for fd := range res.Fields {
		fields = append(fields, spannedNode{node: fd, span: fd.Span()})
	}
	slices.SortFunc(fields, bySpan)
	for _, sn := range fields {
		fd := sn.node.(*ast.FieldDecl)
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
