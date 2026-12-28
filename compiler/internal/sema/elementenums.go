package sema

import (
	"path"
	"sort"
	"strconv"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Enum member resolution ports V1 bind/enums.go bindEnum and
// bind/element_enums.go (audit 15.23) over handles: member
// decode validity (one carrier class, duplicate names reject),
// element-backed implicit builtin enums collected as typed
// requests, and reviewed values resolved fail-closed. The
// reviewed implicit-enum value table itself (V1's offline
// dialect descriptor) is not yet in our dialect package;
// ResolveElementEnumValues takes it as a caller-supplied map
// so session can supply it once the table lands — recorded
// drift in the matrix row. Facts recording here is the
// sema-local typed record; the Phase 5 facts owner merges it
// into the manifest (never ad-hoc lists).

// ResolvedEnumItem is one resolved enum member.
type ResolvedEnumItem struct {
	Enum SymbolID
	Name string
	Base TypeHandle
	// Text is the member's literal text (source spelling,
	// sign-folded), or its sequential value for members
	// without an explicit literal. Emit encodes from it.
	Text           string
	ElementBacked  bool
	ElementLibrary string
}

// enumMemberText computes one member's wire text: explicit
// literal spelling, else the running sequential value.
func enumMemberText(d *ast.EnumDecl, member string) string {
	var next int64
	for _, m := range d.Members {
		text := ""
		if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
			text = lit.Text
			if lit.Neg && !strings.HasPrefix(text, "-") {
				text = "-" + text
			}
			if lit.Kind == ast.LitInt {
				if n, err := strconv.ParseInt(strings.ReplaceAll(text, "_", ""), 0, 64); err == nil {
					next = n + 1
				}
			}
		} else {
			text = strconv.FormatInt(next, 10)
			next++
		}
		if m.Name == member {
			return text
		}
	}
	return ""
}

// decodeEnumMembers validates an enum declaration's members:
// every literal member must share one carrier class
// (int/string/color), names must be unique, and at least one
// member must vote. Returns the declared/inferred carrier.
func decodeEnumMembers(d *ast.EnumDecl) (dialect.BuiltinType, bool) {
	var carrier dialect.BuiltinType
	seen := map[string]bool{}
	for _, m := range d.Members {
		if seen[m.Name] {
			return 0, false
		}
		seen[m.Name] = true
		if m.Value == nil {
			continue
		}
		lit, ok := m.Value.(*ast.LiteralExpr)
		if !ok {
			return 0, false
		}
		var c dialect.BuiltinType
		switch lit.Kind {
		case ast.LitInt:
			c = dialect.BuiltinInt
		case ast.LitString, ast.LitRune:
			c = dialect.BuiltinString
		case ast.LitColor:
			c = dialect.BuiltinColor
		default:
			return 0, false
		}
		if carrier == 0 {
			carrier = c
		} else if carrier != c {
			return 0, false
		}
	}
	return carrier, carrier != 0
}

func enumElementDecorator(d *ast.EnumDecl) *ast.DomainType {
	for i := range d.Decorators {
		if d.Decorators[i].Kind == ast.DecoratorElement && d.Decorators[i].Type != nil {
			return d.Decorators[i].Type
		}
	}
	return nil
}

func (r *Registry) resolveEnumDecl(from Module, typeName string, shadowed bool) (*ast.EnumDecl, SymbolID, bool) {
	if shadowed {
		return nil, SymbolID{}, false
	}
	// Project-visible first, then editor (prelude, V1
	// enumElementType order), then builtin without prelude
	// (V1 bindEnum: visibleDecl, else External(...,false)).
	// The editor attempt covers declared-value editor enums
	// (positive-ID: JSON Items empty, literals in the .fcc)
	// that snapshot binding cannot see.
	res := r.Resolve(from, OriginProject, KindEnum, typeName, false)
	if res.Status == LookupFound {
		d, ok := r.declOf(res.Symbol.ID).(*ast.EnumDecl)
		return d, res.Symbol.ID, ok
	}
	if res.Status == LookupAmbiguous {
		return nil, SymbolID{}, false
	}
	res = r.Resolve(from, OriginEditor, KindEnum, typeName, true)
	if res.Status == LookupFound {
		d, ok := r.declOf(res.Symbol.ID).(*ast.EnumDecl)
		return d, res.Symbol.ID, ok
	}
	if res.Status == LookupAmbiguous {
		return nil, SymbolID{}, false
	}
	res = r.Resolve(from, OriginBuiltin, KindEnum, typeName, false)
	if res.Status == LookupFound {
		d, ok := r.declOf(res.Symbol.ID).(*ast.EnumDecl)
		return d, res.Symbol.ID, ok
	}
	return nil, SymbolID{}, false
}

// ResolveEnumItem resolves Type.Member to its typed value:
// valid single-carrier decode, unique member name, base type
// from the [element] decorator or carrier inference.
func (r *Registry) ResolveEnumItem(from Module, typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	d, id, ok := r.resolveEnumDecl(from, typeName, shadowed)
	if !ok {
		return ResolvedEnumItem{}, false
	}
	if _, valid := decodeEnumMembers(d); !valid {
		return ResolvedEnumItem{}, false
	}
	found := false
	for _, m := range d.Members {
		if m.Name == member {
			if found {
				return ResolvedEnumItem{}, false
			}
			found = true
		}
	}
	if !found {
		return ResolvedEnumItem{}, false
	}
	base, ok := r.enumBaseHandle(d, moduleOf(id))
	if !ok {
		return ResolvedEnumItem{}, false
	}
	out := ResolvedEnumItem{Enum: id, Name: member, Base: base, Text: enumMemberText(d, member)}
	if enumElementDecorator(d) != nil && id.Origin == OriginBuiltin {
		out.ElementBacked = true
		out.ElementLibrary = id.Module
	}
	return out, true
}

// resolveEnumItem is the checker entry point: editor-generated
// enums bind through the EditorGen snapshot first (V1
// bindEditorEnum, tried before bindEnum in binding.go), then
// the registry's project/builtin binding.
func (c *checker) resolveEnumItem(typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	if item, ok := c.editorEnumItem(typeName, member, shadowed); ok {
		return item, true
	}
	return c.reg.ResolveEnumItem(c.mod, typeName, member, shadowed)
}

// editorEnumItem mirrors V1 GraphCtx.bindEditorEnum +
// editorEnumValues: the enum declaration must be visible from
// the editor tier (no prelude), its values come from the
// paired EditorGenSymbol.json snapshot (the generated .fcc
// members are bare and carry no literals), and a visible
// project enum of the same name wins (V1's Alloc.Types guard).
// The storage base still comes from the declaration's
// [element T] decorator via enumBaseHandle.
func (c *checker) editorEnumItem(typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	if c.ed == nil || shadowed {
		return ResolvedEnumItem{}, false
	}
	if res := c.reg.Resolve(c.mod, OriginProject, KindEnum, typeName, false); res.Status == LookupFound {
		return ResolvedEnumItem{}, false
	}
	res := c.reg.Resolve(c.mod, OriginEditor, KindEnum, typeName, false)
	if res.Status != LookupFound {
		return ResolvedEnumItem{}, false
	}
	d, ok := c.reg.declOf(res.Symbol.ID).(*ast.EnumDecl)
	if !ok {
		return ResolvedEnumItem{}, false
	}
	v, ok := c.ed.EnumMemberValue(typeName, member)
	if !ok {
		return ResolvedEnumItem{}, false
	}
	base, ok := c.reg.enumBaseHandle(d, moduleOf(res.Symbol.ID))
	if !ok {
		return ResolvedEnumItem{}, false
	}
	text := strconv.FormatInt(v.Integer, 10)
	if v.IsString {
		text = strconv.Quote(v.Str)
	}
	return ResolvedEnumItem{Enum: res.Symbol.ID, Name: member, Base: base, Text: text}, true
}

// ElementEnumRequest is one implicit builtin element-enum
// member referenced by source (V1 elementEnumRequest).
type ElementEnumRequest struct {
	Type    string
	Member  string
	Library string
}

// Key is the canonical "Type.Member" form.
func (req ElementEnumRequest) Key() string { return req.Type + "." + req.Member }

func validEnumIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		switch {
		case c == '_' || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z'):
		case '0' <= c && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// RequiredElementEnums scans dotted chains (as collected by
// the parser/checker per file) for implicit element-enum
// member references: builtin enums with an [element]
// decorator whose declared member matches, in a bare local
// .fcc library. Results dedupe and sort by key (V1
// requiredElementEnums).
func (r *Registry) RequiredElementEnums(from Module, chains []string) []ElementEnumRequest {
	byKey := map[string]ElementEnumRequest{}
	for _, chain := range chains {
		dot := strings.LastIndexByte(chain, '.')
		if dot < 1 || !validEnumIdent(chain[dot+1:]) {
			continue
		}
		typePart, member := chain[:dot], chain[dot+1:]
		res := r.Resolve(from, OriginBuiltin, KindEnum, typePart, true)
		if res.Status != LookupFound {
			continue
		}
		id := res.Symbol.ID
		if !validEnumIdent(id.Name) {
			continue
		}
		d, ok := r.declOf(id).(*ast.EnumDecl)
		if !ok || enumElementDecorator(d) == nil {
			continue
		}
		lib := id.Module
		if !path.IsAbs(lib) || path.Base(lib) != lib || !validEnumIdent(strings.TrimSuffix(lib, ".fcc")) {
			// Bare local library filename required.
			if path.Dir(lib) != "." || !strings.HasSuffix(lib, ".fcc") {
				continue
			}
		}
		foundMember := false
		for _, m := range d.Members {
			if m.Name == member {
				foundMember = true
				break
			}
		}
		if !foundMember {
			continue
		}
		req := ElementEnumRequest{Type: id.Name, Member: member, Library: lib}
		byKey[req.Key()] = req
	}
	out := make([]ElementEnumRequest, 0, len(byKey))
	for _, req := range byKey {
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}

// ElementEnumValue is one reviewed implicit-enum value from
// the dialect descriptor table (caller-supplied until the
// table lands in dialect).
type ElementEnumValue struct {
	Name     string
	Integer  int64
	Str      string
	IsString bool
}

// ResolveElementEnumValues resolves requests against the
// reviewed table, failing closed with the sorted missing
// keys named (V1 ResolveElementEnums, minus descriptor
// lookup). Zero-value entries count as missing.
func ResolveElementEnumValues(reqs []ElementEnumRequest, table map[string]ElementEnumValue) (map[string]ElementEnumValue, []string) {
	out := map[string]ElementEnumValue{}
	var missing []string
	for _, req := range reqs {
		key := req.Key()
		v, ok := table[key]
		if !ok || (v.Integer == 0 && !v.IsString && v.Str == "" && v.Name == "") {
			missing = append(missing, key)
			continue
		}
		if v.Name == "" {
			v.Name = req.Member
		}
		out[key] = v
	}
	sort.Strings(missing)
	return out, missing
}

// ElementEnumRecorder collects element-enum requests at
// resolve points as typed facts (deduped, sorted on read).
// The Phase 5 facts owner merges these into the manifest;
// no ad-hoc lists are kept elsewhere.
type ElementEnumRecorder struct {
	seen map[string]ElementEnumRequest
}

// NewElementEnumRecorder returns an empty recorder.
func NewElementEnumRecorder() *ElementEnumRecorder {
	return &ElementEnumRecorder{seen: map[string]ElementEnumRequest{}}
}

// Record adds one request (idempotent by key).
func (rec *ElementEnumRecorder) Record(req ElementEnumRequest) {
	rec.seen[req.Key()] = req
}

// Requests returns the collected requests sorted by key.
func (rec *ElementEnumRecorder) Requests() []ElementEnumRequest {
	out := make([]ElementEnumRequest, 0, len(rec.seen))
	for _, req := range rec.seen {
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key() < out[j].Key() })
	return out
}

// ElementEnumItem resolves an enum item and, when it is
// element-backed, records the request as a typed fact.
func (r *Registry) ElementEnumItem(rec *ElementEnumRecorder, from Module, typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	got, ok := r.ResolveEnumItem(from, typeName, member, shadowed)
	if !ok {
		return got, false
	}
	if got.ElementBacked && rec != nil {
		rec.Record(ElementEnumRequest{
			Type: got.Enum.Name, Member: got.Name, Library: got.ElementLibrary,
		})
	}
	return got, true
}
