package assembly

import (
	"craftland/compiler/internal/alloc"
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
	Owner uint64
	ID    uint64
}

// GraphFacts is the per-file record of what binding/lowering
// actually used: enum types, events, component views, bound
// properties, and element-enum values (V1 alloc.Facts shape).
// IDs are numeric allocator IDs resolved at derivation time
// (post-freeze); Elements is keyed by element-enum request key
// ("Type.Member") because the recorder's per-file attribution
// does not exist in sema — see package doc drift note.
type GraphFacts struct {
	Enums      map[uint64]bool
	Events     map[uint64]bool
	Elements   map[string]map[any]bool
	Components map[uint64]bool
	Properties map[BoundProperty]bool
}

// NewGraphFacts returns an empty facts table.
func NewGraphFacts() *GraphFacts {
	return &GraphFacts{
		Enums:      map[uint64]bool{},
		Events:     map[uint64]bool{},
		Elements:   map[string]map[any]bool{},
		Components: map[uint64]bool{},
		Properties: map[BoundProperty]bool{},
	}
}

type factDeriver struct {
	reg   *sema.Registry
	al    *alloc.Allocator
	facts *GraphFacts
	span  contract.Span
	bag   *contract.Bag
}

func (d *factDeriver) diag(rule contract.RuleID, format string, args ...any) {
	d.bag.Errorf(rule, contract.PhaseAssembly, d.span, format, args...)
}

// symbolNum resolves a declaration identity to its frozen
// allocator ID. A miss is a derivation failure, never a guessed
// 0 silently taken as a dependency.
func (d *factDeriver) symbolNum(sym sema.SymbolID) (uint64, bool) {
	if d.al != nil {
		if space, ok := sema.SpaceForKind(sym.Kind); ok {
			if id, ok2 := d.al.IDFor(space, sym.String()); ok2 {
				return id.Uint64(), true
			}
		}
	}
	// Stock parts resolve through the joined wire IDs.
	if d.reg != nil {
		if id, ok := d.reg.WireID(sym); ok {
			return id.Uint64(), true
		}
	}
	return 0, false
}

// propBinding resolves (property ID, declaring-owner ID) for
// one property reference through the single Registry-owned
// member lookup (Pattern A parts search lives there now).
func (d *factDeriver) propBinding(owner sema.SymbolID, member string) (uint64, uint64, bool) {
	if d.reg == nil {
		return 0, 0, false
	}
	id, ownerID, ok := d.reg.PropBinding(owner, member)
	return id.Uint64(), ownerID.Uint64(), ok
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
// (sema.ResolveElementEnumValues owns the missing-key report
// for session; here an unresolvable request is a diag).
func DeriveFacts(files []*ir.File, reg *sema.Registry, al *alloc.Allocator, elements *sema.ElementEnumRecorder, resolved map[string]sema.ElementEnumValue) (map[string]*GraphFacts, *contract.Bag) {
	if reg != nil && al != nil && !reg.HasAllocator() {
		reg.AttachAllocator(al)
	}
	bag := &contract.Bag{}
	out := map[string]*GraphFacts{}
	for _, f := range files {
		if f == nil {
			continue
		}
		d := &factDeriver{reg: reg, al: al, facts: NewGraphFacts(), bag: bag}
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
			if g.Fields[i].Type != nil {
				d.recordTypeComponents(*g.Fields[i].Type)
			}
			d.walkExpr(g.Fields[i].Init)
		}
		for i := range g.Funcs {
			d.walkFunc(&g.Funcs[i])
		}
		for i := range g.Events {
			ev := &g.Events[i]
			for _, p := range ev.Params {
				d.recordTypeComponents(p.Type)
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
					d.recordTypeComponents(*fld.Type)
				}
				d.walkExpr(fld.Init)
			}
		case *ir.ComponentHeaderPayload:
			for _, fld := range pl.Fields {
				if fld.Type != nil {
					d.recordTypeComponents(*fld.Type)
				}
				d.walkExpr(fld.Init)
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
	for _, p := range fn.Params {
		d.recordTypeComponents(p.Type)
		d.walkExpr(p.Default)
	}
	if fn.Result != nil {
		d.recordTypeComponents(*fn.Result)
	}
	d.walkBlock(fn.Body)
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
			d.recordTypeComponents(*pl.Declared)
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
		d.recordTypeComponents(pl.Target)
	case *ir.GenericPostfixPayload:
		d.walkExpr(pl.Object)
		for _, a := range pl.Args {
			d.recordTypeComponents(a)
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

// recordTypeComponents folds a type-load target's named symbols
// into Components (V1 TypeLiteral.RecordComponents recursion):
// the symbol itself plus generic arguments (entity<T> view).
// Named types record their joined wire ID when one exists
// (builtin/editor parts keep stock identity in the dependency
// index; candidate-allocated IDs would never match), else the
// declared stamp. Enum-typed positions also register EnumItems
// (Phase 8 C6: stock lists enums used as types, editor-origin
// included, while bare value references do not register).
func (d *factDeriver) recordTypeComponents(t ir.TypeRef) {
	if p, ok := t.Payload.(*ir.NamedTypePayload); ok {
		if wid, ok := d.joinedNum(p.Symbol); ok {
			d.facts.Components[wid] = true
			if p.Symbol.Kind == sema.KindEnum {
				d.facts.Enums[wid] = true
			}
			return
		}
	}
	if t.IDs.HasDeclared && t.IDs.Declared != 0 {
		d.facts.Components[t.IDs.Declared.Uint64()] = true
		if p, ok := t.Payload.(*ir.NamedTypePayload); ok && p.Symbol.Kind == sema.KindEnum {
			d.facts.Enums[t.IDs.Declared.Uint64()] = true
		}
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok {
		for _, a := range gp.Args {
			d.recordTypeComponents(a)
		}
	}
}

// joinedNum resolves a declaration identity to its joined
// stock wire ID when one exists, else its allocated ID.
func (d *factDeriver) joinedNum(sym sema.SymbolID) (uint64, bool) {
	if d.reg != nil {
		if id, ok := d.reg.WireID(sym); ok {
			return id.Uint64(), true
		}
	}
	return d.symbolNum(sym)
}

// recordRef folds one expression's resolved Ref into facts.
// Only the three payload families V1 recorded at bind points
// contribute; everything else (locals, calls, graph fields,
// tuple fields, vector axes) is dependency-free by construction.
func (d *factDeriver) recordRef(e *ir.Expr) {
	switch p := e.Ref.Payload.(type) {
	case *sema.PropertyRefPayload:
		propNum, ownerNum, ok := d.propBinding(p.Owner, p.Member)
		if !ok {
			d.diag(RuleAssemblyMissingID, "property %s.%s has no allocated ID", p.Owner.Name, p.Member)
			return
		}
		// Only allocator-owned props register as partial
		// (Phase 8 C6 harvests: stock PartialPropItems hold
		// exclusively IDs above IDFloor; editor/native props
		// keep stock local IDs — negative or small — and
		// never register).
		if int64(propNum) > int64(dialect.IDFloor) {
			d.facts.Properties[BoundProperty{Owner: ownerNum, ID: propNum}] = true
		}
	case *sema.EventValueRefPayload:
		if num, ok := d.symbolNum(p.Target); ok {
			d.facts.Events[num] = true
		} else {
			d.diag(RuleAssemblyMissingID, "event %s has no allocated ID", p.Target.Name)
		}
	case *sema.EnumValueRefPayload:
		// Value references register the enum and (bare-type
		// loads, V1 RecordGraphEnum) the component side.
		// Editor enums register only with an allocated-range
		// joined ID: EResKeyEffect (741421) is in stock
		// manifests, EResCSV (negative snapshot ID) is not
		// (Phase 8 C6 harvests).
		if p.Enum.Origin == sema.OriginEditor {
			wid, ok := d.reg.WireID(p.Enum)
			if !ok || int64(wid) <= int64(dialect.IDFloor) {
				return
			}
			d.facts.Enums[wid.Uint64()] = true
			d.facts.Components[wid.Uint64()] = true
			return
		}
		if num, ok := d.symbolNum(p.Enum); ok {
			d.facts.Enums[num] = true
			d.facts.Components[num] = true
		} else {
			d.diag(RuleAssemblyMissingID, "enum %s has no allocated ID", p.Enum.Name)
		}
	}
}
