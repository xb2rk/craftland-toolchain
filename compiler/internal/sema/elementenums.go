package sema

import (
	"path"
	"sort"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Enum member resolution ports V1 bind/enums.go bindEnum and
// bind/element_enums.go (audit 15.23) over handles: member
// decode validity (one carrier class, duplicate names reject),
// element-backed implicit builtin enums collected as typed
// requests, and reviewed values resolved fail-closed. The
// reviewed implicit-enum table lives in dialect
// (dialect.ImplicitEnumValues) and is attached by session via
// AttachImplicitEnums; ResolveEnumItem stamps the table value
// as the operand value for element-backed builtin items (V1
// bindEnum witness substitution) — bare stock members carry no
// literal, so the sequential index is never the operand.
// resolveElementEnumValues keeps the caller-supplied-map form
// for the facts/manifest path. Facts recording here is the
// sema-local typed record; the Phase 5 facts owner merges it
// into the manifest (never ad-hoc lists).

// ResolvedEnumItem is one resolved enum member.
type ResolvedEnumItem struct {
	Enum SymbolID
	Name string
	Base TypeHandle
	// Value is the member's typed literal value: the frontend
	// parse for explicit literals, the running sequential
	// value for bare members. Emit encodes from it directly
	// (Phase 8R Increment 4 — no text round-trip).
	Value          dialect.LiteralValue
	ElementBacked  bool
	ElementLibrary string
}

// enumMemberValue computes one member's typed value: the
// explicit literal's frontend-parsed value (sign already
// folded), a vector literal's resolved components, else the
// running sequential int value. Sequential tracking follows
// the historical rule — only LitInt members whose value
// parsed advance the counter. Bare members only reach here
// in int-carrier enums (decodeEnumMembers votes bare=int,
// stock probe 2026-12-30), so the sequential stamp is the
// stock shape.
func enumMemberValue(d *ast.EnumDecl, member string) dialect.LiteralValue {
	var next int64
	for _, m := range d.Members {
		var v dialect.LiteralValue
		if lit, ok := m.Value.(*ast.LiteralExpr); ok && lit != nil {
			v = lit.Value
			if n, ok2 := v.Int64(); ok2 {
				next = n + 1
			}
		} else if vl, ok := m.Value.(*ast.VectorLitExpr); ok && vl != nil {
			v = vectorEnumMemberValue(vl)
		} else {
			v = dialect.IntLiteralOf(next)
			next++
		}
		if m.Name == member {
			return v
		}
	}
	return dialect.LiteralValue{}
}

// vectorEnumMemberValue resolves a Vector2{...}/Vector3{...}
// enum member to its typed literal value. Components must be
// numeric literals (int spellings widen to float); anything
// else yields the zero LiteralValue and decodeEnumMembers
// rejects the declaration upstream.
func vectorEnumMemberValue(vl *ast.VectorLitExpr) dialect.LiteralValue {
	comps := make([]float64, 0, len(vl.Elems))
	for _, el := range vl.Elems {
		lit, ok := el.(*ast.LiteralExpr)
		if !ok || lit == nil {
			return dialect.LiteralValue{}
		}
		if f, ok := lit.Value.Float64(); ok {
			comps = append(comps, f)
			continue
		}
		if n, ok := lit.Value.Int64(); ok {
			comps = append(comps, float64(n))
			continue
		}
		return dialect.LiteralValue{}
	}
	switch vl.Head {
	case "Vector2":
		if len(comps) == 2 {
			return dialect.Vector2LiteralOf([2]float64{comps[0], comps[1]})
		}
	case "Vector3":
		if len(comps) == 3 {
			return dialect.Vector3LiteralOf([3]float64{comps[0], comps[1], comps[2]})
		}
	}
	return dialect.LiteralValue{}
}

// decodeEnumMembers validates an enum declaration's members:
// every member must share one carrier class. Member names
// need NOT be unique: stock accepts a repeated name, emits
// both items, and an operand resolves to the FIRST member
// (stock probe 2026-12-30, enum Mood { Calm = 1, Calm = 2 }).
// Carriers by spelling: int, string/rune, color,
// bool, float, Vector2, Vector3 (stock probe 2026-12-30:
// bool/float/vector enums compile with those item types).
// A bare member votes INT (stock Error_EnumElementTypeMismatch
// "expected float/string, actually int" for bare members in
// float/string enums), so a bare member is only valid in
// int enums (stock ItemIDType, project protocol enums) where
// it takes the sequential value.
func decodeEnumMembers(d *ast.EnumDecl) (dialect.BuiltinType, bool) {
	var carrier dialect.BuiltinType
	vote := func(c dialect.BuiltinType) bool {
		if carrier == 0 {
			carrier = c
			return true
		}
		return carrier == c
	}
	for _, m := range d.Members {
		if m.Value == nil {
			if !vote(dialect.BuiltinInt) {
				return 0, false
			}
			continue
		}
		if vl, ok := m.Value.(*ast.VectorLitExpr); ok && vl != nil {
			var c dialect.BuiltinType
			switch vl.Head {
			case "Vector2":
				c = dialect.BuiltinVector2
			case "Vector3":
				c = dialect.BuiltinVector3
			default:
				return 0, false
			}
			if v := vectorEnumMemberValue(vl); v.Kind == 0 || !vote(c) {
				return 0, false
			}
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
		case ast.LitBool:
			c = dialect.BuiltinBool
		case ast.LitFloat:
			c = dialect.BuiltinFloat
		default:
			return 0, false
		}
		if !vote(c) {
			return 0, false
		}
	}
	if carrier == 0 {
		carrier = dialect.BuiltinInt
	}
	return carrier, true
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
	id, ok := r.resolveNamedByAttempts(from, typeName, enumDeclAttempts)
	if !ok {
		return nil, SymbolID{}, false
	}
	d, ok := r.declOf(id).(*ast.EnumDecl)
	return d, id, ok
}

// ResolveEnumItem resolves Type.Member to its typed value:
// valid single-carrier decode, first member of that name
// (duplicate names decode and emit in stock; operands take
// the first — stock probe 2026-12-30), base type
// from the [element] decorator or carrier inference.
func (r *Registry) ResolveEnumItem(from Module, typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	d, id, ok := r.resolveEnumDecl(from, typeName, shadowed)
	if !ok {
		return ResolvedEnumItem{}, false
	}
	if _, valid := decodeEnumMembers(d); !valid {
		return ResolvedEnumItem{}, false
	}
	var memberDecl *ast.EnumMember
	for i := range d.Members {
		m := &d.Members[i]
		if m.Name == member {
			memberDecl = m
			break
		}
	}
	if memberDecl == nil {
		return ResolvedEnumItem{}, false
	}
	// Editor-origin decls bind members only when the decl
	// itself carries the value (declared-value editor enums).
	// Bare editor members take their values solely from the
	// snapshot join (ResolveEditorEnumItem).
	if id.Origin == OriginEditor && memberDecl.Value == nil {
		return ResolvedEnumItem{}, false
	}
	base, ok := r.enumBaseHandle(d, moduleOf(id))
	if !ok {
		return ResolvedEnumItem{}, false
	}
	out := ResolvedEnumItem{Enum: id, Name: member, Base: base, Value: enumMemberValue(d, member)}
	if enumElementDecorator(d) != nil && id.Origin == OriginBuiltin {
		out.ElementBacked = true
		out.ElementLibrary = id.Module
		// V1 bindEnum witness substitution: the operand value
		// of an element-backed builtin item is the reviewed
		// implicit value, not the sequential index the bare
		// member decodes to. With a table attached a missing
		// or zero-value key fails closed (V1
		// ResolveElementEnums), never silently sequential.
		if r.implicitEnums != nil {
			v, ok := r.implicitEnums[id.Name+"."+member]
			if !ok || v.IsZero() {
				return ResolvedEnumItem{}, false
			}
			out.Value = v.LiteralValue()
		}
	}
	return out, true
}

// AttachImplicitEnums retains the reviewed builtin
// element-enum value table (dialect.ImplicitEnumValues,
// keyed "Type.Member") for operand substitution in
// ResolveEnumItem. The map must not be mutated afterwards.
func (r *Registry) AttachImplicitEnums(table map[string]dialect.ImplicitEnumValue) {
	r.implicitEnums = table
}

// resolveEnumItem is the checker entry point: editor-generated
// enums bind through the EditorGen snapshot first (V1
// bindEditorEnum, tried before bindEnum in binding.go), then
// the registry's project/builtin binding.
func (c *checker) resolveEnumItem(typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
	item, ok := c.reg.ResolveEditorEnumItem(c.mod, typeName, member, shadowed)
	if !ok {
		item, ok = c.reg.ResolveEnumItem(c.mod, typeName, member, shadowed)
	}
	// Record builtin element-backed requests as typed facts
	// (Phase 8 C7: the manifest merge consumes the recorder).
	// Editor-enum items are deliberately NOT recorded: stock
	// manifests carry only builtin implicit element enums
	// (whole-project harvests: ItemIDType/CameraType/
	// EffectType keys only). Among builtin enums, only those
	// whose [element T] target is a defined type register;
	// [element Type] (BuiltInUIType) does not (see
	// elementTypeIsDefine).
	if ok && c.rec != nil && item.ElementBacked && c.reg.elementTypeIsDefine(item.Enum) {
		c.rec.Record(ElementEnumRequest{Type: item.Enum.Name, Member: item.Name, Library: item.ElementLibrary})
	}
	return item, ok
}

// elementTypeIsDefine reports whether a builtin enum's
// [element T] target is a defined (named) type rather than a
// carrier scalar such as Type. Stock registers only
// define-element enums in the manifest (Phase 8 C7
// harvests: ItemID/AssetConfigID/EffectID are defines,
// BuiltInUIType's [element Type] is excluded on every
// project that references it).
func (r *Registry) elementTypeIsDefine(enum SymbolID) bool {
	d, ok := r.declOf(enum).(*ast.EnumDecl)
	if !ok {
		return false
	}
	et := enumElementDecorator(d)
	if et == nil {
		return false
	}
	h, ok := r.ResolveType(r.SourceModule(enum.Module), *et)
	if !ok {
		return false
	}
	_, isNamed := h.Payload.(*NamedTypePayload)
	return isNamed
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

// requiredElementEnums scans dotted chains (as collected by
// the parser/checker per file) for implicit element-enum
// member references: builtin enums with an [element]
// decorator whose declared member matches, in a bare local
// .fcc library. Results dedupe and sort by key (V1
// requiredElementEnums).
func (r *Registry) requiredElementEnums(from Module, chains []string) []ElementEnumRequest {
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

// resolveElementEnumValues resolves requests against the
// reviewed table, failing closed with the sorted missing
// keys named (V1 ResolveElementEnums, minus descriptor
// lookup). Zero-value entries count as missing.
func resolveElementEnumValues(reqs []ElementEnumRequest, table map[string]ElementEnumValue) (map[string]ElementEnumValue, []string) {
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
	seen  map[string]ElementEnumRequest
	order []ElementEnumRequest
}

// NewElementEnumRecorder returns an empty recorder.
func NewElementEnumRecorder() *ElementEnumRecorder {
	return &ElementEnumRecorder{seen: map[string]ElementEnumRequest{}}
}

// Record adds one request (idempotent by key).
func (rec *ElementEnumRecorder) Record(req ElementEnumRequest) {
	if _, dup := rec.seen[req.Key()]; !dup {
		rec.order = append(rec.order, req)
	}
	rec.seen[req.Key()] = req
}

// Order returns the recorded requests in first-encounter
// order (the order manifest values are emitted in, Phase 8
// C7: stock lists element values in encounter order).
func (rec *ElementEnumRecorder) Order() []ElementEnumRequest {
	return append([]ElementEnumRequest(nil), rec.order...)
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

// elementEnumItem resolves an enum item and, when it is
// element-backed, records the request as a typed fact.
func (r *Registry) elementEnumItem(rec *ElementEnumRecorder, from Module, typeName, member string, shadowed bool) (ResolvedEnumItem, bool) {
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
