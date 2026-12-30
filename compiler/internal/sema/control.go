package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
)

// Control typing ports V1 bind/control.go + body_ir.go
// (audit 15.3) as pure decision cores over resolved operands.
// The statement checker that will consume these (declaring
// loop variables in child scopes, binding bodies) is built by
// later increments; the decisions themselves — condition
// permissiveness, index-loop shape, range decomposition,
// jump gating, output commit timing — are pinned here.

// ConditionOK reports whether an operand may head an if/while
// condition. V1's binder imposes no type restriction (any
// successfully bound operand arms a branch); V3's
// bool/int/float restriction is a recorded divergence pending
// a stock probe, following the `!` precedent in operators.
func (r *Registry) ConditionOK(v CastValue) bool {
	return operandUsable(v)
}

// IndexPlan is the resolved shape of a for-index header.
type IndexPlan struct {
	VarType         TypeHandle
	StepLiteral     int64
	SynthesizedStep bool
}

// IndexPlanFor validates for-index operands (start, end[, step])
// and plans the loop variable: always int (V1 IndexControl adds
// the variable before reading args), every operand must satisfy
// LoopIndexType. With two operands both must be numeric
// literals (float bounds legal, probes 2026-12-30) and the
// step is synthesized (+1, or -1 when start > end) exactly
// as V1 derives it; with three, the step operand
// is used as written (its type is args[2]'s, checked here).
func (r *Registry) IndexPlanFor(args []CastValue) (IndexPlan, bool) {
	if len(args) != 2 && len(args) != 3 {
		return IndexPlan{}, false
	}
	for _, a := range args {
		if !LoopIndexType(a.Type) {
			return IndexPlan{}, false
		}
	}
	plan := IndexPlan{VarType: ScalarType(dialect.BuiltinInt)}
	if len(args) == 3 {
		return plan, true
	}
	// Two-operand bounds must be numeric literals; float
	// bounds are legal and the loop variable stays int
	// (stock probes 2026-12-30: float start/end accept,
	// body assignments of the index to both int and float
	// locals accept). Direction compares numerically.
	start, ok1 := literalNumber(args[0])
	end, ok2 := literalNumber(args[1])
	if !ok1 || !ok2 {
		return IndexPlan{}, false
	}
	step := int64(1)
	if start > end {
		step = -1
	}
	plan.StepLiteral = step
	plan.SynthesizedStep = true
	return plan, true
}

// literalNumber reads a frontend-parsed int or float literal
// as float64 for bound-direction comparison.
func literalNumber(v CastValue) (float64, bool) {
	if v.Form.Kind != FormLiteral {
		return 0, false
	}
	if f, ok := v.Form.Literal.Float64(); ok {
		return f, true
	}
	if n, ok := v.Form.Literal.Int64(); ok {
		return float64(n), true
	}
	return 0, false
}

// literalInt64 reads the frontend-parsed int64 value. Every
// spelling stock accepts as a for bound works (hex and
// underscore forms included, probes I4P4/I4P5); the historical
// base-10 re-parse rejected them.
func literalInt64(v CastValue) (int64, bool) {
	if v.Form.Kind != FormLiteral {
		return 0, false
	}
	return v.Form.Literal.Int64()
}

// RangeTypes decomposes a for-range operand (V1 RangeControl
// via SourceType.Collection): List<T> iterates with an int key
// and T values; Map<K,V> with K/V. Anything else is not a
// range collection. Delegates to Decompose (collections.go) so
// the decomposition lives in exactly one place.
func (r *Registry) RangeTypes(h TypeHandle) (key, elem TypeHandle, ok bool) {
	_, key, elem, ok = r.Decompose(h)
	return key, elem, ok
}

// JumpKind classifies loop jumps.
type JumpKind uint8

const (
	JumpBreak JumpKind = iota + 1
	JumpContinue
)

func (k JumpKind) String() string {
	switch k {
	case JumpBreak:
		return "break"
	case JumpContinue:
		return "continue"
	}
	return "unknown"
}

// LoopState tracks loop nesting for one function body. Switch
// does not enter a loop scope (break/continue affect loops
// only), so checkers Enter only for while/for bodies.
type LoopState struct {
	Depth int
}

// Enter marks entry into a loop body.
func (s *LoopState) Enter() { s.Depth++ }

// Exit marks leaving a loop body; unbalanced exits clamp at 0
// (checker bookkeeping bug tolerance, never negative depth).
func (s *LoopState) Exit() {
	if s.Depth > 0 {
		s.Depth--
	}
}

// JumpOK reports whether a break/continue is legal at the
// current depth (V1: LoopDepth != 0, else jump-outside-loop).
func (s *LoopState) JumpOK(kind JumpKind) bool {
	return s.Depth != 0
}

// OutputDecl is one `out var` declaration produced by a call.
type OutputDecl struct {
	Name string
	Type TypeHandle
	Span contract.Span
}

// OutputBuffer models V1 commitOutputs timing: out-var
// declarations produced by header operands (conditions, loop
// bounds) become visible only when the checker commits them.
// Commits happen between successive operands (V1 bindAfter:
// a right operand sees the left operand's outputs) and at
// header end before the body — never to the producing operand
// itself. Duplicate names (pending or declared) reject,
// mirroring V1 validCallOutputs.
type OutputBuffer struct {
	pending  []OutputDecl
	declared map[string]bool
}

// NewOutputBuffer returns an empty buffer.
func NewOutputBuffer() *OutputBuffer {
	return &OutputBuffer{declared: map[string]bool{}}
}

// Queue records a pending output declaration. It returns false
// when the name is already pending or declared.
func (b *OutputBuffer) Queue(name string, typ TypeHandle, span contract.Span) bool {
	if b.declared[name] {
		return false
	}
	for _, p := range b.pending {
		if p.Name == name {
			return false
		}
	}
	b.pending = append(b.pending, OutputDecl{Name: name, Type: typ, Span: span})
	return true
}

// isPending reports whether name is queued but uncommitted.
func (b *OutputBuffer) isPending(name string) bool {
	for _, p := range b.pending {
		if p.Name == name {
			return true
		}
	}
	return false
}

// isDeclared reports whether name has been committed.
func (b *OutputBuffer) isDeclared(name string) bool {
	return b.declared[name]
}

// Commit flushes pending declarations in queue order and
// returns them (name + type) for the checker to declare.
func (b *OutputBuffer) Commit() []OutputDecl {
	out := make([]OutputDecl, len(b.pending))
	copy(out, b.pending)
	for _, p := range b.pending {
		b.declared[p.Name] = true
	}
	b.pending = nil
	return out
}

// SwitchOperandsOK is the current validity core for OB56
// switch (GRAMMAR §7.10): subject and case operands must be
// resolved operands. Semantics beyond that — fallthrough,
// duplicate cases, default placement, dispatch typing — are
// explicitly unpinned in GRAMMAR and absent from both archived
// binders (V1: unsupported-statement); they must not be
// guessed here. Invented neither permissive nor strict rules
// beyond operand resolution.
func SwitchOperandsOK(subject CastValue, cases []CastValue) bool {
	if !operandUsable(subject) {
		return false
	}
	for _, c := range cases {
		if !operandUsable(c) {
			return false
		}
	}
	return true
}
