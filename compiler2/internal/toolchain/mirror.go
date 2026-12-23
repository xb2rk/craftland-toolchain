package toolchain

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// shaHexBytes and shaHexString are the digest primitives for this
// package. Toolchain hashes (compiler/libraries/mirror/meta) are
// defined over these plus the canonical encodings documented at
// each site; changing an encoding requires a version-tag bump in
// the corresponding digest, never a silent change.
func shaHexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func shaHexString(s string) string { return shaHexBytes([]byte(s)) }

// flexInt64 accepts a JSON number or a decimal string. Stock mirrors
// are not consistent here (EditorGen UIDSeed is a string in real
// projects, numbers elsewhere), so identity fields decode flexibly
// and fail closed on anything else.
type flexInt64 int64

func (f *flexInt64) UnmarshalJSON(raw []byte) error {
	v, err := parseFlexInt(raw)
	if err != nil {
		return err
	}
	*f = flexInt64(v)
	return nil
}

func parseFlexInt(raw []byte) (int64, error) {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return 0, err
		}
		s = strings.TrimSpace(str)
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i, nil
	}
	// Tolerate integral floats (e.g. 1e2) only when exact.
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, fmt.Errorf("toolchain: invalid integer %q", s)
	}
	if f != float64(int64(f)) {
		return 0, fmt.Errorf("toolchain: non-integral number %q", s)
	}
	return int64(f), nil
}

// flexUint is flexInt64 constrained to non-negative values.
type flexUint uint64

func (f *flexUint) UnmarshalJSON(raw []byte) error {
	v, err := parseFlexInt(raw)
	if err != nil {
		return err
	}
	if v < 0 {
		return fmt.Errorf("toolchain: negative unsigned id %d", v)
	}
	*f = flexUint(v)
	return nil
}

// flexStringID accepts a JSON string or number and normalizes to the
// string form. Graph/member IDs in EditorGen are strings in stock
// output; numbers appear in hand-written fixtures.
type flexStringID string

func (f *flexStringID) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if len(s) >= 2 && s[0] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return err
		}
		*f = flexStringID(str)
		return nil
	}
	v, err := parseFlexInt(raw)
	if err != nil {
		return err
	}
	*f = flexStringID(strconv.FormatInt(v, 10))
	return nil
}

// EnumItem is one enum member from a mirror/symbol table. Value is
// the canonical JSON token of the raw value (string content quoted,
// numbers normalized), preserving the string-vs-int distinction the
// carrier layer needs without this package interpreting carriers.
type EnumItem struct {
	Name  string
	Value string // canonical JSON token, e.g. `"UGC_T_x"` or `42`
}

// canonicalJSONToken re-encodes a raw JSON value deterministically:
// strings stay quoted, numbers normalize through json.Number, null
// stays "null". Unknown shapes fall back to compacted raw bytes.
func canonicalJSONToken(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "null"
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return s
	}
	out, err := json.Marshal(v)
	if err != nil {
		return s
	}
	return string(out)
}

// Prop is one component property identity from the builtin mirror.
// IDs may be negative (entity/transform builtin props are), so the
// signed form is preserved exactly as mirrored.
type Prop struct {
	Name string
	ID   int64
}

// Component is one builtin component/type identity.
type Component struct {
	Name    string
	ID      uint64
	Library string // basename of the mirror file space
	Props   []Prop // declaration order as mirrored
}

// EnumDef is one builtin enum identity with its mirrored items
// (items are null for most mirror enums; the declaration .fcc is
// the authority for those, resolved by the frontend later).
type EnumDef struct {
	Name    string
	ID      int64
	Library string
	Items   []EnumItem
}

// MirrorIndex is the parsed BuiltinSymbol.json identity tables.
// Ambiguity is explicit: a name/ID claimed by two different
// identities is omitted from the unambiguous maps and recorded in
// the Ambiguous sets, so later stages fail closed instead of picking
// a winner silently.
type MirrorIndex struct {
	// Types maps unambiguous type/component names to mirror IDs.
	Types map[string]uint64
	// TypeNames maps mirror IDs to their name when unambiguous.
	TypeNames map[uint64]string
	// AmbiguousTypes lists type names defined with differing IDs.
	AmbiguousTypes map[string]bool

	Components map[string]Component // by unambiguous name

	EnumsByFile map[string]map[string]EnumDef // library -> name -> def
	EnumByName  map[string]EnumDef            // unambiguous across files

	APIsByFile   map[string]map[string]uint64
	EventsByFile map[string]map[string]uint64

	// Libraries is the sorted list of mirror file-space basenames.
	Libraries []string

	ambiguousAPIs  map[string]bool
	apiByName      map[string]uint64
	propOwners     map[int64][]string
	registryDigest string
}

// UniqueAPI returns the API ID for name when every library agrees on
// it (or only one file declares it).
func (m *MirrorIndex) UniqueAPI(name string) (uint64, bool) {
	if m == nil || m.ambiguousAPIs[name] {
		return 0, false
	}
	id, ok := m.apiByName[name]
	return id, ok && id != 0
}

// TypeID returns the mirror ID for an unambiguous type name.
func (m *MirrorIndex) TypeID(name string) (uint64, bool) {
	if m == nil {
		return 0, false
	}
	id, ok := m.Types[name]
	return id, ok
}

// PropOwners returns every "Component.Prop" owning a mirror prop ID,
// sorted. Builtin props are aliased (same ID under several names /
// owners), hence a list, never a single answer.
func (m *MirrorIndex) PropOwners(id int64) []string {
	if m == nil {
		return nil
	}
	return append([]string(nil), m.propOwners[id]...)
}

// RegistryDigest is the canonical hash of these tables
// (compiler2/mirror-registry/v1). It changes iff any identity in the
// mirror changes, regardless of JSON formatting or file order.
func (m *MirrorIndex) RegistryDigest() string { return m.registryDigest }

// --- raw mirror JSON shapes (stock BuiltinSymbol.json) ---

type mirrorDoc struct {
	FileSpaces []mirrorSpace `json:"FileSpaces"`
}

type mirrorSpace struct {
	Path   string
	Symbol mirrorSymbol
}

type mirrorSymbol struct {
	Components []mirrorComponentJSON
	Enums      []mirrorEnumJSON
	APIs       []mirrorNamedJSON
	Events     []mirrorNamedJSON
}

type mirrorComponentJSON struct {
	ID    flexInt64
	Name  string
	Props []mirrorPropJSON
}

type mirrorPropJSON struct {
	ID   flexInt64
	Name string
}

type mirrorEnumJSON struct {
	ID    flexInt64
	Name  string
	Items []enumItemJSON
}

type mirrorNamedJSON struct {
	ID   flexInt64
	Name string
}

type enumItemJSON struct {
	Name  string
	Value json.RawMessage
}

func libraryBasename(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// ParseMirror parses BuiltinSymbol.json bytes into identity tables.
// It performs no carrier-pin validation (the loader that owns the
// descriptor does that), only structural integrity: names present,
// IDs consistent within a file.
func ParseMirror(data []byte) (*MirrorIndex, error) {
	var doc mirrorDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("toolchain: parse BuiltinSymbol.json: %w", err)
	}
	m := &MirrorIndex{
		Types:          map[string]uint64{},
		TypeNames:      map[uint64]string{},
		AmbiguousTypes: map[string]bool{},
		Components:     map[string]Component{},
		EnumsByFile:    map[string]map[string]EnumDef{},
		EnumByName:     map[string]EnumDef{},
		APIsByFile:     map[string]map[string]uint64{},
		EventsByFile:   map[string]map[string]uint64{},
		ambiguousAPIs:  map[string]bool{},
		propOwners:     map[int64][]string{},
		apiByName:      map[string]uint64{},
	}
	typeByID := map[uint64]string{}          // id -> first name
	idAmbiguous := map[uint64]bool{}         // id claimed by 2+ names
	enumCandidates := map[string][]EnumDef{} // name -> candidates across files

	seenLib := map[string]bool{}
	for _, space := range doc.FileSpaces {
		lib := libraryBasename(space.Path)
		if lib == "" || seenLib[lib] {
			return nil, fmt.Errorf("toolchain: duplicate or empty mirror library %q", space.Path)
		}
		seenLib[lib] = true
		m.Libraries = append(m.Libraries, lib)
		sym := space.Symbol

		// Components (types).
		for _, c := range sym.Components {
			if c.Name == "" || c.ID < 0 {
				return nil, fmt.Errorf("toolchain: invalid mirror component %q (%d) in %s", c.Name, int64(c.ID), lib)
			}
			id := uint64(c.ID)
			comp := Component{Name: c.Name, ID: id, Library: lib}
			for _, p := range c.Props {
				if p.Name == "" {
					return nil, fmt.Errorf("toolchain: invalid mirror prop in %s.%s", lib, c.Name)
				}
				comp.Props = append(comp.Props, Prop{Name: p.Name, ID: int64(p.ID)})
				owner := c.Name + "." + p.Name
				m.propOwners[int64(p.ID)] = appendUnique(m.propOwners[int64(p.ID)], owner)
			}
			if prev, ok := typeByID[id]; ok && prev != c.Name {
				idAmbiguous[id] = true
			} else {
				typeByID[id] = c.Name
			}
			if existing, ok := m.Types[c.Name]; ok && existing != id {
				m.AmbiguousTypes[c.Name] = true
				delete(m.Types, c.Name)
				delete(m.Components, c.Name)
			} else if !m.AmbiguousTypes[c.Name] {
				m.Types[c.Name] = id
				m.Components[c.Name] = comp
			}
		}

		// Enums.
		if len(sym.Enums) > 0 {
			fileEnums := map[string]EnumDef{}
			for _, e := range sym.Enums {
				if e.Name == "" {
					return nil, fmt.Errorf("toolchain: invalid mirror enum in %s", lib)
				}
				if prev, dup := fileEnums[e.Name]; dup && prev.ID != int64(e.ID) {
					return nil, fmt.Errorf("toolchain: ambiguous mirror enum %q in %s", e.Name, lib)
				}
				def := EnumDef{Name: e.Name, ID: int64(e.ID), Library: lib}
				for _, it := range e.Items {
					def.Items = append(def.Items, EnumItem{Name: it.Name, Value: canonicalJSONToken(it.Value)})
				}
				fileEnums[e.Name] = def
				enumCandidates[e.Name] = append(enumCandidates[e.Name], def)
			}
			m.EnumsByFile[lib] = fileEnums
		}

		// APIs.
		if len(sym.APIs) > 0 {
			fileAPIs := map[string]uint64{}
			for _, a := range sym.APIs {
				if a.Name == "" || a.ID <= 0 {
					return nil, fmt.Errorf("toolchain: invalid mirror API %q (%d) in %s", a.Name, int64(a.ID), lib)
				}
				id := uint64(a.ID)
				if prev, dup := fileAPIs[a.Name]; dup && prev != id {
					m.ambiguousAPIs[a.Name] = true
					delete(fileAPIs, a.Name)
					delete(m.apiByName, a.Name)
					continue
				}
				if m.ambiguousAPIs[a.Name] {
					continue
				}
				fileAPIs[a.Name] = id
				if prev, ok := m.apiByName[a.Name]; ok && prev != id {
					m.ambiguousAPIs[a.Name] = true
					delete(m.apiByName, a.Name)
				} else {
					m.apiByName[a.Name] = id
				}
			}
			m.APIsByFile[lib] = fileAPIs
		}

		// Events.
		if len(sym.Events) > 0 {
			fileEvents := map[string]uint64{}
			for _, ev := range sym.Events {
				if ev.Name == "" || ev.ID <= 0 {
					return nil, fmt.Errorf("toolchain: invalid mirror event %q (%d) in %s", ev.Name, int64(ev.ID), lib)
				}
				id := uint64(ev.ID)
				if prev, dup := fileEvents[ev.Name]; dup && prev != id {
					return nil, fmt.Errorf("toolchain: ambiguous mirror event %q in %s", ev.Name, lib)
				}
				fileEvents[ev.Name] = id
			}
			m.EventsByFile[lib] = fileEvents
		}
	}

	sort.Strings(m.Libraries)
	for id, name := range typeByID {
		if !idAmbiguous[id] {
			m.TypeNames[id] = name
		}
	}
	for _, owners := range m.propOwners {
		sort.Strings(owners)
	}
	// Unambiguous enums by name: all candidates share name+ID.
	for name, cands := range enumCandidates {
		first := cands[0]
		ok := true
		for _, c := range cands[1:] {
			if c.ID != first.ID {
				ok = false
				break
			}
		}
		if ok {
			m.EnumByName[name] = first
		}
	}
	m.registryDigest = m.computeRegistryDigest()
	return m, nil
}

func appendUnique(list []string, v string) []string {
	for _, s := range list {
		if s == v {
			return list
		}
	}
	return append(list, v)
}

func (m *MirrorIndex) computeRegistryDigest() string {
	var d digestBuilder
	d.str("compiler2/mirror-registry/v1")
	// Types (unambiguous), sorted by name.
	tnames := sortedKeys(m.Types)
	d.num(uint64(len(tnames)))
	for _, name := range tnames {
		d.str(name)
		d.num(m.Types[name])
	}
	amb := make([]string, 0, len(m.AmbiguousTypes))
	for name := range m.AmbiguousTypes {
		amb = append(amb, name)
	}
	sort.Strings(amb)
	d.num(uint64(len(amb)))
	for _, name := range amb {
		d.str(name)
	}
	// Components with props, sorted by name.
	cnames := sortedKeys(m.Components)
	d.num(uint64(len(cnames)))
	for _, name := range cnames {
		c := m.Components[name]
		d.str(c.Name)
		d.num(c.ID)
		d.str(c.Library)
		props := append([]Prop(nil), c.Props...)
		sort.Slice(props, func(i, j int) bool {
			if props[i].Name != props[j].Name {
				return props[i].Name < props[j].Name
			}
			return props[i].ID < props[j].ID
		})
		d.num(uint64(len(props)))
		for _, p := range props {
			d.str(p.Name)
			d.num64(p.ID)
		}
	}
	// Enums by file, then APIs/events by file.
	for _, scope := range []string{"enums", "apis", "events"} {
		d.str(scope)
		if scope == "enums" {
			libs := sortedKeys(m.EnumsByFile)
			d.num(uint64(len(libs)))
			for _, lib := range libs {
				d.str(lib)
				names := sortedKeys(m.EnumsByFile[lib])
				d.num(uint64(len(names)))
				for _, name := range names {
					e := m.EnumsByFile[lib][name]
					d.str(e.Name)
					d.num64(e.ID)
					items := append([]EnumItem(nil), e.Items...)
					sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
					d.num(uint64(len(items)))
					for _, it := range items {
						d.str(it.Name)
						d.str(it.Value)
					}
				}
			}
			continue
		}
		tables := m.APIsByFile
		if scope == "events" {
			tables = m.EventsByFile
		}
		libs := sortedKeys(tables)
		d.num(uint64(len(libs)))
		for _, lib := range libs {
			d.str(lib)
			names := sortedKeys(tables[lib])
			d.num(uint64(len(names)))
			for _, name := range names {
				d.str(name)
				d.num(tables[lib][name])
			}
		}
	}
	return shaHexString(d.sb.String())
}
