package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
)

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
// the checker should bind (under defaultGuard) when absent.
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
			if !r.CompatibleValue(fh, ov, AssignCompat(false)) {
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

// defaultGuard tracks tuple declarations whose defaults are
// currently being bound, rejecting recursive re-entry for the
// same declaration (V1 TupleDefaults map). The checker enters
// around default binding and leaves afterwards; distinct
// tuples may nest.
type defaultGuard struct {
	active map[SymbolID]bool
}

// newDefaultGuard returns an empty guard.
func newDefaultGuard() *defaultGuard {
	return &defaultGuard{active: map[SymbolID]bool{}}
}

// Enter marks a tuple's defaults as being bound; it returns
// false when the same tuple is already being bound.
func (g *defaultGuard) Enter(target SymbolID) bool {
	if g.active[target] {
		return false
	}
	g.active[target] = true
	return true
}

// Leave ends a tuple's default binding.
func (g *defaultGuard) Leave(target SymbolID) {
	delete(g.active, target)
}

// tupleDefaultEdge is one field default constructing another
// tuple: from is the declaring tuple, to is the constructed
// tuple (checker-verdict identity), span is the construction
// site inside the default.
type tupleDefaultEdge struct {
	from SymbolID
	to   SymbolID
	span contract.Span
}

// checkTupleRecursiveDefaults rejects tuple declarations
// whose field defaults construct tuples in a cycle (direct
// self-reference or mutual recursion). Stock rejects these
// at the declaration (Error_NotSupportFeature at the default
// site, probe 2026-12-30); without the check, emit's default
// expansion recurses until stack overflow. Edges resolve
// through checker verdicts on TupleLitExpr nodes inside
// field initializers; distinct acyclic nesting is untouched.
// defaultGuard bounds the reachability walk per edge.
func (c *checker) checkTupleRecursiveDefaults() {
	edges := map[SymbolID][]tupleDefaultEdge{}
	for _, sym := range c.reg.Symbols() {
		if sym.ID.Kind != KindTuple || sym.ID.Origin != OriginProject {
			continue
		}
		d, ok := c.reg.declOf(sym.ID).(*ast.TupleDecl)
		if !ok {
			continue
		}
		for i := range d.Fields {
			init := d.Fields[i].Init
			if init == nil {
				continue
			}
			collectTupleLitTargets(init, func(tl *ast.TupleLitExpr) {
				rv, has := c.res.ByNode[tl]
				if !has {
					return
				}
				to, isNamed := namedTarget(rv.Type)
				if !isNamed || to.Kind != KindTuple {
					return
				}
				edges[sym.ID] = append(edges[sym.ID], tupleDefaultEdge{from: sym.ID, to: to, span: tl.Span()})
			})
		}
	}
	reported := map[tupleDefaultEdge]bool{}
	for _, list := range edges {
		for _, e := range list {
			if reported[e] {
				continue
			}
			guard := newDefaultGuard()
			if e.to == e.from || tupleDefaultReaches(edges, e.to, e.from, guard) {
				reported[e] = true
				c.diag(RuleSemaTupleRecursiveDefault, e.span,
					"tuple %s default recursively constructs itself through %s", e.from.Name, e.to.Name)
			}
		}
	}
}

// tupleDefaultReaches reports whether `from` can construct
// `target` through field defaults, with defaultGuard cutting
// cyclic re-entry along the current walk path.
func tupleDefaultReaches(edges map[SymbolID][]tupleDefaultEdge, from, target SymbolID, guard *defaultGuard) bool {
	if from == target {
		return true
	}
	if !guard.Enter(from) {
		return false
	}
	defer guard.Leave(from)
	for _, e := range edges[from] {
		if tupleDefaultReaches(edges, e.to, target, guard) {
			return true
		}
	}
	return false
}

// collectTupleLitTargets visits every TupleLitExpr inside e
// (anonymous-function bodies excluded: constructing a tuple
// there is a call-time act, not a default expansion).
func collectTupleLitTargets(e ast.Expr, visit func(*ast.TupleLitExpr)) {
	switch v := e.(type) {
	case *ast.TupleLitExpr:
		visit(v)
		for i := range v.Fields {
			collectTupleLitTargets(v.Fields[i].Value, visit)
		}
	case *ast.ParenExpr:
		collectTupleLitTargets(v.Value, visit)
	case *ast.VectorLitExpr:
		for _, el := range v.Elems {
			collectTupleLitTargets(el, visit)
		}
	case *ast.ListLitExpr:
		for _, el := range v.Elems {
			collectTupleLitTargets(el, visit)
		}
	case *ast.MapLitExpr:
		for _, it := range v.Items {
			collectTupleLitTargets(it.Key, visit)
			collectTupleLitTargets(it.Value, visit)
		}
	case *ast.LocStringLitExpr:
		collectTupleLitTargets(v.Text, visit)
		if v.Args != nil {
			collectTupleLitTargets(v.Args, visit)
		}
	case *ast.CallExpr:
		collectTupleLitTargets(v.Callee, visit)
		for _, a := range v.Args {
			collectTupleLitTargets(a, visit)
		}
	case *ast.MemberExpr:
		collectTupleLitTargets(v.Object, visit)
	case *ast.IndexExpr:
		collectTupleLitTargets(v.Object, visit)
		collectTupleLitTargets(v.Index, visit)
	case *ast.GenericPostfixExpr:
		collectTupleLitTargets(v.Object, visit)
	case *ast.UnaryExpr:
		collectTupleLitTargets(v.Value, visit)
	case *ast.BinaryExpr:
		collectTupleLitTargets(v.Left, visit)
		collectTupleLitTargets(v.Right, visit)
	case *ast.CastExpr:
		collectTupleLitTargets(v.Value, visit)
	}
}
