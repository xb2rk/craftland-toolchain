package sema

type localVar struct {
	typ     TypeHandle
	hasType bool
}

type retCtx struct {
	result    TypeHandle
	hasResult bool
	async     bool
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

// defineOutLocal declares one winning call's `out var` argument.
// Inside a control header (deferOut > 0) the declaration queues
// in the OutputBuffer and stays invisible until endHeader —
// V1 commitOutputs timing (bind/control.go) — so a header operand
// can never read its own output. Outside headers it defines
// immediately, which is the same commit point for a statement
// call (after the call binds, before the next statement).
func (c *checker) defineOutLocal(name string, typ TypeHandle, hasType bool) {
	if c.deferOut > 0 && c.outputs != nil && c.outputs.Queue(name, typ) {
		return
	}
	c.defineLocal(name, typ, hasType)
}

// beginHeader opens a deferral window for out-var declarations
// produced while checking one control header.
func (c *checker) beginHeader() { c.deferOut++ }

// commitOutputs flushes queued out-var declarations into the
// current scope. V1 binds successive operands with bindAfter,
// which exposes earlier operands' outputs to later ones
// (bindOperator's right operand, bindControl's read sequence);
// the checker mirrors that by committing between operands —
// see the BinaryExpr case in checkExprInner and the header
// sequences in checkFor/checkSwitch. Queued declarations stay
// invisible to the operand that produced them, exactly like
// V1's private overlay.
func (c *checker) commitOutputs() {
	if c.outputs == nil {
		return
	}
	for _, decl := range c.outputs.Commit() {
		c.defineLocal(decl.Name, decl.Type, decl.Type.Valid())
	}
}

// endHeader closes the window; at the outermost header it
// commits every remaining queued output into the current
// scope (the body scope chain sees them, exactly like V1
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
