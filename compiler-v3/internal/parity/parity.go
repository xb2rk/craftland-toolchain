package parity

import (
	"fmt"
	"sort"
	"strings"

	"craftland/compiler-v3/internal/wire"
)

// Canonical returns the canonical string form of m under schema:
// repeated message fields sorted, ID-space values relabeled by
// first occurrence (alpha-renaming).
func Canonical(m *wire.Msg, schema string) string {
	if m == nil {
		return "<nil>"
	}
	r := newRenamer()
	r.assign(m, schema)
	return render(m, schema, r, true)
}

// Equal reports whether a and b are canonically equal under schema.
func Equal(a, b *wire.Msg, schema string) bool {
	return Canonical(a, schema) == Canonical(b, schema)
}

// Diff returns "" when a and b are canonically equal, else a short
// description of the first canonical mismatch.
func Diff(a, b *wire.Msg, schema string) string {
	ca, cb := Canonical(a, schema), Canonical(b, schema)
	if ca == cb {
		return ""
	}
	return firstDiff(ca, cb)
}

// CompareBlobs unwraps and decodes both blobs under schema and
// reports canonical equality plus a diff snippet when unequal.
func CompareBlobs(a, b []byte, schema string) (bool, string) {
	ma := wire.DecodeMsg(wire.UnwrapBlob(a), schema)
	mb := wire.DecodeMsg(wire.UnwrapBlob(b), schema)
	if Equal(ma, mb, schema) {
		return true, ""
	}
	return false, Diff(ma, mb, schema)
}

func firstDiff(a, b string) string {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	lo := i - 40
	if lo < 0 {
		lo = 0
	}
	hiA, hiB := i+40, i+40
	if hiA > len(a) {
		hiA = len(a)
	}
	if hiB > len(b) {
		hiB = len(b)
	}
	return fmt.Sprintf("canonical mismatch at %d:\n  A: ...%s...\n  B: ...%s...", i, a[lo:hiA], b[lo:hiB])
}

type renamer struct {
	labels map[string]map[uint64]int
	next   map[string]int
}

func newRenamer() *renamer {
	return &renamer{labels: map[string]map[uint64]int{}, next: map[string]int{}}
}

func (r *renamer) label(space string, v uint64) int {
	m := r.labels[space]
	if m == nil {
		m = map[uint64]int{}
		r.labels[space] = m
	}
	if id, ok := m[v]; ok {
		return id
	}
	id := r.next[space]
	m[v] = id
	r.next[space]++
	return id
}

func idSpace(schema string, field int) (string, bool) {
	spaces, ok := wire.IDFieldSpaces[schema]
	if !ok {
		return "", false
	}
	s, ok := spaces[field]
	return s, ok
}

// assign walks m in deterministic order (fields ascending, message
// lists ordered by shape) and labels every ID-space value by first
// occurrence. Sorting by shape first makes the labeling independent
// of list permutation on both sides.
func (r *renamer) assign(m *wire.Msg, schema string) {
	if m == nil {
		return
	}
	sch := wire.Schemas[schema]
	for _, num := range sortedFieldNums(m) {
		spec, known := sch[num]
		vals := m.V[num]
		if !known {
			continue
		}
		space, hasSpace := idSpace(schema, num)
		switch spec.Kind {
		case wire.KVar:
			if hasSpace {
				for _, v := range vals {
					if u, ok := asUint64(v); ok {
						r.label(space, u)
					}
				}
			}
		case wire.KPacked:
			if hasSpace {
				for _, u := range packedValues(vals) {
					r.label(space, u)
				}
			}
		case wire.KMsg:
			subs := msgElements(vals, spec.Sub)
			order := sortedByShape(subs, spec.Sub)
			for _, el := range order {
				r.assign(el, spec.Sub)
			}
		}
	}
}

func sortedByShape(subs []*wire.Msg, schema string) []*wire.Msg {
	type keyed struct {
		shape string
		msg   *wire.Msg
	}
	k := make([]keyed, len(subs))
	for i, s := range subs {
		k[i] = keyed{shape: render(s, schema, nil, false), msg: s}
	}
	sort.SliceStable(k, func(i, j int) bool { return k[i].shape < k[j].shape })
	out := make([]*wire.Msg, len(k))
	for i := range k {
		out[i] = k[i].msg
	}
	return out
}

// render produces the canonical string. When labelled is false, no
// renamer is consulted and ID-space values render as a placeholder
// (shape form, used only for ordering).
func render(m *wire.Msg, schema string, r *renamer, labelled bool) string {
	if m == nil {
		return "<nil>"
	}
	sch := wire.Schemas[schema]
	var sb strings.Builder
	sb.WriteString(schema)
	sb.WriteByte('{')
	for _, num := range sortedFieldNums(m) {
		spec, known := sch[num]
		vals := m.V[num]
		sb.WriteString(fmt.Sprintf("%d:", num))
		if known {
			sb.WriteString(spec.Name)
		}
		sb.WriteByte('=')
		if !known {
			sb.WriteString(rawValues(vals))
			sb.WriteByte(';')
			continue
		}
		space, hasSpace := idSpace(schema, num)
		switch spec.Kind {
		case wire.KStr:
			for _, v := range vals {
				sb.WriteString(fmt.Sprintf("%q,", v))
			}
		case wire.KVar:
			for _, v := range vals {
				if u, ok := asUint64(v); ok {
					if hasSpace {
						if labelled {
							sb.WriteString(fmt.Sprintf("%s#%d,", space, r.label(space, u)))
						} else {
							sb.WriteString(space + "#*,")
						}
					} else {
						sb.WriteString(fmt.Sprintf("%d,", u))
					}
				} else {
					sb.WriteString(fmt.Sprintf("%#v,", v))
				}
			}
		case wire.KPacked:
			sb.WriteByte('[')
			for _, u := range packedValues(vals) {
				if hasSpace {
					if labelled {
						sb.WriteString(fmt.Sprintf("%s#%d,", space, r.label(space, u)))
					} else {
						sb.WriteString(space + "#*,")
					}
				} else {
					sb.WriteString(fmt.Sprintf("%d,", u))
				}
			}
			sb.WriteByte(']')
		case wire.KFixed, wire.KOpaque:
			for _, v := range vals {
				sb.WriteString(rawValue(v))
				sb.WriteByte(',')
			}
		case wire.KMsg:
			subs := msgElements(vals, spec.Sub)
			parts := make([]string, len(subs))
			for i, s := range subs {
				parts[i] = render(s, spec.Sub, r, labelled)
			}
			sort.Strings(parts)
			sb.WriteByte('[')
			for _, p := range parts {
				sb.WriteString(p)
			}
			sb.WriteByte(']')
		}
		sb.WriteByte(';')
	}
	// Unknown fields preserved verbatim, sorted deterministically.
	if len(m.U) > 0 {
		us := append([]wire.RawField(nil), m.U...)
		sort.Slice(us, func(i, j int) bool {
			if us[i].Num != us[j].Num {
				return us[i].Num < us[j].Num
			}
			if us[i].Wire != us[j].Wire {
				return us[i].Wire < us[j].Wire
			}
			if us[i].Var != us[j].Var {
				return us[i].Var < us[j].Var
			}
			return string(us[i].Data) < string(us[j].Data)
		})
		sb.WriteString("U:")
		for _, f := range us {
			sb.WriteString(fmt.Sprintf("%d/%d/%d/%x;", f.Num, f.Wire, f.Var, f.Data))
		}
	}
	sb.WriteByte('}')
	return sb.String()
}

func sortedFieldNums(m *wire.Msg) []int {
	nums := make([]int, 0, len(m.V))
	for n := range m.V {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	return nums
}

func asUint64(v any) (uint64, bool) {
	switch t := v.(type) {
	case uint64:
		return t, true
	case int64:
		return uint64(t), true
	case int:
		return uint64(t), true
	}
	return 0, false
}

// packedValues flattens KPacked occurrences: each occurrence is a
// []uint64 (decoded) or a bare uint64 (hand-built messages).
func packedValues(vals []any) []uint64 {
	var out []uint64
	for _, v := range vals {
		switch t := v.(type) {
		case []uint64:
			out = append(out, t...)
		case uint64:
			out = append(out, t)
		case int64:
			out = append(out, uint64(t))
		}
	}
	return out
}

// msgElements extracts sub-messages, decoding byte payloads when the
// sub-schema exists.
func msgElements(vals []any, sub string) []*wire.Msg {
	var out []*wire.Msg
	for _, v := range vals {
		switch t := v.(type) {
		case *wire.Msg:
			out = append(out, t)
		case []byte:
			if _, ok := wire.Schemas[sub]; ok {
				out = append(out, wire.DecodeMsg(t, sub))
			} else {
				out = append(out, &wire.Msg{V: map[int][]any{0: {append([]byte(nil), t...)}}})
			}
		case nil:
			out = append(out, nil)
		default:
			out = append(out, &wire.Msg{V: map[int][]any{0: {t}}})
		}
	}
	return out
}

func rawValues(vals []any) string {
	var sb strings.Builder
	for _, v := range vals {
		sb.WriteString(rawValue(v))
		sb.WriteByte(',')
	}
	return sb.String()
}

func rawValue(v any) string {
	switch t := v.(type) {
	case string:
		return fmt.Sprintf("%q", t)
	case []byte:
		return fmt.Sprintf("x%x", t)
	case *wire.Msg:
		return fmt.Sprintf("msg%#v", t.V)
	default:
		return fmt.Sprintf("%#v", v)
	}
}
