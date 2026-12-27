package ir

// OutDeclarations returns the call's positional out-var arguments in order.
func (c *CallValue) OutDeclarations() []OutArg {
	if c == nil {
		return nil
	}
	out := make([]OutArg, len(c.Outs))
	copy(out, c.Outs)
	return out
}

// VisibleSlot resolves a name through the recorded block scopes, innermost
// (last) scope first, then enclosing scopes.
func (f *Func) VisibleSlot(name string) (SlotID, bool) {
	if f == nil {
		return 0, false
	}
	for i := len(f.Scopes) - 1; i >= 0; i-- {
		for _, local := range f.Scopes[i].Locals {
			if local.Name == name {
				return local.Slot, true
			}
		}
	}
	return 0, false
}
