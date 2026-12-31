package assembly

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

// Diagnostic rules emitted by assembly. Declared beside the
// package that emits them.
const (
	RuleAssemblyMissingID contract.RuleID = "assembly.missing_id"
	RuleAssemblyInvalid   contract.RuleID = "assembly.invalid"
	RuleAssemblyConflict  contract.RuleID = "assembly.conflict"
	RuleAssemblyDuplicate contract.RuleID = "assembly.duplicate"
)

// BoundProperty identifies one bound component property by
// owner type ID and property ID (V1 alloc.BoundProperty).
type BoundProperty struct {
	Owner dialect.ID
	ID    dialect.ID
}

// GraphFacts is the per-file record of what binding/lowering
// actually used: enum types, events, component views, bound
// properties, and element-enum values (V1 alloc.Facts shape).
// Numbers come from IR stamps (D3) and the frozen SymbolTables
// joins (D5) — derivation never re-resolves through the
// registry or allocator. Elements is keyed by element-enum
// request key ("Type.Member") because the recorder's per-file
// attribution does not exist in sema — see package doc drift
// note.
type GraphFacts struct {
	Enums      map[dialect.ID]bool
	Events     map[dialect.ID]bool
	Elements   map[string]map[any]bool
	Components map[dialect.ID]bool
	Properties map[BoundProperty]bool
}

// NewGraphFacts returns an empty facts table.
func NewGraphFacts() *GraphFacts {
	return &GraphFacts{
		Enums:      map[dialect.ID]bool{},
		Events:     map[dialect.ID]bool{},
		Elements:   map[string]map[any]bool{},
		Components: map[dialect.ID]bool{},
		Properties: map[BoundProperty]bool{},
	}
}

type factDeriver struct {
	joined map[sema.SymbolID]dialect.ID
	wire   map[sema.SymbolID]dialect.ID
	facts  *GraphFacts
	span   contract.Span
	bag    *contract.Bag
	// suppressEnumComp, when set, is the exact field-init
	// root expression whose enum-value component
	// registration is suppressed (stock field-decl
	// exception applies to the direct bound operand only,
	// not nested subexpressions — map/list elements inside
	// a field init still register both lists).
	suppressEnumComp *ir.Expr
}

func (d *factDeriver) diag(rule contract.RuleID, format string, args ...any) {
	d.bag.Errorf(rule, contract.PhaseAssembly, d.span, format, args...)
}

// DeriveFacts builds per-file GraphFacts from lowered IR:
// expression Ref payloads are the only evidence (property,
// event-value, enum-value), plus component views from generic
// postfixes and typeof targets (V1 bindComponentView /
// lowerTypeLiteral RecordComponents). Declaration annotations
// and header signatures contribute nothing — V1 recorded facts
// at operand bind points only.
//
// elements/resolved merge the checker recorder program-wide:
// a nil resolved map skips the merge entirely (hermetic runs
// without a reviewed table); a non-nil map means resolution was
// attempted and every recorded request must resolve fail-closed
// (sema.resolveElementEnumValues owns the missing-key report
// for session; here an unresolvable request is a diag).
func DeriveFacts(files []*ir.File, tables SymbolTables, elements *sema.ElementEnumRecorder, resolved map[string]sema.ElementEnumValue) (map[string]*GraphFacts, *contract.Bag) {
	bag := &contract.Bag{}
	out := map[string]*GraphFacts{}
	for _, f := range files {
		if f == nil {
			continue
		}
		d := &factDeriver{joined: tables.Joined, wire: tables.Wire, facts: NewGraphFacts(), bag: bag}
		d.walkFile(f)
		out[f.Path] = d.facts
	}
	if elements != nil && resolved != nil {
		for _, req := range elements.Requests() {
			key := req.Key()
			v, ok := resolved[key]
			if !ok {
				bag.Errorf(RuleAssemblyInvalid, contract.PhaseAssembly, contract.Span{}, "unresolved element enum %s", key)
				continue
			}
			var value any
			if v.IsString {
				value = v.Str
			} else {
				value = v.Integer
			}
			for _, facts := range out {
				if facts.Elements[key] == nil {
					facts.Elements[key] = map[any]bool{}
				}
				facts.Elements[key][value] = true
			}
		}
	}
	return out, bag
}

func (d *factDeriver) walkFile(f *ir.File) {
	if g := f.Graph; g != nil {
		for i := range g.Fields {
			// Field type annotations register components
			// (entity views/named components) but never
			// enums (stock probe matrix G5 vs G9).
			if g.Fields[i].Type != nil {
				d.recordFieldTypeComponents(*g.Fields[i].Type)
			}
			d.walkFieldInit(g.Fields[i].Init)
		}
		for i := range g.Funcs {
			d.walkFunc(&g.Funcs[i])
		}
		for i := range g.Events {
			ev := &g.Events[i]
			for _, p := range ev.Params {
				d.walkExpr(p.Default)
			}
			d.walkBlock(ev.Body)
		}
	}
	for i := range f.Headers {
		h := &f.Headers[i]
		switch pl := h.Payload.(type) {
		case *ir.TupleHeaderPayload:
			for _, fld := range pl.Fields {
				if fld.Type != nil {
					d.recordFieldTypeComponents(*fld.Type)
				}
				d.walkFieldInit(fld.Init)
			}
		case *ir.ComponentHeaderPayload:
			for _, fld := range pl.Fields {
				if fld.Type != nil {
					d.recordFieldTypeComponents(*fld.Type)
				}
				d.walkFieldInit(fld.Init)
			}
		case *ir.EventHeaderPayload:
			for _, p := range pl.Params {
				d.recordTypeComponents(p.Type)
				d.walkExpr(p.Default)
			}
		case *ir.FuncHeaderPayload:
			if pl.Func != nil {
				for _, p := range pl.Func.Params {
					d.recordTypeComponents(p.Type)
					d.walkExpr(p.Default)
				}
				if pl.Func.Result != nil {
					d.recordTypeComponents(*pl.Func.Result)
				}
			}
		case *ir.EnumHeaderPayload, *ir.DefineHeaderPayload, *ir.FuncPointHeaderPayload,
			*ir.DeclareGraphHeaderPayload, *ir.AliasHeaderPayload:
			// Known header kinds carrying no walkable
			// expressions for facts purposes.
		case nil:
			// Headers without a payload contribute nothing.
		default:
			d.diag(RuleAssemblyInvalid, "unsupported IR header payload %T", h.Payload)
		}
	}
}

func (d *factDeriver) walkFunc(fn *ir.Func) {
	if fn == nil {
		return
	}
	// Param/result annotations register nothing in stock
	// (probe matrix); registrations come from operand
	// binding sites inside the body.
	for _, p := range fn.Params {
		d.walkExpr(p.Default)
	}
	d.walkBlock(fn.Body)
}

// walkFieldInit walks a field-decl initializer, suppressing
// component registration for the root expression only when
// it is itself a direct enum value (stock field-decl
// exception, probe matrix G1/G2 vs nested map elements).
func (d *factDeriver) walkFieldInit(e *ir.Expr) {
	if isEnumValueRef(e) {
		d.suppressEnumComp = e
		defer func() { d.suppressEnumComp = nil }()
	}
	d.walkExpr(e)
}

func isEnumValueRef(e *ir.Expr) bool {
	if e == nil {
		return false
	}
	_, ok := e.Ref.Payload.(*sema.EnumValueRefPayload)
	return ok
}

func (d *factDeriver) walkBlock(b *ir.Block) {
	if b == nil {
		return
	}
	for _, s := range b.Stmts {
		d.walkStmt(s)
	}
}

func (d *factDeriver) walkStmt(s *ir.Stmt) {
	if s == nil {
		return
	}
	switch pl := s.Payload.(type) {
	case *ir.BlockPayload:
		d.walkBlock(pl.Block)
	case *ir.ExprStmtPayload:
		d.walkExpr(pl.Expr)
	case *ir.CallStmtPayload:
		d.walkExpr(pl.Call)
	case *ir.VarDeclPayload:
		if pl.Declared != nil {
			if _, isEnum := namedEnum(*pl.Declared); !isEnum {
				d.recordTypeComponents(*pl.Declared)
			}
			// Enum-typed locals register via their init's
			// value refs (recordRef below), never via the
			// type annotation alone (UIPlantInfo evidence:
			// typed local from a call registers neither).
		}
		d.walkExpr(pl.Init)
	case *ir.AssignPayload:
		d.walkExpr(pl.Target)
		d.walkExpr(pl.Value)
	case *ir.FuncPointAssignPayload:
		d.walkExpr(pl.Target)
		d.walkExpr(pl.Value)
	case *ir.SelfModifyPayload:
		d.walkExpr(pl.Target)
	case *ir.ReturnPayload:
		d.walkExpr(pl.Value)
	case *ir.IfPayload:
		d.walkExpr(pl.Cond)
		d.walkBlock(pl.Then)
		d.walkStmt(pl.Else)
	case *ir.WhilePayload:
		d.walkExpr(pl.Cond)
		d.walkBlock(pl.Body)
	case *ir.ForPayload:
		if pl.Range != nil {
			d.walkExpr(pl.Range.Collection)
		}
		if pl.Clause != nil {
			d.walkExpr(pl.Clause.Start)
			d.walkExpr(pl.Clause.End)
			d.walkExpr(pl.Clause.Step)
		}
		d.walkBlock(pl.Body)
	case *ir.SwitchPayload:
		d.walkExpr(pl.Subject)
		for _, cl := range pl.Clauses {
			d.walkExpr(cl.Value)
			d.walkBlock(cl.Body)
		}
	case nil:
		// Payload-less statements contribute nothing.
	default:
		d.diag(RuleAssemblyInvalid, "unsupported IR stmt payload %T", s.Payload)
	}
}

func (d *factDeriver) walkExpr(e *ir.Expr) {
	if e == nil {
		return
	}
	d.span = e.Span
	d.recordRef(e)
	switch pl := e.Payload.(type) {
	case *ir.MemberPayload:
		d.walkExpr(pl.Object)
	case *ir.CallPayload:
		d.walkExpr(pl.Callee)
		for _, a := range pl.Args {
			d.walkExpr(a)
		}
	case *ir.UnaryPayload:
		d.walkExpr(pl.Value)
	case *ir.BinaryPayload:
		d.walkExpr(pl.Left)
		d.walkExpr(pl.Right)
	case *ir.CastPayload:
		// Cast targets are not type-load facts (V1 records
		// components at binder type loads — typeof/postfix/
		// declared types — not at cast targets, Phase 8 C6
		// fishit harvests: `x as FishRarity` never registers).
		d.walkExpr(pl.Value)
	case *ir.TypeofPayload:
		d.recordTypeofComponents(pl.Target)
	case *ir.GenericPostfixPayload:
		d.walkExpr(pl.Object)
		for _, a := range pl.Args {
			d.recordTypeComponentsMode(a, true)
		}
	case *ir.IndexPayload:
		d.walkExpr(pl.Object)
		d.walkExpr(pl.Index)
	case *ir.ListPayload:
		for _, el := range pl.Elems {
			d.walkExpr(el)
		}
	case *ir.MapPayload:
		for _, it := range pl.Items {
			d.walkExpr(it.Key)
			d.walkExpr(it.Value)
		}
	case *ir.TuplePayload:
		for _, fld := range pl.Fields {
			d.walkExpr(fld.Value)
		}
	case *ir.VectorPayload:
		for _, el := range pl.Elems {
			d.walkExpr(el)
		}
	case *ir.LocStringPayload:
		d.walkExpr(pl.Text)
		d.walkExpr(pl.Args)
	case *ir.AnonFuncPayload:
		d.walkFunc(pl.Func)
	case *ir.LiteralPayload, *ir.IdentPayload, *ir.IdentLiteralPayload, *ir.OutVarPayload:
		// Known leaf payloads: no children to walk; their
		// Refs were already recorded by recordRef above.
	case nil:
		// Payload-less expressions contribute nothing.
	default:
		d.diag(RuleAssemblyInvalid, "unsupported IR expr payload %T", e.Payload)
	}
}

// namedEnum reports whether t is a named enum type and
// returns its symbol.
func namedEnum(t ir.TypeRef) (sema.SymbolID, bool) {
	p, ok := t.Payload.(*ir.NamedTypePayload)
	if !ok || p.Symbol.Kind != sema.KindEnum {
		return sema.SymbolID{}, false
	}
	return p.Symbol, true
}

// enumWireID resolves an enum symbol's registrable ID:
// editor enums need an allocated-range wire ID (negative
// snapshot IDs never register — Phase 8 C6 harvests);
// project enums use the joined table, falling back to an
// allocated declared stamp.
func (d *factDeriver) enumWireID(sym sema.SymbolID, t ir.TypeRef) (dialect.ID, bool) {
	if sym.Origin == sema.OriginEditor {
		wid, ok := d.wire[sym]
		return wid, ok && wid.IsAllocated()
	}
	if wid, ok := d.joined[sym]; ok {
		return wid, true
	}
	if t.IDs.HasDeclared && t.IDs.Declared.IsAllocated() {
		return t.IDs.Declared, true
	}
	return 0, false
}

// recordTypeComponents folds a type-load target's named symbols
// into Components (V1 TypeLiteral.RecordComponents recursion).
// Enum named types register Enums ONLY here (component-side
// registration for enums comes from expected-type binding
// sites — see registerEnumBoth); generic recursion follows
// entity views only (List/Map arguments register nothing in
// stock — probe matrix 2026-12-30). Named types record their
// joined wire ID when one exists (builtin/editor parts keep
// stock identity in the dependency index; candidate-allocated
// IDs would never match), else the declared stamp.
func (d *factDeriver) recordTypeComponents(t ir.TypeRef) {
	d.recordTypeComponentsMode(t, false)
}

// recordTypeComponentsMode is recordTypeComponents with the
// generic-recursion policy explicit: type-load sites
// (typeof targets, generic postfix args — V1
// TypeLiteral.RecordComponents) recurse every generic
// argument; declaration/annotation sites recurse entity
// views only (stock probe matrix).
func (d *factDeriver) recordTypeComponentsMode(t ir.TypeRef, recurseAll bool) {
	if p, ok := t.Payload.(*ir.NamedTypePayload); ok {
		if p.Symbol.Kind == sema.KindEnum {
			if wid, ok := d.enumWireID(p.Symbol, t); ok {
				d.facts.Enums[wid] = true
			}
			return
		}
		if wid, ok := d.joined[p.Symbol]; ok {
			d.facts.Components[wid] = true
			return
		}
	}
	if t.IDs.HasDeclared && t.IDs.Declared != 0 {
		if _, isEnum := namedEnum(t); isEnum {
			if wid, ok := d.enumWireID(mustEnumSym(t), t); ok {
				d.facts.Enums[wid] = true
			}
		} else {
			d.facts.Components[t.IDs.Declared] = true
		}
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && (recurseAll || gp.Family == ir.FamilyEntity) {
		for _, a := range gp.Args {
			d.recordTypeComponentsMode(a, recurseAll)
		}
	}
}

// recordTypeofComponents registers a typeof target's
// components (stock probe 2026-12-30): a bare named type —
// enum, component, or inside List/Map generics — registers
// nothing; only an entity view recurses to its argument
// (typeof(entity<Comp>) registers Comp, as postfix loads do).
func (d *factDeriver) recordTypeofComponents(t ir.TypeRef) {
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity {
		for _, a := range gp.Args {
			d.recordTypeComponentsMode(a, false)
		}
	}
}

func mustEnumSym(t ir.TypeRef) sema.SymbolID {
	sym, _ := namedEnum(t)
	return sym
}

// recordFieldTypeComponents registers a field-declared
// type's components (stock probe: entity<Comp> fields
// register, enum-typed fields register nothing at all).
func (d *factDeriver) recordFieldTypeComponents(t ir.TypeRef) {
	if p, ok := t.Payload.(*ir.NamedTypePayload); ok {
		if p.Symbol.Kind == sema.KindEnum {
			return
		}
		if wid, ok := d.joined[p.Symbol]; ok {
			d.facts.Components[wid] = true
			return
		}
	}
	if t.IDs.HasDeclared && t.IDs.Declared != 0 {
		if _, isEnum := namedEnum(t); !isEnum {
			d.facts.Components[t.IDs.Declared] = true
		}
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok && gp.Family == ir.FamilyEntity {
		for _, a := range gp.Args {
			d.recordFieldTypeComponents(a)
		}
	}
}

// recordRef folds one expression's resolved Ref into facts.
// Only the three payload families V1 recorded at bind points
// contribute; everything else (locals, calls, graph fields,
// tuple fields, vector axes) is dependency-free by construction.
func (d *factDeriver) recordRef(e *ir.Expr) {
	switch p := e.Ref.Payload.(type) {
	case *sema.PropertyRefPayload:
		// D3/D5: prop and owner IDs arrive stamped on the
		// member payload (lower resolved them through the
		// single PropBinding owner); derivation never
		// re-resolves through the registry.
		mp, ok := e.Payload.(*ir.MemberPayload)
		if !ok || mp.Prop == nil {
			d.diag(RuleAssemblyMissingID, "property %s.%s has no allocated ID", p.Owner.Name, p.Member)
			return
		}
		// Only allocator-owned props register as partial
		// (Phase 8 C6 harvests: stock PartialPropItems hold
		// exclusively allocated IDs; editor/native props keep
		// stock local IDs — negative or small — and never
		// register).
		if mp.Prop.ID.IsAllocated() {
			d.facts.Properties[BoundProperty{Owner: mp.Prop.OwnerID, ID: mp.Prop.ID}] = true
		}
	case *sema.EventValueRefPayload:
		if e.HasEventID {
			d.facts.Events[e.EventID] = true
		} else {
			d.diag(RuleAssemblyMissingID, "event %s has no allocated ID", p.Target.Name)
		}
	case *sema.EnumValueRefPayload:
		// Value references register Enums always, and
		// Components too — EXCEPT qualified (three-part)
		// references and the direct field-decl init operand
		// (d.suppressEnumComp), where stock registers Enums
		// only (probe matrix G1/G2 + 2026-12-30 three-part
		// probes; nested subexpressions inside the init
		// still register both). Editor enums register only with an
		// allocated-range wire ID: EResKeyEffect (741421)
		// is in stock manifests, EResCSV (negative snapshot
		// ID) is not (Phase 8 C6 harvests).
		if p.Enum.Origin == sema.OriginEditor {
			wid, ok := d.wire[p.Enum]
			if !ok || !wid.IsAllocated() {
				return
			}
			d.facts.Enums[wid] = true
			if !p.Qualified && e != d.suppressEnumComp {
				d.facts.Components[wid] = true
			}
			return
		}
		if num, ok := d.joined[p.Enum]; ok {
			d.facts.Enums[num] = true
			if !p.Qualified && e != d.suppressEnumComp {
				d.facts.Components[num] = true
			}
		} else {
			d.diag(RuleAssemblyMissingID, "enum %s has no allocated ID", p.Enum.Name)
		}
	}
}
