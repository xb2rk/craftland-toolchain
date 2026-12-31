package sema

// Binding is the internal result of one name/member
// resolution: the ref lower copies into IR, the resolved
// type, the operand value classification (the CastValue
// other checker decisions consume, produced here instead of
// reconstructed from the ByNode side-map), and — at call
// position — the candidate set. Fail classifies why
// resolution did not bind; diagnostics are emitted by the
// resolver steps themselves, so Fail exists for control
// flow at call sites (notably builtin ambiguity, which
// stock reports before argument checks).

type bindingFail uint8

const (
	bindOK bindingFail = iota
	bindUnresolved
	bindAmbiguous
	bindNonstatic
	bindNoMember
	// bindInvalidFuncExp: callee expression resolved to a
	// valid non-function type (stock
	// Error_CallFuncByInvalidFuncExp).
	bindInvalidFuncExp
)

type binding struct {
	Ref          Ref
	HasRef       bool
	Type         TypeHandle
	Value        CastValue
	Cands        []Candidate
	Fail         bindingFail
	BuiltinAmbig bool // builtin mirror ambiguity (call position)
	// idxObj/idxKey capture the index operands of an index
	// node binding, so assignment-target classification
	// consumes them without re-checking subexpressions.
	idxObj CastValue
	idxKey CastValue
}

// valBinding wraps a produced operand value as a binding
// with no ref (non-name node kinds).
func valBinding(cv CastValue) binding {
	return binding{Type: cv.Type, Value: cv}
}

// resolved renders the binding as the output record for
// lower. Recording stays the caller's job: resolver steps
// decide which nodes (head, member) get which record.
func (b binding) resolved() Resolved {
	return Resolved{Ref: b.Ref, HasRef: b.HasRef, Type: b.Type, HasType: b.Type.Valid()}
}

// valueBinding builds a value-position binding whose
// operand classification is the plain runtime form.
func valueBinding(ref Ref, hasRef bool, t TypeHandle) binding {
	return binding{Ref: ref, HasRef: hasRef, Type: t, Value: RuntimeValue(t)}
}
