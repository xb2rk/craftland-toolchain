package lower

import (
	"context"
	"strings"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/sema"
)

// Diagnostic rules emitted by lower. Declared beside the
// package that emits them (contract.RuleID stays Phase 1-2
// vocabulary).
const (
	RuleLowerMissingEntry  contract.RuleID = "lower.missing_entry"
	RuleLowerMissingRef    contract.RuleID = "lower.missing_ref"
	RuleLowerUnexpectedRef contract.RuleID = "lower.unexpected_ref"
	RuleLowerMissingType   contract.RuleID = "lower.missing_type"
	RuleLowerTypeMissing   contract.RuleID = "lower.type_missing"
	RuleLowerTypeIDMissing contract.RuleID = "lower.type_id_missing"
	RuleLowerFrameMismatch contract.RuleID = "lower.frame_mismatch"
	RuleLowerUnsupported   contract.RuleID = "lower.unsupported"
	RuleLowerNilInput      contract.RuleID = "lower.nil_input"
)

// RuleID is lower diagnostic vocabulary shorthand.
type RuleID = contract.RuleID

type identityKey struct {
	kind   sema.Kind
	module string
	origin sema.Origin
	owner  string
	name   string
}

type lowerer struct {
	reg   *sema.Registry
	res   *sema.CheckResult
	al    *alloc.Allocator
	bag   *contract.Bag
	file  *ast.File
	mod   sema.Module
	frame *frame

	bySymbol map[sema.SymbolID]ast.Node
	byIdent  map[identityKey]sema.SymbolID
}

// LowerProject lowers every file through the checker's
// verdicts. al must be frozen (symbol phase + derived interning
// complete); lookups that miss are diagnostics recorded in the
// returned Bag, never allocations.
//
// Files lower in parallel (Phase 9.3 seam promoted): each file
// gets its own lowerer and Bag, sharing only read-only indexes
// (bySymbol/byIdent built once here; reg/res/al are read-only
// after freeze). Results and diagnostics merge back in input
// order, so output is byte-identical for any worker count.
func LowerProject(files []*ast.File, res *sema.CheckResult, reg *sema.Registry, al *alloc.Allocator, workers int) ([]*ir.File, *contract.Bag) {
	bag := &contract.Bag{}
	if res == nil || reg == nil || al == nil {
		bag.Errorf(RuleLowerNilInput, contract.PhaseLower, contract.Span{}, "lower: nil check result, registry, or allocator")
		return nil, bag
	}
	bySymbol := map[sema.SymbolID]ast.Node{}
	byIdent := map[identityKey]sema.SymbolID{}
	for _, sym := range reg.Symbols() {
		bySymbol[sym.ID] = sym.Decl
		mod := moduleOfID(sym.ID)
		key := identityKey{kind: sym.ID.Kind, module: mod.Path, origin: mod.Origin, owner: sym.ID.Owner, name: sym.ID.Name}
		if _, exists := byIdent[key]; !exists {
			byIdent[key] = sym.ID
		}
	}
	slots := make([]*ir.File, len(files))
	bags := make([]*contract.Bag, len(files))
	parallel.ForContext(context.Background(), parallel.Effective(workers), len(files), func(_, i int) {
		f := files[i]
		if f == nil {
			return
		}
		l := &lowerer{
			reg: reg, res: res, al: al, bag: &contract.Bag{},
			bySymbol: bySymbol, byIdent: byIdent,
		}
		slots[i] = l.fileDecl(f)
		bags[i] = l.bag
	})
	var out []*ir.File
	for i := range files {
		if b := bags[i]; b != nil {
			for _, d := range b.Items() {
				bag.Add(d)
			}
		}
		if slots[i] != nil {
			out = append(out, slots[i])
		}
	}
	return out, bag
}

func moduleOfID(id sema.SymbolID) sema.Module {
	return sema.Module{Origin: id.Origin, Path: id.Module}
}

func (l *lowerer) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	l.bag.Errorf(rule, contract.PhaseLower, span, format, args...)
}

func (l *lowerer) findSymbol(kind sema.Kind, owner, name string) (sema.SymbolID, bool) {
	key := identityKey{kind: kind, module: l.mod.Path, origin: l.mod.Origin, owner: owner, name: name}
	if id, ok := l.byIdent[key]; ok {
		return id, true
	}
	// Fall back to any origin with the same path (editor tier
	// mirrors project paths in hermetic generations), in
	// registry index order — never map iteration.
	for _, sym := range l.reg.Symbols() {
		id := sym.ID
		if id.Kind == kind && id.Module == l.mod.Path && id.Owner == owner && id.Name == name {
			return id, true
		}
	}
	return sema.SymbolID{}, false
}

// numericFor returns the allocated numeric ID for a symbol in
// its allocation space, when one was issued.
func (l *lowerer) numericFor(id sema.SymbolID) (dialect.ID, bool) {
	space, ok := sema.SpaceForKind(id.Kind)
	if !ok {
		return 0, false
	}
	v, ok := l.al.IDFor(space, id.String())
	return v, ok && v != 0
}

func (l *lowerer) fileDecl(f *ast.File) *ir.File {
	l.file = f
	l.mod = l.reg.SourceModule(f.Path)
	out := &ir.File{
		Path:   f.Path,
		FileID: f.FileID,
		Kind:   mapFileKind(f.Kind),
		Span:   f.Span_,
	}
	if f.Graph != nil {
		out.Graph = l.graph(f.Graph)
		return out
	}
	for _, d := range f.HeaderDecls {
		if h, ok := l.header(d); ok {
			out.Headers = append(out.Headers, h)
		}
	}
	return out
}

func mapFileKind(k ast.FileKind) ir.FileKind {
	if k == ast.HeaderFileKind {
		return ir.HeaderFileKind
	}
	return ir.GraphFileKind
}

func (l *lowerer) graph(g *ast.GraphDecl) *ir.Graph {
	out := &ir.Graph{
		Name:           g.Name,
		Static:         g.Static,
		PlatformClient: sema.PlatformFromDecorators(g.Decorators) == sema.PlatformClient,
		Module:         l.mod.Path,
		Span:           g.Span_,
	}
	if id, ok := l.findSymbol(sema.KindGraph, "", g.Name); ok {
		// Graph numeric IDs live in the registration-string
		// space owned by assembly (Task 5); symbols are not
		// allocated here, so HasSymbol stays false.
		_ = id
	}
	for _, d := range g.Body {
		switch m := d.(type) {
		case *ast.FieldDecl:
			out.Fields = append(out.Fields, l.field(m))
		case *ast.FuncDecl:
			out.Funcs = append(out.Funcs, l.funcDecl(m))
		case *ast.EventListenerDecl:
			out.Events = append(out.Events, l.eventListener(m))
		default:
			l.diag(RuleLowerUnsupported, d.Span(), "unhandled graph member %T", d)
		}
	}
	return out
}

// field lowers one field declaration. The IR type is present
// only when declared in source; inferred fields carry nil and
// their Init's lowered type (see ir.Field doc).
func (l *lowerer) field(fd *ast.FieldDecl) ir.Field {
	out := ir.Field{Name: fd.Name, NameSpan: fd.NameSpan, Span: fd.Span_}
	for _, dec := range fd.Decorators {
		if dec.Kind == ast.DecoratorReadOnly {
			out.ReadOnly = true
		}
	}
	if fd.Type != nil {
		t := l.convertBySpan(*fd.Type)
		out.Type = &t
	}
	if fd.Init != nil {
		saved := l.frame
		l.frame = nil
		out.Init = l.expr(fd.Init)
		l.frame = saved
	}
	return out
}

// sigOf returns the resolved signature for a decl node,
// falling back to span-map types from the AST signature when
// the decl's file was not part of the checked set (builtin
// header decls in hermetic generations).
func (l *lowerer) sigOf(node ast.Node, sig ast.Signature, async bool) sema.ResolvedSig {
	if s, ok := l.res.Sigs[node]; ok {
		return s
	}
	out := sema.ResolvedSig{Async: async}
	for _, p := range sig.Params {
		rp := sema.ResolvedParam{Name: p.Name, NameSpan: p.NameSpan, Out: p.Out}
		if h, ok := l.res.TypesBySpan[p.Type.Span()]; ok {
			rp.Type, rp.HasType = h, true
		}
		out.Params = append(out.Params, rp)
	}
	if sig.Result != nil {
		if h, ok := l.res.TypesBySpan[sig.Result.Span()]; ok {
			out.Result, out.HasResult = h, true
		}
	}
	return out
}

// paramsFromSig builds IR params from a resolved signature
// zipped with its AST signature (names, spans, defaults).
// Slots are assigned when frame is non-nil (executable funcs);
// header signatures pass nil and keep Slot=-1.
func (l *lowerer) paramsFromSig(rs sema.ResolvedSig, asig ast.Signature) []ir.Param {
	var out []ir.Param
	for i, ap := range asig.Params {
		p := ir.Param{Name: ap.Name, NameSpan: ap.NameSpan, Out: ap.Out, Slot: -1, Span: ap.Span_}
		if i < len(rs.Params) && rs.Params[i].HasType {
			p.Type = l.convertType(rs.Params[i].Type, ap.Type.Span())
		} else {
			p.Type = l.convertBySpan(ap.Type)
		}
		if l.frame != nil && ap.Name != "" {
			p.Slot = l.frame.declare(ap.Name)
		}
		out = append(out, p)
	}
	return out
}

func (l *lowerer) resultFromSig(rs sema.ResolvedSig, asig ast.Signature, span contract.Span) *ir.TypeRef {
	if !rs.HasResult {
		return nil
	}
	t := l.convertType(rs.Result, span)
	return &t
}

func (l *lowerer) funcDecl(fn *ast.FuncDecl) ir.Func {
	rs := l.sigOf(fn, fn.Sig, fn.Async)
	saved := l.frame
	l.frame = newFrame()
	params := l.paramsFromSig(rs, fn.Sig)
	// Defaults lower after params declare (basic literals;
	// frame order among params is already fixed).
	for i, ap := range fn.Sig.Params {
		if ap.Default != nil && i < len(params) {
			params[i].Default = l.expr(ap.Default)
		}
	}
	out := ir.Func{
		Name: fn.Name, NameSpan: fn.NameSpan, Async: fn.Async,
		Params: params, Result: l.resultFromSig(rs, fn.Sig, fn.Span_), Span: fn.Span_,
	}
	if fn.Body != nil {
		out.Body = l.block(fn.Body)
	}
	l.frame = saved
	return out
}

func (l *lowerer) eventListener(ev *ast.EventListenerDecl) ir.EventListener {
	out := ir.EventListener{
		Segments: append([]string(nil), ev.Segments...),
		NameSpan: ev.NameSpan,
		Span:     ev.Span_,
	}
	if len(ev.Segments) > 0 {
		out.Name = ev.Segments[len(ev.Segments)-1]
	}
	// Listener→header binding is a checker verdict on the
	// listener node (V1 listenerID order); lower only joins
	// the target's allocated/stock wire ID. No verdict means
	// no visible header: emit falls back to the mirror table.
	if rv, ok := l.res.ByNode[ev]; ok && rv.HasRef && rv.Ref.Kind == sema.RefEventValue {
		if p, ok2 := rv.Ref.Payload.(*sema.EventValueRefPayload); ok2 {
			if v, ok3 := l.numericFor(p.Target); ok3 {
				out.EventID, out.HasEventID = v, true
			} else if v, ok3 := l.reg.WireID(p.Target); ok3 {
				out.EventID, out.HasEventID = v, true
			}
		}
	}
	if !out.HasEventID {
		// D3: the bare-name mirror fallback moved from emit's
		// emitEventRule to this stamp site (joined segments,
		// then last segment), so emit never re-resolves.
		if v, ok := l.reg.EventIDByName(strings.Join(ev.Segments, ".")); ok {
			out.EventID, out.HasEventID = v, true
		} else if len(ev.Segments) > 1 {
			if v, ok := l.reg.EventIDByName(ev.Segments[len(ev.Segments)-1]); ok {
				out.EventID, out.HasEventID = v, true
			}
		}
	}
	saved := l.frame
	l.frame = newFrame()
	for _, p := range ev.Params {
		prm := ir.Param{Name: p.Name, NameSpan: p.NameSpan, Type: l.convertBySpan(p.Type), Slot: -1, Span: p.Span_}
		if p.Name != "" {
			prm.Slot = l.frame.declare(p.Name)
		}
		out.Params = append(out.Params, prm)
	}
	if ev.Body != nil {
		out.Body = l.block(ev.Body)
	}
	l.frame = saved
	return out
}

// headerCtx is the per-declaration input of the header row
// table: each Try type-asserts ctx.d to its own ast decl type
// and, on a match, fills ctx.out (kind, name, allocated symbol
// ID, sealed payload) exactly as the former switch did.
type headerCtx struct {
	l   *lowerer
	d   ast.Decl
	out *ir.HeaderDecl
}

// headerRows is lower's decl-kind handler table, keyed by
// dialect.HeaderKind (Phase 8R Inc9 via contract.KeyedTable).
// Rows match disjoint ast types, so order is provenance, not
// priority.
var headerRows = []contract.KeyedRow[ir.HeaderKind, headerCtx, bool]{
	{Key: ir.HeaderTuple, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-tuple", Why: "tuple decl lowers to HeaderTuple with field payload", Source: "GRAMMAR §4 decl *ast.TupleDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.TupleDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderTuple, h.Name.Type.Name, sema.KindTuple)
			p := &ir.TupleHeaderPayload{}
			for i := range h.Fields {
				p.Fields = append(p.Fields, l.field(&h.Fields[i]))
			}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderComponent, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-component", Why: "component decl lowers to HeaderComponent incl [combine] bases", Source: "GRAMMAR §4 decl *ast.ComponentDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.ComponentDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderComponent, h.Name.Type.Name, sema.KindComponent)
			p := &ir.ComponentHeaderPayload{Modifier: h.Modifier}
			for _, dec := range h.Decorators {
				if dec.Kind == ast.DecoratorCombine {
					for _, bt := range dec.Types {
						p.Bases = append(p.Bases, l.convertBySpan(bt))
					}
				}
			}
			for i := range h.Fields {
				p.Fields = append(p.Fields, l.field(&h.Fields[i]))
			}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderEnum, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-enum", Why: "enum decl lowers to HeaderEnum with member values", Source: "GRAMMAR §4 decl *ast.EnumDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EnumDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderEnum, h.Name.Type.Name, sema.KindEnum)
			p := &ir.EnumHeaderPayload{}
			if car, ok := l.reg.ScalarCarrier(sema.NamedType(ctx.out.Symbol)); ok {
				p.ElemCarrier = car
			}
			for _, m := range h.Members {
				em := ir.EnumMemberIR{Name: m.Name, Span: m.Span_}
				if m.Value != nil {
					saved := l.frame
					l.frame = nil
					em.Value = l.expr(m.Value)
					l.frame = saved
				}
				p.Members = append(p.Members, em)
			}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderDefine, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-define", Why: "define decl lowers to HeaderDefine with domain type", Source: "GRAMMAR §4 decl *ast.DefineTypeDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineTypeDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderDefine, h.Name.Name, sema.KindType)
			p := &ir.DefineHeaderPayload{}
			if h.Domain != nil {
				p.Domain = l.convertBySpanPtr(h.Domain)
			}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderFuncPoint, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-funcpoint", Why: "funcpoint decl lowers to HeaderFuncPoint with resolved signature", Source: "GRAMMAR §4 decl *ast.DefineFuncPointDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineFuncPointDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderFuncPoint, h.Name.Name, sema.KindFuncPoint)
			rs := l.sigOf(h, h.Sig, h.Async)
			p := &ir.FuncPointHeaderPayload{Func: l.funcTypeRef(rs, h.Sig, h.Span_)}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderAlias, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-alias", Why: "alias decl lowers to HeaderAlias with converted alias type", Source: "GRAMMAR §4 decl *ast.AliasDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.AliasDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderAlias, h.Name, sema.KindAlias)
			ctx.out.Payload = &ir.AliasHeaderPayload{Type: l.convertAlias(h.Type, l.file.Path+"#"+h.Name)}
			return true, true
		}}},
	{Key: ir.HeaderFunc, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-func", Why: "func header lowers to HeaderFunc signature (no body)", Source: "GRAMMAR §4 decl *ast.FuncHeaderDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.FuncHeaderDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderFunc, h.Name, sema.KindFunc)
			rs := l.sigOf(h, h.Sig, h.Async)
			fn := &ir.Func{Name: h.Name, NameSpan: h.NameSpan, Async: h.Async, Span: h.Span_}
			fn.Params = l.paramsFromSig(rs, h.Sig)
			fn.Result = l.resultFromSig(rs, h.Sig, h.Span_)
			ctx.out.Payload = &ir.FuncHeaderPayload{Func: fn}
			return true, true
		}}},
	{Key: ir.HeaderEvent, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-event", Why: "event header lowers to HeaderEvent params", Source: "GRAMMAR §4 decl *ast.EventHeaderDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EventHeaderDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderEvent, h.Name, sema.KindEvent)
			p := &ir.EventHeaderPayload{}
			for _, prm := range h.Params {
				p.Params = append(p.Params, ir.Param{
					Name: prm.Name, NameSpan: prm.NameSpan,
					Type: l.convertBySpan(prm.Type), Slot: -1, Span: prm.Span_,
				})
			}
			ctx.out.Payload = p
			return true, true
		}}},
	{Key: ir.HeaderDeclareGraph, Row: contract.Row[headerCtx, bool]{
		Rule: contract.Rule{ID: "lower-header-declaregraph", Why: "declare graph lowers to HeaderDeclareGraph with prop/func members", Source: "GRAMMAR §4 decl *ast.DeclareGraphDecl"},
		Try: func(ctx headerCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DeclareGraphDecl)
			if !ok {
				return false, false
			}
			l := ctx.l
			l.markHeader(ctx.out, ir.HeaderDeclareGraph, h.Name, sema.KindGraph)
			g := &ir.Graph{Name: h.Name, Static: h.Static, Module: l.mod.Path, Span: h.Span_}
			for _, m := range h.Body {
				switch mm := m.(type) {
				case *ast.DeclarePropDecl:
					f := ir.Field{Name: mm.Name, NameSpan: mm.NameSpan, Span: mm.Span_}
					t := l.convertBySpan(mm.Type)
					f.Type = &t
					g.Fields = append(g.Fields, f)
				case *ast.DeclareFuncDecl:
					rs := l.sigOf(mm, mm.Sig, mm.Async)
					fn := ir.Func{Name: mm.Name, NameSpan: mm.NameSpan, Async: mm.Async, Span: mm.Span_}
					fn.Params = l.paramsFromSig(rs, mm.Sig)
					fn.Result = l.resultFromSig(rs, mm.Sig, mm.Span_)
					g.Funcs = append(g.Funcs, fn)
				default:
					l.diag(RuleLowerUnsupported, m.Span(), "unsupported declare member %T", m)
				}
			}
			ctx.out.Payload = &ir.DeclareGraphHeaderPayload{Graph: g}
			return true, true
		}}},
}

// headerTable is the keyed form of headerRows.
var headerTable = contract.NewKeyedTable(headerRows)

// HeaderKinds lists the ir.HeaderKind values lower's header
// table handles, in table order. Archguard proves this equal
// to ir.AllHeaderKinds (Phase 8R Inc3/Inc9 exhaustiveness).
func HeaderKinds() []ir.HeaderKind {
	return headerTable.Keys()
}

func (l *lowerer) markHeader(out *ir.HeaderDecl, kind ir.HeaderKind, name string, symKind sema.Kind) {
	out.Kind = kind
	out.Name = name
	if id, ok := l.findSymbol(symKind, "", name); ok {
		out.Symbol = id
		if v, ok2 := l.numericFor(id); ok2 {
			out.SymbolID, out.HasSymbol = v, true
		}
	}
}

// stampHeaderPropIDs fills the D3 PropID stamps of tuple and
// component header fields from the single PropBinding owner.
// Fields whose owner identity or binding is absent stay
// unstamped; emit diagnoses them at encode time.
func (l *lowerer) stampHeaderPropIDs(h *ir.HeaderDecl) {
	if !h.HasSymbol || h.Symbol.Name == "" {
		return
	}
	var fields []ir.Field
	switch pl := h.Payload.(type) {
	case *ir.TupleHeaderPayload:
		fields = pl.Fields
	case *ir.ComponentHeaderPayload:
		fields = pl.Fields
	default:
		return
	}
	for i := range fields {
		if pid, _, ok := l.reg.PropBinding(h.Symbol, fields[i].Name); ok {
			fields[i].PropID, fields[i].HasPropID = pid, true
		}
	}
}

func (l *lowerer) header(d ast.Decl) (ir.HeaderDecl, bool) {
	out := ir.HeaderDecl{Span: d.Span()}
	ctx := headerCtx{l: l, d: d, out: &out}
	if kind, ok := ast.DeclKindOf(d); ok {
		if _, _, handled := headerTable.Run(kind, ctx); handled {
			l.stampHeaderPropIDs(&out)
			return out, true
		}
	}
	l.diag(RuleLowerUnsupported, d.Span(), "unsupported header decl %T", d)
	return out, false
}

func (l *lowerer) funcTypeRef(rs sema.ResolvedSig, asig ast.Signature, span contract.Span) *ir.FuncTypeRef {
	ft := &ir.FuncTypeRef{Async: rs.Async}
	for i, ap := range asig.Params {
		p := ir.Param{Name: ap.Name, NameSpan: ap.NameSpan, Out: ap.Out, Slot: -1, Span: ap.Span_}
		if i < len(rs.Params) && rs.Params[i].HasType {
			p.Type = l.convertType(rs.Params[i].Type, ap.Type.Span())
		} else {
			p.Type = l.convertBySpan(ap.Type)
		}
		ft.Sig.Params = append(ft.Sig.Params, p)
	}
	if rs.HasResult {
		rt := l.convertType(rs.Result, span)
		ft.Sig.Result = &rt
	}
	return ft
}
