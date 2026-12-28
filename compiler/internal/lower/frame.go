package lower

// frame allocates local slots for one function activation.
// Slot numbering recycles on scope pop (V1 bindBlockFrom: the
// saved next-slot is restored, sibling blocks reuse indices),
// matching the stock numbering emit expects. Params occupy the
// root scope starting at slot 0; bodies push a child scope.
type frame struct {
	scopes []map[string]int
	next   int
	saved  []int
}

func newFrame() *frame { return &frame{scopes: []map[string]int{{}}} }

func (f *frame) push() {
	f.saved = append(f.saved, f.next)
	f.scopes = append(f.scopes, map[string]int{})
}

func (f *frame) pop() {
	f.next = f.saved[len(f.saved)-1]
	f.saved = f.saved[:len(f.saved)-1]
	f.scopes = f.scopes[:len(f.scopes)-1]
}

// declare allocates a slot in the innermost scope (shadowing
// allowed) and returns it.
func (f *frame) declare(name string) int {
	slot := f.next
	f.next++
	f.scopes[len(f.scopes)-1][name] = slot
	return slot
}

func (f *frame) lookup(name string) (int, bool) {
	for i := len(f.scopes) - 1; i >= 0; i-- {
		if s, ok := f.scopes[i][name]; ok {
			return s, true
		}
	}
	return 0, false
}
