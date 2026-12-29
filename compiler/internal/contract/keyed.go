package contract

// KeyedRow couples a dispatch key with an ordered-decision
// row: the row's Try still decides, but the owning stage
// looks the row up by key (its decl/IR kind) instead of
// running the whole table in order. Use for disjoint kinds
// where order is provenance, not priority (Phase 8R Inc9).
type KeyedRow[K comparable, C any, T any] struct {
	Key K
	Row Row[C, T]
}

// KeyedTable indexes KeyedRows by key (Phase 8R Inc9).
// Construction panics on a duplicate key: two handlers for one
// kind is a programmer error that must surface at init, like
// the dialect opcode table.
type KeyedTable[K comparable, C any, T any] struct {
	rows  map[K]KeyedRow[K, C, T]
	order []K
}

// NewKeyedTable builds a table from rows in declaration order.
func NewKeyedTable[K comparable, C any, T any](rows []KeyedRow[K, C, T]) KeyedTable[K, C, T] {
	t := KeyedTable[K, C, T]{rows: make(map[K]KeyedRow[K, C, T], len(rows))}
	for _, r := range rows {
		if _, dup := t.rows[r.Key]; dup {
			panic("contract: duplicate keyed row")
		}
		t.rows[r.Key] = r
		t.order = append(t.order, r.Key)
	}
	return t
}

// Lookup returns the row registered for k.
func (t KeyedTable[K, C, T]) Lookup(k K) (KeyedRow[K, C, T], bool) {
	r, ok := t.rows[k]
	return r, ok
}

// Keys lists the registered keys in declaration order — the
// exhaustiveness surface stage tests and archguard compare
// against the kind enumerations.
func (t KeyedTable[K, C, T]) Keys() []K {
	out := make([]K, len(t.order))
	copy(out, t.order)
	return out
}

// Run looks up the row for k and runs it: the table-level
// form of RunOrdered for a single key.
func (t KeyedTable[K, C, T]) Run(k K, ctx C) (T, Rule, bool) {
	r, ok := t.rows[k]
	if !ok {
		var zero T
		return zero, Rule{}, false
	}
	v, decided := r.Row.Try(ctx)
	return v, r.Row.Rule, decided
}
