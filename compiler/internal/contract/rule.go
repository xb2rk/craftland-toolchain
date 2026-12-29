package contract

// Rule is the provenance metadata of one ordered decision row.
// ID is the stable machine name (fixtures and, where the domain
// surfaces it, diagnostics carry it verbatim); Why is a short
// statement of what the row decides; Source is the anchor the
// row was derived from (a V1 function, a GRAMMAR section, a
// probe). Why/Source are data, not prose: long rationale about
// row ordering belongs in comments at the table, while these
// fields exist so tests can ratchet that every row carries a
// justification (unique ID, non-empty Why and Source).
type Rule struct {
	ID     string
	Why    string
	Source string
}

// Row is one ordered entry of a domain decision table. Ctx is
// the per-question input every row of the table inspects; Try
// reports whether the row decides the question and, if so, the
// row's result. Tables stay package-level data in the owning
// package; this type only fixes the shape they share.
type Row[C, T any] struct {
	Rule Rule
	Try  func(ctx C) (T, bool)
}

// RunOrdered evaluates rows in table order and returns the
// result of the first row whose Try reports a decision,
// together with that row's Rule. Order is semantics: reordering
// rows changes which rule answers, so tables must not be sorted
// or deduplicated. RunOrdered does not diagnose; callers keep
// their own fallthrough (a rejected cast, an unresolved member)
// exactly as before.
func RunOrdered[C, T any](ctx C, rows []Row[C, T]) (T, Rule, bool) {
	for _, r := range rows {
		if v, decided := r.Try(ctx); decided {
			return v, r.Rule, true
		}
	}
	var zero T
	return zero, Rule{}, false
}

// Filter returns the rows kept by keep, in original order. It
// exists for data tables (rows of facts filtered per question,
// e.g. attempts by purpose); decision rows with effectful Try
// functions use RunOrdered, which stops at the first decision.
func Filter[E any](rows []E, keep func(E) bool) []E {
	out := make([]E, 0, len(rows))
	for _, r := range rows {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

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
