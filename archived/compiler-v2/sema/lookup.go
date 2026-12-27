package sema

import (
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/dialect"
)

func (ix *Registry) SortedDecls() []string {
	out := make([]string, 0, len(ix.Decls))
	for k := range ix.Decls {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// EnumWitness adapts Registry to the contract.EnumWitness surface used by
// facts. Only string-carried members yield a string witness; integer members
// report found with an empty string so callers do not misclassify them.
func (ix *Registry) EnumWitness(enum, member string) (string, uint64, bool) {
	if v, ok := ix.EnumItems[enum][member]; ok {
		if v.Kind == ElementString {
			return v.Str, ix.EditorTypes[enum], true
		}
		return "", ix.EditorTypes[enum], true
	}
	if v, ok := ix.ImplicitEnum(enum, member); ok {
		if v.IsString {
			return v.Str, v.LocalType, true
		}
		return "", v.LocalType, true
	}
	if mirror := ix.Mirror; mirror != nil {
		if str, ok := mirror.EnumMember(enum, member); ok {
			id, _ := mirror.EnumID(enum)
			return str, id, true
		}
	}
	return "", 0, false
}

func (ix *Registry) HasEnum(name string) bool {
	if ix == nil {
		return false
	}
	_, ok := ix.EnumBases[name]
	return ok
}

func (ix *Registry) EnumStorageType(name string) (uint64, bool) {
	if ix == nil {
		return 0, false
	}
	id, ok := ix.EditorTypes[name]
	return id, ok
}

func (ix *Registry) PropertyType(owner, name string) (PropertyRef, bool) {
	if ix == nil {
		return PropertyRef{}, false
	}
	pr, ok := ix.Properties[owner+"."+name]
	return pr, ok
}

// Visible reports whether name may be referenced from fromPath under the
// four-layer precedence (OB56 §3.1): same-module declarations are visible,
// imported modules are visible through the file's import aliases, and
// mirror/EditorGen declarations act as the imported ambient prelude.
func (ix *Registry) Visible(fromPath, name string) bool {
	if ix == nil {
		return false
	}
	module := strings.TrimSuffix(filepath.Base(fromPath), filepath.Ext(fromPath))
	for _, ref := range ix.Decls[name] {
		switch ref.Origin {
		case OriginMirror, OriginEditorGen:
			return true
		case OriginHeader, OriginProject:
			if ref.Module == module || ref.Module == fromPath {
				return true
			}
		}
	}
	for _, target := range ix.ImportAliases[fromPath] {
		for _, ref := range ix.Decls[name] {
			if ref.Owner == target || ref.Module == target {
				return true
			}
		}
	}
	return false
}

// External reports whether a declaration of kind exists at origin under a
// qualified ("Owner.Name") or bare name.
func (ix *Registry) External(origin Origin, kind DeclKind, qualified string) bool {
	if ix == nil {
		return false
	}
	name := qualified
	if i := strings.LastIndex(qualified, "."); i >= 0 {
		name = qualified[i+1:]
	}
	for _, ref := range ix.Decls[name] {
		if ref.Origin == origin && ref.Kind == kind {
			if qualified == ref.Name || qualified == ref.Owner+"."+ref.Name {
				return true
			}
		}
	}
	return false
}

// SameDeclaration reports whether two spellings (qualified or bare) denote
// the same declaration or the same mirror type identity (V1
// source_types.go sameSourceType/sameBuiltinType).
func (ix *Registry) SameDeclaration(a, b string) bool {
	if ix == nil {
		return false
	}
	base := func(s string) string {
		if i := strings.LastIndex(s, "."); i >= 0 {
			return s[i+1:]
		}
		return s
	}
	qual := func(s string) string {
		if i := strings.LastIndex(s, "."); i >= 0 {
			return s[:i]
		}
		return ""
	}
	// Distinct spellings sharing one mirror identity (deprecated aliases
	// such as PlayerUISwitchType/DefaultUIType, both mirror ID 247). Use raw
	// mirror/EditorGen IDs: Types entries for defines are alias-folded to
	// their ultimate target and would falsely equate all int-based defines.
	mirrorID := func(n string) (uint64, bool) {
		if ix.Mirror != nil {
			if id, ok := ix.Mirror.TypesByName[n]; ok && id != 0 {
				return id, true
			}
			if id, ok := ix.Mirror.EnumsByName[n]; ok && id != 0 {
				return id, true
			}
		}
		if id, ok := ix.EditorTypes[n]; ok {
			return id, true
		}
		return 0, false
	}
	if ida, oka := mirrorID(base(a)); oka {
		if idb, okb := mirrorID(base(b)); okb && ida == idb {
			return true
		}
	}
	ba, bb := base(a), base(b)
	if ba == "" || ba != bb {
		return false
	}
	if ta, oka := ix.Types[ba]; oka {
		if tb, okb := ix.Types[bb]; okb && ta.ID != 0 && ta.ID == tb.ID {
			return true
		}
	}
	for _, da := range ix.Decls[ba] {
		for _, db := range ix.Decls[bb] {
			if da.Origin == db.Origin && da.Module == db.Module && da.Kind == db.Kind {
				return true
			}
		}
	}
	for _, d := range ix.Decls[ba] {
		stem := strings.TrimSuffix(d.Module, filepath.Ext(d.Module))
		if (qual(a) != "" && (qual(a) == stem || qual(a) == d.Owner)) ||
			(qual(b) != "" && (qual(b) == stem || qual(b) == d.Owner)) {
			return true
		}
	}
	return false
}

// NominalParents returns the define/alias parent chain of a nominal type
// (V1 source_types.go nominalParents): ItemID -> [AssetConfigID, int].
func (ix *Registry) NominalParents(name string) []string {
	if ix == nil {
		return nil
	}
	seen := map[string]bool{}
	var parents []string
	cur := name
	for !seen[cur] {
		seen[cur] = true
		next := ""
		for _, d := range ix.Decls[cur] {
			if (d.Kind == DeclAlias || d.Kind == DeclDefine) && len(d.Type.Alternatives) == 0 && len(d.Type.Args) == 0 && d.Type.Name != "" && d.Type.Name != cur {
				next = d.Type.Name
				break
			}
		}
		if next == "" {
			if ti, ok := ix.Types[cur]; ok && ti.Name != "" && ti.Name != cur && (ti.Kind == DeclAlias || ti.Kind == DeclDefine) {
				next = ti.Name
			}
		}
		if next == "" {
			break
		}
		parents = append(parents, next)
		cur = next
	}
	return parents
}

// AliasTarget returns the single-target parent of a transparent `alias`
// declaration (not `define`, which is nominal/opaque), or "".
func (ix *Registry) AliasTarget(name string) string {
	if ix == nil {
		return ""
	}
	for _, d := range ix.Decls[name] {
		if d.Kind == DeclAlias && len(d.Type.Alternatives) == 0 && len(d.Type.Args) == 0 && d.Type.Func == nil && d.Type.Name != "" && d.Type.Name != name {
			return d.Type.Name
		}
	}
	return ""
}

// ScalarCarrier follows enum bases and nominal parents to a scalar primitive
// (V1 type_model.go scalarCarrier); "" for reference-like types.
func (ix *Registry) ScalarCarrier(name string) string {
	if ix == nil {
		return ""
	}
	seen := map[string]bool{}
	for name != "" && !seen[name] {
		seen[name] = true
		if scalarCarrierNames[name] {
			return name
		}
		if base := ix.EnumBases[name]; base != "" {
			name = base
			continue
		}
		if parents := ix.NominalParents(name); len(parents) > 0 {
			name = parents[0]
			continue
		}
		return ""
	}
	return ""
}

// EnumValue returns the typed value of one enum member across all layers.
func (ix *Registry) EnumValue(enum, member string) (ElementValue, bool) {
	if ix == nil {
		return ElementValue{}, false
	}
	if v, ok := ix.EnumItems[enum][member]; ok {
		if v.LocalType == 0 {
			if id, hasID := ix.EditorTypes[enum]; hasID {
				v.LocalType = id
			}
		}
		return v, true
	}
	if v, ok := ix.ImplicitEnum(enum, member); ok {
		ev := ElementValue{LocalType: v.LocalType}
		if v.IsString {
			ev.Kind, ev.Str = ElementString, v.Str
		} else {
			ev.Kind, ev.Int = ElementInt, v.Integer
		}
		return ev, true
	}
	if ix.Mirror != nil {
		if str, ok := ix.Mirror.EnumMember(enum, member); ok {
			id, _ := ix.Mirror.EnumID(enum)
			return ElementValue{Kind: ElementString, Str: str, LocalType: id}, true
		}
	}
	return ElementValue{}, false
}

// NullableDeclared reports whether nil may be assigned to ti (V1
// source_types.go nullableDeclaration): [notnull] declarations reject nil;
// Type/Color, function types, collections, tuples/components and
// alias/define declarations (without [notnull]) accept it.
func (ix *Registry) NullableDeclared(ti TypeInfo) bool {
	if ti.Func != nil {
		return true
	}
	name := ti.Name
	if name == "" {
		return ti.Kind == DeclComponent || ti.Kind == DeclTuple
	}
	if name == "Type" || name == "Color" {
		return true
	}
	if name == "string" {
		// Stock accepts nil assigned to string (nullableDeclaration via
		// visible builtin type declaration without [notnull]).
		return true
	}
	switch name {
	case "int", "int64", "float", "bool", "Number", "BigFloat":
		return false
	}
	if ix == nil {
		return false
	}
	for _, d := range ix.Decls[name] {
		if d.NotNull {
			return false
		}
	}
	ref := ix.ParseTypeRef(ast.TypeRef{Name: name}, nil)
	if ti.Ref != nil {
		ref = *ti.Ref
	}
	if ref.Family == "entity" || ref.Family == "List" || ref.Family == "Map" {
		return true
	}
	if ref.AliasOp != ast.AliasNone {
		return true
	}
	if ti.Kind == DeclComponent || ti.Kind == DeclTuple {
		// Mirror registrations mark scalars DeclComponent; primitives were
		// excluded above, remaining value types stay nullable per V1.
		return true
	}
	for _, d := range ix.Decls[name] {
		if d.Kind == DeclAlias || d.Kind == DeclDefine || d.Kind == DeclComponent || d.Kind == DeclTuple {
			return true
		}
	}
	return false
}

// ImplicitEnum returns one decoded implicit-enum member, when present.
func (ix *Registry) ImplicitEnum(enum, member string) (dialect.ImplicitEnumValue, bool) {
	if ix == nil || ix.Implicit == nil {
		return dialect.ImplicitEnumValue{}, false
	}
	v, ok := ix.Implicit[enum][member]
	return v, ok
}

// BuildRegistry constructs the four-layer registry from typed inputs. It
// parses no file twice and performs no diagnostics-driven guessing.
