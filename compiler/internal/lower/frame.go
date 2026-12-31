package lower

// frame allocates local slots for one function activation.
// Slot numbering recycles on scope pop (V1 bindBlockFrom: the
// saved next-slot is restored, sibling blocks reuse indices),
// matching the stock numbering emit expects. Params occupy the
// root scope starting at slot 0; bodies push a child scope.
//
// An anonymous function gets a child frame whose numbering
// starts at the enclosing frame's next slot (V1 bindAnonymous
// passes c.NextSlot as firstSlot; V3 startSlot mirrors it) and
// whose lookup falls through to the enclosing frame, so
// captured variables keep their enclosing slot numbers while
// the anon frame's own declarations never disturb the
// enclosing numbering.
type frame struct {
	scopes  []map[string]int
	next    int
	saved   []int
	parent  *frame
	pending int
}

func newFrame() *frame { return &frame{scopes: []map[string]int{{}}} }

func newChildFrame(parent *frame, start int) *frame {
	return &frame{scopes: []map[string]int{{}}, next: start, parent: parent}
}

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

// pending counts var-decls whose initializer is currently
// lowering in this frame chain segment: their locals are
// allocated AFTER the initializer (init-first slot order,
// matching stock out-var numbering), but anon child frames
// created inside such an initializer start after the
// pending locals (stock wire: anon param base = host
// next-slot at declaration completion, probes 2026-12-30).
func (f *frame) pendingTotal() int {
	n := 0
	for cur := f; cur != nil; cur = cur.parent {
		n += cur.pending
	}
	return n
}

func (f *frame) lookup(name string) (int, bool) {
	for cur := f; cur != nil; cur = cur.parent {
		for i := len(cur.scopes) - 1; i >= 0; i-- {
			if s, ok := cur.scopes[i][name]; ok {
				return s, true
			}
		}
	}
	return 0, false
}
