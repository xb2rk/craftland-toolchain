package sema

import (
	"craftland/compiler/internal/alloc"
)

// SpaceForKind exposes the symbol-phase allocation space for a
// declaration kind so lower can look up numeric IDs without
// duplicating the kind→space table.
func SpaceForKind(k Kind) (alloc.Space, bool) {
	return namedSpace(k)
}

// InternDerivedTypes pre-interns every structural type shape
// reachable from a CheckResult into the attached allocator,
// in the checker's encounter order (CheckResult.TypeOrder).
// Session calls it after AllocateNamedSymbols and before
// FreezeTypes: afterwards the TypeIDs projections
// (declared/storage/return) for these shapes hit, and any
// shape the walker produced but this pass missed surfaces as
// an alloc.MissingTypes failure at lower instead of a silent
// 0. The visit resolves the full TypeIDs set, not just
// DerivedTypeID: entity<T> return keys are interned only by
// the return projection, so a declared-only walk missed them
// and lower fell back to storage silently (A-UIW root cause,
// D2). Scalar and named handles intern nothing
// (pins/allocated IDs already exist); recursion covers
// nested shapes (func params, collection elements).
func (r *Registry) InternDerivedTypes(res *CheckResult) {
	if res == nil || r.alloc == nil {
		return
	}
	// Receiver singleton return IDs pre-intern here, in the
	// symbol phase, so lower's post-freeze lookups hit (the
	// bare-entity handles themselves never intern). No editor
	// snapshot: ReceiverReturnID is a no-op.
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
		for _, child := range r.FactsOf(h).Children {
			visit(child)
		}
	}
	for _, h := range res.TypeOrder {
		visit(h)
	}
}
