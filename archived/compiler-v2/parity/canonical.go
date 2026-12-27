package parity

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/dialect"
	"craftland/compiler-v2/wire"
)

// relabeler assigns symbolic names to raw IDs per space by first
// occurrence in canonical traversal order. Both sides of a comparison
// run the identical procedure over identical sorted structure, so
// equal topologies produce equal label sequences.
type relabeler struct {
	lookup *dialect.Lookup
	next   map[dialect.IDSpace]int
	ids    map[dialect.IDSpace]map[uint64]string
	// placeholder renders IDs without recording them; used to sort
	// unordered occurrences structurally before real label assignment
	// (raw first-occurrence order would leak side-specific ordering
	// into the labels).
	placeholder bool
}

func newRelabeler(lookup *dialect.Lookup) *relabeler {
	return &relabeler{
		lookup: lookup,
		next:   map[dialect.IDSpace]int{},
		ids:    map[dialect.IDSpace]map[uint64]string{},
	}
}

// pinnedCarrierLabel renders a descriptor-pinned carrier ID by its
// pinned identity. Pinned carriers are generation constants, not
// allocated symbols: both sides must agree on them by name, and an
// alias declaration reusing the ID candidate-side must not rename it.
func (r *relabeler) pinnedCarrierLabel(space dialect.IDSpace, v uint64) (string, bool) {
	if space != dialect.IDSpaceType || r.lookup == nil {
		return "", false
	}
	if cs, ok := r.lookup.CarrierByID(contract.CarrierID(v)); ok {
		return "type@" + cs.Name, true
	}
	return "", false
}

func (r *relabeler) id(space dialect.IDSpace, v uint64) string {
	if r.placeholder {
		return string(space) + "#?"
	}
	if label, pinned := r.pinnedCarrierLabel(space, v); pinned {
		return label
	}
	m := r.ids[space]
	if m == nil {
		m = map[uint64]string{}
		r.ids[space] = m
	}
	if s, ok := m[v]; ok {
		return s
	}
	r.next[space]++
	s := fmt.Sprintf("%s#%d", space, r.next[space])
	m[v] = s
	return s
}

// nameHint pre-registers a human identity for a raw ID discovered in
// a declaration message that carries both the numeric ID and a Name
// field (UgcType, CustomEvent, CustomAPI). Name-based labels are
// order-independent, unlike alpha labels: a packed ID list permuted
// candidate-side then renders with the labels permuted too, so the
// difference stays visible. First registration wins; placeholder
// canonicalizers never register.
func (r *relabeler) nameHint(space dialect.IDSpace, raw uint64, label string) {
	if r.placeholder {
		return
	}
	if _, pinned := r.pinnedCarrierLabel(space, raw); pinned {
		return
	}
	m := r.ids[space]
	if m == nil {
		m = map[uint64]string{}
		r.ids[space] = m
	}
	if _, ok := m[raw]; !ok {
		m[raw] = label
	}
}

type canonicalizer struct {
	lookup *dialect.Lookup
	rel    *relabeler
}

// CanonicalMessage renders one inner (already unwrapped) wire message
// in canonical form under the given schema, with a fresh relabeler.
// Bundle comparison shares one relabeler across files; see
// CompareBundles.
func CanonicalMessage(data []byte, schema string, lookup *dialect.Lookup) (string, error) {
	c := &canonicalizer{lookup: lookup, rel: newRelabeler(lookup)}
	return c.message(data, schema, 0)
}

const maxCanonicalDepth = 64

func (c *canonicalizer) message(data []byte, schema string, depth int) (string, error) {
	if depth > maxCanonicalDepth {
		return "", fmt.Errorf("parity: nesting exceeds %d at %s", maxCanonicalDepth, schema)
	}
	if _, ok := c.lookup.SchemaByName(schema); !ok {
		return "", fmt.Errorf("parity: unknown schema %q", schema)
	}
	fields, err := wire.Decode(data)
	if err != nil {
		return "", fmt.Errorf("parity: decode %s: %w", schema, err)
	}
	grouped := map[uint32][]wire.RawField{}
	var nos []uint32
	for _, f := range fields {
		no := uint32(f.No)
		if _, seen := grouped[no]; !seen {
			nos = append(nos, no)
		}
		grouped[no] = append(grouped[no], f)
	}
	sort.Slice(nos, func(i, j int) bool { return nos[i] < nos[j] })
	c.registerNameHint(schema, grouped)

	var parts []string
	for _, no := range nos {
		// Graph identity is validated through ScriptManifest.json
		// alignment, not by the ID string inside the graph (V1
		// canonical.go:65-68 parity of reasoning).
		if schema == "Graph" && no == 1 {
			continue
		}
		occs := grouped[no]
		unordered := c.lookup.UnorderedField(schema, no) || (schema == "Graph" && no == 2 && distinctEventRules(occs))
		rendered, err := c.renderOccurrences(occs, schema, no, depth, unordered)
		if err != nil {
			return "", err
		}
		parts = append(parts, strconv.Itoa(int(no))+"=["+strings.Join(rendered, ",")+"]")
	}
	return schema + "{" + strings.Join(parts, ";") + "}", nil
}

// renderOccurrences renders repeated field values. For unordered
// fields it first renders every occurrence with placeholder IDs,
// sorts by that structural key, then re-renders in sorted order with
// the real relabeler so label assignment follows sorted order on
// both sides. Placeholder ties (occurrences identical except raw IDs)
// keep wire order; see package doc limitation.
func (c *canonicalizer) renderOccurrences(occs []wire.RawField, schema string, no uint32, depth int, unordered bool) ([]string, error) {
	if !unordered {
		rendered := make([]string, 0, len(occs))
		for _, f := range occs {
			r, err := c.occurrence(f, schema, no, depth)
			if err != nil {
				return nil, err
			}
			rendered = append(rendered, r)
		}
		return rendered, nil
	}
	phRel := newRelabeler(c.lookup)
	phRel.placeholder = true
	ph := &canonicalizer{lookup: c.lookup, rel: phRel}
	keys := make([]string, len(occs))
	for i, f := range occs {
		r, err := ph.occurrence(f, schema, no, depth)
		if err != nil {
			return nil, err
		}
		keys[i] = r
	}
	order := make([]int, len(occs))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return keys[order[a]] < keys[order[b]] })
	rendered := make([]string, 0, len(occs))
	for _, idx := range order {
		r, err := c.occurrence(occs[idx], schema, no, depth)
		if err != nil {
			return nil, err
		}
		rendered = append(rendered, r)
	}
	return rendered, nil
}

// registerNameHint extracts (ID, Name) pairs from declaration
// messages so later occurrences of the same raw ID render by name.
func (c *canonicalizer) registerNameHint(schema string, grouped map[uint32][]wire.RawField) {
	var idNo, nameNo uint32
	switch schema {
	case "UgcType":
		idNo, nameNo = 4, 5
	case "CustomEvent":
		idNo, nameNo = 1, 2
	case "CustomAPI":
		idNo, nameNo = 2, 3
	default:
		return
	}
	space, ok := c.lookup.IDSpaceOf(schema, idNo)
	if !ok {
		return
	}
	var raw uint64
	var name string
	for _, f := range grouped[idNo] {
		if f.Wire == wire.WireVarint {
			raw = f.Var
		}
	}
	for _, f := range grouped[nameNo] {
		if f.Wire == wire.WireLen {
			name = string(f.Bytes)
		}
	}
	if raw != 0 && name != "" {
		c.rel.nameHint(space, raw, string(space)+":"+name)
	}
}

func (c *canonicalizer) occurrence(f wire.RawField, schema string, no uint32, depth int) (string, error) {
	spec, known := c.lookup.WireField(schema, no)
	if !known {
		return opaqueField(f), nil
	}
	space, hasSpace := c.lookup.IDSpaceOf(schema, no)
	switch spec.Kind {
	case "varint":
		if f.Wire != wire.WireVarint {
			return opaqueField(f), nil
		}
		if hasSpace {
			return c.rel.id(space, f.Var), nil
		}
		return "v" + strconv.FormatUint(f.Var, 10), nil
	case "packed":
		if f.Wire != wire.WireLen {
			return opaqueField(f), nil
		}
		vals, err := decodePacked(f.Bytes)
		if err != nil {
			return "", fmt.Errorf("parity: packed %s.%d: %w", schema, no, err)
		}
		parts := make([]string, len(vals))
		for i, v := range vals {
			if hasSpace {
				parts[i] = c.rel.id(space, v)
			} else {
				parts[i] = strconv.FormatUint(v, 10)
			}
		}
		return "p(" + strings.Join(parts, ",") + ")", nil
	case "fixed32":
		if f.Wire != wire.WireFixed32 {
			return opaqueField(f), nil
		}
		return "f" + hex.EncodeToString(f.Bytes), nil
	case "string":
		if f.Wire != wire.WireLen {
			return opaqueField(f), nil
		}
		s := string(f.Bytes)
		// Assembly.OriginalScriptPath is an absolute staged path on
		// the stock side and a display path on the candidate side;
		// span strings (VarDef/FuncCaller IDs) likewise embed the
		// -i directory stock was invoked with. Both compare by
		// normalized logical path.
		if schema == "Assembly" && no == 5 {
			s = normPath(s)
		} else {
			s = normGraphID(normSpan(s))
		}
		return "s" + strconv.Quote(s), nil
	case "message":
		if f.Wire != wire.WireLen {
			return opaqueField(f), nil
		}
		if spec.Sub == "" {
			return "b" + hex.EncodeToString(f.Bytes), nil
		}
		return c.message(f.Bytes, spec.Sub, depth+1)
	default:
		return opaqueField(f), nil
	}
}

func opaqueField(f wire.RawField) string {
	switch f.Wire {
	case wire.WireVarint:
		return "?v" + strconv.FormatUint(f.Var, 10)
	case wire.WireLen:
		return "?b" + hex.EncodeToString(f.Bytes)
	case wire.WireFixed32:
		return "?f" + hex.EncodeToString(f.Bytes)
	case wire.WireFixed64:
		return "?x" + hex.EncodeToString(f.Bytes)
	default:
		return "?w" + strconv.Itoa(int(f.Wire))
	}
}

func decodePacked(b []byte) ([]uint64, error) {
	var out []uint64
	for len(b) > 0 {
		v, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, fmt.Errorf("bad packed varint")
		}
		out = append(out, v)
		b = b[n:]
	}
	return out, nil
}

// distinctEventRules mirrors V1 canonical.go: Graph.Rules is sorted
// when every rule carries a distinct nonzero event type.
func distinctEventRules(occs []wire.RawField) bool {
	seen := map[uint64]bool{}
	for _, f := range occs {
		if f.Wire != wire.WireLen {
			return false
		}
		fields, err := wire.Decode(f.Bytes)
		if err != nil {
			return false
		}
		var event uint64
		found := false
		for _, sf := range fields {
			if sf.No == 1 && sf.Wire == wire.WireVarint {
				event, found = sf.Var, true
			}
		}
		if !found || event == 0 || seen[event] {
			return false
		}
		seen[event] = true
	}
	return true
}

// normSpan reduces a source-span string ("<dir>/Assets/<file>.fcg:
// line:col" on the stock side, "./Assets/..." candidate-side) to its
// logical "./Assets/..." form. Non-span strings are returned intact.
// normGraphID reduces a stock GraphID string (base64 of
// prefixBytes || path, optionally behind a ": " param prefix) to
// "gid:<logical path>". Stock embeds the absolute -i directory;
// the candidate embeds the display path. Strings that are not
// clean base64 around an /Assets/ path pass through unchanged.
func normGraphID(s string) string {
	prefix, rest := "", s
	if strings.HasPrefix(rest, ": ") {
		prefix, rest = ": ", rest[2:]
	}
	decoded, err := base64.StdEncoding.DecodeString(rest)
	if err != nil || base64.StdEncoding.EncodeToString(decoded) != rest {
		return s
	}
	decoded = bytes.ReplaceAll(decoded, []byte("\\"), []byte("/"))
	i := bytes.Index(decoded, []byte("/Assets/"))
	if i < 0 {
		return s
	}
	return prefix + "gid:./Assets/" + string(decoded[i+len("/Assets/"):])
}

func normSpan(s string) string {
	if strings.HasPrefix(s, "Assets/") {
		if isSpanRest(s[len("Assets/"):]) {
			return "./" + s
		}
		return s
	}
	i := strings.LastIndex(s, "/Assets/")
	if i < 0 {
		return s
	}
	rest := s[i+len("/Assets/"):]
	if isSpanRest(rest) {
		return "./Assets/" + rest
	}
	return s
}

func isSpanRest(rest string) bool {
	return strings.Contains(rest, ".fcg:") || strings.Contains(rest, ".fcc:")
}

// normPath reduces a manifest/display path to its logical
// "./Assets/<rest>" form (same reduction the corpus harness applies).
func normPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/Assets/"); i >= 0 {
		return "./Assets/" + p[i+len("/Assets/"):]
	}
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
