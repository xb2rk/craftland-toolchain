package editorgen

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// DescItem is one member of a description type/enum/event:
// [get] Name [: Type] [= value], with \@attributes captured.
type DescItem struct {
	Name     string
	Type     string // empty for enum items
	Value    string // raw value token, empty when absent
	HasValue bool
	IsGet    bool
	IsOut    bool // `out` main token (event/func params)
	// Label is the stock wz label (@Label attr, else the
	// member name); used in generated comments.
	Label      string
	ScriptName string
	Attrs      map[string]string
}

// DescType is one declaration from description.ecad (or a
// synthesized custom/generic entry): kind is
// "type" | "enum" | "alias" | "event".
type DescType struct {
	Name      string
	Kind      string
	BasesRaw  string // raw base expression after ':'
	IntValue  int64
	HasInt    bool
	ModuleLib string
	// Label is the stock wz label (@Label attr, else the
	// type name); used in generated comments.
	Label      string
	ScriptName string
	Items      []DescItem
	Attrs      map[string]string
	// GenericBase/Elements set for synthesized generic
	// instantiations (ListT_X, MapT_K_V).
	GenericBase string
	Elements    []string
	Synthetic   bool
	// Custom marks entries synthesized from project
	// settings (not present in description.ecad).
	Custom bool
}

// Bases splits the raw base expression on top-level '&'.
func (t *DescType) Bases() []string {
	if t == nil || t.BasesRaw == "" {
		return nil
	}
	return splitTopLevel(t.BasesRaw, '&')
}

// IsEnumKind reports schema-enum declarations.
func (t *DescType) IsEnumKind() bool { return t != nil && t.Kind == "enum" }

// Description is the parsed builtin ECA description model
// (the stock wz.CurrentDescriptionFile subset the generator
// reads): types/enums/aliases/events by name, plus setup
// redirects.
type Description struct {
	Types  map[string]*DescType
	Events map[string]*DescType
	Setups map[string]string
	Order  []string // declaration order (types+enums+aliases)
	// EventsOrder is event declaration order (the Events
	// map alone loses it; package generation iterates in
	// file order like stock).
	EventsOrder []string
	// Partials are lonely partial declarations (a
	// `partial` whose name is not already defined in
	// this file), matching stock wz lonelyPartials.
	Partials []*DescType
}

// attr is one @Name=value / @Name value / bare @Name line.
type attr struct{ name, value string }

// stripHashComment cuts a trailing ` #...` comment that sits
// outside quotes (loc comments are `#%(...)`).
func stripHashComment(s string) string {
	inQ := byte(0)
	for i := 0; i+1 < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inQ {
				inQ = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQ = c
			continue
		}
		if c == ' ' && s[i+1] == '#' {
			return strings.TrimRight(s[:i], " \t")
		}
	}
	return s
}

func parseAttrLine(line string) (attr, bool) {
	if !strings.HasPrefix(line, "@") {
		return attr{}, false
	}
	rest := line[1:]
	if i := strings.Index(rest, "="); i >= 0 {
		return attr{strings.TrimSpace(rest[:i]), strings.TrimSpace(rest[i+1:])}, true
	}
	if i := strings.IndexAny(rest, " \t"); i >= 0 {
		return attr{rest[:i], strings.TrimSpace(rest[i+1:])}, true
	}
	return attr{rest, ""}, true
}

func attrsToMap(list []attr) map[string]string {
	if len(list) == 0 {
		return nil
	}
	m := make(map[string]string, len(list))
	for _, a := range list {
		m[a.name] = a.value
	}
	return m
}

func scriptNameOf(attrs map[string]string) string {
	return attrs["ScriptName"]
}

// parseDescriptionFile parses the stock ECA description DSL
// (resources/ECA/description.ecad): line-oriented
// declarations with \@attribute lines and brace blocks.
func parseDescriptionFile(path string) (*Description, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseDescription(string(data))
}

func parseDescription(text string) (*Description, error) {
	d := &Description{
		Types:  map[string]*DescType{},
		Events: map[string]*DescType{},
		Setups: map[string]string{},
	}
	var pending []attr
	var cur *DescType
	depth := 0
	lines := strings.Split(text, "\n")
	for ln, raw := range lines {
		line := strings.TrimSpace(stripHashComment(strings.TrimRight(raw, "\r")))
		if line == "" {
			continue
		}
		if cur == nil {
			if a, ok := parseAttrLine(line); ok {
				pending = append(pending, a)
				continue
			}
			if strings.HasPrefix(line, "setup ") {
				rest := strings.TrimSpace(strings.TrimPrefix(line, "setup "))
				if i := strings.Index(rest, "="); i >= 0 {
					d.Setups[strings.TrimSpace(rest[:i])] = strings.TrimSpace(rest[i+1:])
				}
				continue
			}
			decl, opens, err := parseDeclHeader(line)
			if err != nil {
				return nil, fmt.Errorf("description line %d: %w", ln+1, err)
			}
			if decl == nil {
				continue
			}
			decl.Attrs = attrsToMap(pending)
			decl.ModuleLib = decl.Attrs["ModuleLib"]
			decl.Label = decl.Attrs["Label"]
			if decl.Label == "" {
				decl.Label = decl.Name
			}
			decl.ScriptName = scriptNameOf(decl.Attrs)
			if decl.ScriptName == "" {
				decl.ScriptName = decl.Name
			}
			pending = pending[:0]
			if decl.Kind == "event" {
				d.Events[decl.Name] = decl
				d.EventsOrder = append(d.EventsOrder, decl.Name)
			} else if decl.Kind == "partial" {
				// Stock wz: partial items merge into an
				// existing type; otherwise the partial is
				// lonely (kept apart from varTypes).
				if existing, ok := d.Types[decl.Name]; ok {
					decl = existing
				} else {
					d.Partials = append(d.Partials, decl)
				}
			} else {
				d.Types[decl.Name] = decl
				d.Order = append(d.Order, decl.Name)
			}
			if opens {
				cur = decl
				depth = 1
			}
			continue
		}
		// Inside a brace block.
		if line == "}" {
			depth--
			if depth <= 0 {
				cur = nil
			}
			continue
		}
		if a, ok := parseAttrLine(line); ok {
			pending = append(pending, a)
			continue
		}
		item := parseDescItem(line)
		item.Attrs = attrsToMap(pending)
		item.Label = item.Attrs["Label"]
		if item.Label == "" {
			item.Label = item.Name
		}
		item.ScriptName = scriptNameOf(item.Attrs)
		if item.ScriptName == "" {
			item.ScriptName = item.Name
		}
		pending = pending[:0]
		cur.Items = append(cur.Items, item)
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			cur = nil
		}
	}
	return d, nil
}

func parseDeclHeader(line string) (decl *DescType, opens bool, err error) {
	kind := ""
	rest := ""
	for _, k := range []string{"type", "enum", "alias", "event", "partial"} {
		if strings.HasPrefix(line, k+" ") || strings.HasPrefix(line, k+"\t") {
			kind = k
			rest = strings.TrimSpace(line[len(k):])
			break
		}
	}
	if kind == "" {
		return nil, false, nil
	}
	opens = strings.Contains(rest, "{")
	rest = strings.TrimSuffix(rest, "{")
	rest = strings.TrimSpace(rest)
	// Name is the first word.
	name := rest
	if i := strings.IndexAny(rest, " \t:="); i >= 0 {
		name = rest[:i]
		rest = strings.TrimSpace(rest[i:])
	} else {
		rest = ""
	}
	decl = &DescType{Name: name, Kind: kind}
	if strings.HasPrefix(rest, ":") {
		expr := rest[1:]
		if i := strings.Index(expr, "="); i >= 0 {
			decl.BasesRaw = strings.TrimSpace(expr[:i])
			v := strings.TrimSpace(expr[i+1:])
			if n, cerr := strconv.ParseInt(v, 10, 64); cerr == nil {
				decl.IntValue, decl.HasInt = n, true
			}
		} else {
			decl.BasesRaw = strings.TrimSpace(expr)
		}
	} else if strings.HasPrefix(rest, "=") {
		v := strings.TrimSpace(rest[1:])
		if n, cerr := strconv.ParseInt(v, 10, 64); cerr == nil {
			decl.IntValue, decl.HasInt = n, true
		}
	}
	return decl, opens, nil
}

func parseDescItem(line string) DescItem {
	it := DescItem{}
	s := line
	if strings.HasPrefix(s, "get ") {
		it.IsGet = true
		s = strings.TrimSpace(s[4:])
	} else if strings.HasPrefix(s, "set ") {
		s = strings.TrimSpace(s[4:])
	} else if strings.HasPrefix(s, "out ") {
		it.IsOut = true
		s = strings.TrimSpace(s[4:])
	}
	// Value part after first '=' outside quotes/brackets.
	if i := indexOutsideQuotes(s, '='); i >= 0 {
		it.Value = strings.TrimSpace(s[i+1:])
		it.HasValue = true
		s = strings.TrimSpace(s[:i])
	}
	if i := strings.Index(s, ":"); i >= 0 {
		it.Name = strings.TrimSpace(s[:i])
		it.Type = strings.TrimSpace(s[i+1:])
	} else {
		it.Name = strings.TrimSpace(s)
	}
	return it
}

func indexOutsideQuotes(s string, target byte) int {
	inQ := byte(0)
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inQ != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == inQ {
				inQ = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inQ = c
		case '<', '(', '[', '{':
			depth++
		case '>', ')', ']', '}':
			depth--
		default:
			if c == target && depth == 0 {
				return i
			}
		}
	}
	return -1
}

// splitTopLevel splits s on op at paren depth 0.
func splitTopLevel(s string, op byte) []string {
	var out []string
	depth := 0
	last := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '<':
			depth++
		case ')', '>':
			depth--
		default:
			if s[i] == op && depth == 0 {
				out = append(out, strings.TrimSpace(s[last:i]))
				last = i + 1
			}
		}
	}
	out = append(out, strings.TrimSpace(s[last:]))
	return out
}

// topLevelOp returns the first top-level '&' or '|' in s.
func topLevelOp(s string) byte {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '<':
			depth++
		case ')', '>':
			depth--
		default:
			if depth == 0 && (s[i] == '&' || s[i] == '|') {
				return s[i]
			}
		}
	}
	return 0
}

// lookup returns the named type, synthesizing generic
// instantiations (ListT_X, MapT_K_V) on demand like the
// stock wz model. Returns nil when unknown.
func (d *Description) lookup(name string) *DescType {
	if t, ok := d.Types[name]; ok {
		return t
	}
	if strings.HasPrefix(name, "ListT_") {
		elem := strings.TrimPrefix(name, "ListT_")
		return &DescType{Name: name, Kind: "type", GenericBase: "ListT", Elements: []string{elem}, Synthetic: true}
	}
	if strings.HasPrefix(name, "MapT_") {
		rest := strings.TrimPrefix(name, "MapT_")
		for i := 0; i < len(rest); i++ {
			if rest[i] != '_' {
				continue
			}
			k, v := rest[:i], rest[i+1:]
			if d.lookupShallow(k) != nil && d.lookupShallow(v) != nil {
				return &DescType{Name: name, Kind: "type", GenericBase: "MapT", Elements: []string{k, v}, Synthetic: true}
			}
		}
	}
	return nil
}

func (d *Description) lookupShallow(name string) *DescType {
	if t, ok := d.Types[name]; ok {
		return t
	}
	if strings.HasPrefix(name, "ListT_") || strings.HasPrefix(name, "MapT_") {
		return &DescType{Name: name, Kind: "type", Synthetic: true}
	}
	return nil
}

// itemByName finds an item by internal name.
func (t *DescType) itemByName(name string) *DescItem {
	if t == nil {
		return nil
	}
	for i := range t.Items {
		if t.Items[i].Name == name {
			return &t.Items[i]
		}
	}
	return nil
}
