package sema

import (
	"fmt"

	"craftland/compiler/internal/contract"
)

type localVar struct {
	typ      TypeHandle
	hasType  bool
	declSpan contract.Span
}

type retCtx struct {
	result    TypeHandle
	hasResult bool
	async     bool
	// event marks an event-listener body: returning a
	// value there is Error_NoReturnValueInEvent, not the
	// async-context code.
	event bool
}

func (c *checker) lookupLocal(name string) (localVar, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if v, ok := c.scopes[i][name]; ok {
			return v, true
		}
	}
	return localVar{}, false
}

func (c *checker) localShadowed(name string) bool {
	_, ok := c.lookupLocal(name)
	return ok
}

func (c *checker) defineLocal(name string, typ TypeHandle, hasType bool) {
	if name == "" || len(c.scopes) == 0 {
		return
	}
	c.scopes[len(c.scopes)-1][name] = localVar{typ: typ, hasType: hasType}
}

// defineLocalChecked declares a local and rejects a second
// declaration of the same name in the SAME scope (stock
// Error_IdentifierRedefinition, probes 2026-12-30: duplicate
// locals/params/out-vars and body-top locals shadowing a
// parameter all reject, while a nested block may shadow an
// outer name freely). The later declaration still wins so
// checking can continue past the error.
func (c *checker) defineLocalChecked(name string, typ TypeHandle, hasType bool, span, declSpan contract.Span) {
	if name == "" || len(c.scopes) == 0 {
		return
	}
	cur := c.scopes[len(c.scopes)-1]
	if prev, dup := cur[name]; dup {
		// Stock message embeds both declaration sites in
		// bracket form (REA probe 2027-01-02, dup
		// local/param): "Identifier redefinition:" then
		// [<name> <type> <path>:l:c] for the previous and
		// current declarations; the trailing location
		// line repeats the current site.
		prevSpan := prev.declSpan
		if prevSpan.StartLine == 0 {
			prevSpan = span
		}
		c.diag(RuleSemaDuplicate, span,
			"Identifier redefinition:\n\t[%s %s %s] \n\t[%s %s %s]",
			name, c.typeName(prev.typ), shadowSpanText(prevSpan),
			name, c.typeName(typ), shadowSpanText(span))
	} else {
		c.warnLocalShadow(name, typ, span)
	}
	cur[name] = localVar{typ: typ, hasType: hasType, declSpan: declSpan}
}

// warnLocalShadow reports stock's shadow warning when a
// declaration in a nested scope reuses a name an outer
// local scope already declared (probes 2026-12-31: nested
// block shadowing an outer local or a parameter warns;
// shadowing a graph field does not — fields are not local
// scopes; same-scope collisions are the duplicate error
// above, not this warning). The message carries both
// declaration sites in stock's bracket form; the
// diagnostic span is the inner name, which the renderer
// appends as the trailing location line.
func (c *checker) warnLocalShadow(name string, typ TypeHandle, span contract.Span) {
	for i := len(c.scopes) - 2; i >= 0; i-- {
		outer, ok := c.scopes[i][name]
		if !ok {
			continue
		}
		outerSpan := outer.declSpan
		if outerSpan.StartLine == 0 {
			outerSpan = span
		}
		c.bag.Warningf(RuleSemaDuplicate, contract.PhaseSema, span,
			"The variable has a shadow, please confirm whether it meets expectations:\n\t[%s %s %s]\n\t[%s %s %s]",
			name, c.typeName(outer.typ), shadowSpanText(outerSpan),
			name, c.typeName(typ), shadowSpanText(span))
		return
	}
}

// shadowSpanText renders path:line:col0 for warning
// messages (the backend renderer relativizes the trailing
// location line; bracket sites keep the stored path).
func shadowSpanText(s contract.Span) string {
	return fmt.Sprintf("%s:%d:%d", s.Path, s.StartLine, s.StartCol-1)
}

// defineOutLocal declares one winning call's `out var` argument.
// Inside a control header (deferOut > 0) the declaration queues
// in the OutputBuffer and stays invisible until endHeader —
// commitOutputs timing (bind/control.go) — so a header operand
// can never read its own output. Outside headers it defines
// immediately, which is the same commit point for a statement
// call (after the call binds, before the next statement).
func (c *checker) defineOutLocal(name string, typ TypeHandle, hasType bool, span contract.Span) {
	if c.deferOut > 0 && c.outputs != nil {
		if c.outputs.Queue(name, typ, span) {
			return
		}
		if c.outputs.isPending(name) {
			// Second out-var for a name already queued in
			// this header (stock Error_IdentifierRedefinition,
			// probe 2026-12-30: same-call and cross-operand
			// duplicates in one header).
			c.diag(RuleSemaDuplicate, span, "duplicate out var %s in the same header", name)
			return
		}
		// Already committed by an earlier header/batch: fall
		// through to the checked define, which rejects only
		// a same-scope collision (sibling-scope reuse of an
		// out-var name stays legal).
	}
	c.defineLocalChecked(name, typ, hasType, span, span)
}

// beginHeader opens a deferral window for out-var declarations
// produced while checking one control header.
func (c *checker) beginHeader() { c.deferOut++ }

// commitOutputs flushes queued out-var declarations into the
// current scope. binds successive operands with bindAfter,
// which exposes earlier operands' outputs to later ones
// (bindOperator's right operand, bindControl's read sequence);
// the checker mirrors that by committing between operands —
// see the BinaryExpr case in checkExprBinding and the header
// sequences in checkFor/checkSwitch. Queued declarations stay
// invisible to the operand that produced them, exactly like
// the private overlay.
func (c *checker) commitOutputs() {
	if c.outputs == nil {
		return
	}
	for _, decl := range c.outputs.Commit() {
		// Checked define: a queued out-var colliding with a
		// local (or an earlier committed out-var) in the
		// scope it lands in rejects (stock probes 2026-12-30).
		c.defineLocalChecked(decl.Name, decl.Type, decl.Type.Valid(), decl.Span, decl.Span)
	}
}

// endHeader closes the window; at the outermost header it
// commits every remaining queued output into the current
// scope (the body scope chain sees them, exactly like
// declareTypedSlot running before bindBlock).
func (c *checker) endHeader() {
	c.deferOut--
	if c.deferOut > 0 {
		return
	}
	c.commitOutputs()
}

func (c *checker) pushScope() {
	c.scopes = append(c.scopes, map[string]localVar{})
}

func (c *checker) popScope() {
	c.scopes = c.scopes[:len(c.scopes)-1]
}
