package sema

import "craftland/compiler/internal/frontend/ast"

// Tuple typing ports V1 bind/tuple_fields.go (audit 15.20)
// over handles: field reads by declaration slot (the tuple
// List ABI the checker/lower will use), literal plans with
// duplicate/unknown override rejection and per-field default
// binding guarded against recursion. Field types resolve from
// the tuple declaration's module, as V1 resolves them against
// the declaration file.

// tupleDeclOf returns the TupleDecl for a named tuple handle.
func (r *Registry) tupleDeclOf(h TypeHandle) (*ast.TupleDecl, SymbolID, bool) {
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok || p.Target.Kind != KindTuple {
		return nil, SymbolID{}, false
	}
	d, ok := r.declOf(p.Target).(*ast.TupleDecl)
	return d, p.Target, ok
}

func (r *Registry) resolveFieldType(from Module, f ast.FieldDecl) (TypeHandle, bool) {
	if f.Type == nil {
		return TypeHandle{}, false
	}
	return r.ResolveType(from, *f.Type)
}

// TupleFieldType resolves one tuple field by name: its type
// and declaration slot (index among declared fields). Duplicate
// declared names and untyped fields reject, as in V1.
func (r *Registry) TupleFieldType(base TypeHandle, name string) (TypeHandle, int, bool) {
	d, target, ok := r.tupleDeclOf(base)
	if !ok {
		return TypeHandle{}, 0, false
	}
	from := moduleOf(target)
	var found TypeHandle
	foundSlot := -1
	for i := range d.Fields {
		f := &d.Fields[i]
		if f.Name != name {
			continue
		}
		if foundSlot >= 0 {
			return TypeHandle{}, 0, false // duplicate declaration
		}
		fh, ok := r.resolveFieldType(from, *f)
		if !ok {
			return TypeHandle{}, 0, false
		}
		found, foundSlot = fh, i
	}
	if foundSlot < 0 {
		return TypeHandle{}, 0, false
	}
	return found, foundSlot, true
}

// NamedValue is one named literal field assignment as written
// in source order (duplicates possible — plans reject them).
type NamedValue struct {
	Name  string
	Value CastValue
}

// TupleFieldValue is one planned literal field in declaration
// order: its resolved type and slot, whether the literal
// overrides it, and whether the declaration carries a default
// the checker should bind (under DefaultGuard) when absent.
type TupleFieldValue struct {
	Name        string
	Type        TypeHandle
	Slot        int
	HasOverride bool
	Override    CastValue
	HasDefault  bool
}

// TupleLiteralPlan validates a tuple literal's overrides
// against the tuple declaration and returns the per-field
// plan in declaration order. Unknown and duplicate override
// names reject; present overrides must be assignable to the
// field type (nil only where the field type is nullable).
func (r *Registry) TupleLiteralPlan(target TypeHandle, overrides []NamedValue) ([]TupleFieldValue, bool) {
	d, id, ok := r.tupleDeclOf(target)
	if !ok {
		return nil, false
	}
	from := moduleOf(id)
	byName := make(map[string]CastValue, len(overrides))
	for _, ov := range overrides {
		if ov.Name == "" {
			return nil, false
		}
		if _, dup := byName[ov.Name]; dup {
			return nil, false
		}
		byName[ov.Name] = ov.Value
	}
	plan := make([]TupleFieldValue, 0, len(d.Fields))
	for i := range d.Fields {
		f := &d.Fields[i]
		fh, ok := r.resolveFieldType(from, *f)
		if !ok {
			return nil, false
		}
		fv := TupleFieldValue{
			Name: f.Name, Type: fh, Slot: i, HasDefault: f.Init != nil,
		}
		if ov, present := byName[f.Name]; present {
			if !r.fieldValueOK(fh, ov) {
				return nil, false
			}
			fv.HasOverride = true
			fv.Override = ov
			delete(byName, f.Name)
		}
		plan = append(plan, fv)
	}
	if len(byName) != 0 {
		return nil, false // unknown override names remain
	}
	return plan, true
}

func (r *Registry) fieldValueOK(fieldType TypeHandle, v CastValue) bool {
	if v.Form.Kind == FormNil {
		return r.NilAssignable(fieldType)
	}
	return v.Type.Valid() && r.Assignable(fieldType, v.Type, false)
}

// DefaultGuard tracks tuple declarations whose defaults are
// currently being bound, rejecting recursive re-entry for the
// same declaration (V1 TupleDefaults map). The checker enters
// around default binding and leaves afterwards; distinct
// tuples may nest.
type DefaultGuard struct {
	active map[SymbolID]bool
}

// NewDefaultGuard returns an empty guard.
func NewDefaultGuard() *DefaultGuard {
	return &DefaultGuard{active: map[SymbolID]bool{}}
}

// Enter marks a tuple's defaults as being bound; it returns
// false when the same tuple is already being bound.
func (g *DefaultGuard) Enter(target SymbolID) bool {
	if g.active[target] {
		return false
	}
	g.active[target] = true
	return true
}

// Leave ends a tuple's default binding.
func (g *DefaultGuard) Leave(target SymbolID) {
	delete(g.active, target)
}
