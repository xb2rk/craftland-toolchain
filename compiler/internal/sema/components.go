package sema

import "craftland/compiler/internal/frontend/ast"

// ComponentEntries returns every registered component declaration
// part with this name across origins, in index order. Stock
// component identity is by name across tiers (editor partials
// extend builtin mains; split parts merge within an origin at
// Build), so member, platform, and [combine]-base lookups union
// over all of them. This is the single owner of that cross-origin
// union rule.
func (r *Registry) ComponentEntries(name string) []Symbol {
	var out []Symbol
	for _, idx := range r.entries[declKey{KindComponent, name}] {
		out = append(out, r.symbols[idx])
	}
	return out
}

// SameComponent reports cross-tier component identity: same kind
// and name, regardless of origin or module (compares component
// names / Alloc.Types keys).
func SameComponent(a, b SymbolID) bool {
	return a.Kind == KindComponent && b.Kind == KindComponent && a.Name == b.Name
}

// FieldDecl resolves one field declared on owner. For components,
// the lookup unions across same-named parts in other origins
// (owner origin first, then others in index order). The returned
// owner is the part that declares the field (its module is the
// type-resolution context). ok is false when no part declares the
// field.
func (r *Registry) FieldDecl(owner SymbolID, name string) (SymbolID, *ast.FieldDecl, bool) {
	if owner.Kind == KindComponent {
		for _, e := range r.ComponentEntries(owner.Name) {
			if e.ID.Module.Origin != owner.Module.Origin {
				continue
			}
			if fd, ok := r.fieldDeclIn(e.ID, name); ok {
				return e.ID, fd, true
			}
		}
		for _, e := range r.ComponentEntries(owner.Name) {
			if e.ID.Module.Origin == owner.Module.Origin {
				continue
			}
			if fd, ok := r.fieldDeclIn(e.ID, name); ok {
				return e.ID, fd, true
			}
		}
		return SymbolID{}, nil, false
	}
	if fd, ok := r.fieldDeclIn(owner, name); ok {
		return owner, fd, true
	}
	return SymbolID{}, nil, false
}

func (r *Registry) fieldDeclIn(owner SymbolID, name string) (*ast.FieldDecl, bool) {
	info, ok := r.infoOf(owner)
	if !ok {
		return nil, false
	}
	for _, f := range info.Fields {
		if f.Name != name {
			continue
		}
		if f.Decl == nil || f.Decl.Type == nil {
			return nil, false
		}
		return f.Decl, true
	}
	return nil, false
}

// fieldFactIn returns the precomputed fact for one field of
// owner, if the owner declares it.
func (r *Registry) fieldFactIn(owner SymbolID, name string) (DeclFieldFact, bool) {
	info, ok := r.infoOf(owner)
	if !ok {
		return DeclFieldFact{}, false
	}
	for _, f := range info.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return DeclFieldFact{}, false
}

// FieldPlatform derives a field's platform from the declaring
// FIELD decorator. For components, the lookup unions across
// same-named parts (cross-tier identity). Missing field or missing
// decorator yields PlatformAny.
func (r *Registry) FieldPlatform(owner SymbolID, name string) Platform {
	if owner.Kind == KindComponent {
		for _, e := range r.ComponentEntries(owner.Name) {
			if p, ok := r.fieldPlatformIn(e.ID, name); ok {
				return p
			}
		}
		return PlatformAny
	}
	p, _ := r.fieldPlatformIn(owner, name)
	return p
}

func (r *Registry) fieldPlatformIn(owner SymbolID, name string) (Platform, bool) {
	fact, ok := r.fieldFactIn(owner, name)
	if !ok {
		return PlatformAny, false
	}
	return fact.Platform, true
}

// ComponentBases returns the [combine …] bases of a component
// name across origins, precomputed at Build (stock identity is
// by name across tiers; BS.ComponentBases).
func (r *Registry) ComponentBases(name string) []TypeHandle {
	return r.compBases[name]
}
