package lower

import (
	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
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
func LowerProject(files []*ast.File, res *sema.CheckResult, reg *sema.Registry, al *alloc.Allocator) ([]*ir.File, *contract.Bag) {
	bag := &contract.Bag{}
	if res == nil || reg == nil || al == nil {
		bag.Errorf(RuleLowerNilInput, contract.PhaseLower, contract.Span{}, "lower: nil check result, registry, or allocator")
		return nil, bag
	}
	l := &lowerer{
		reg: reg, res: res, al: al, bag: bag,
		bySymbol: map[sema.SymbolID]ast.Node{},
		byIdent:  map[identityKey]sema.SymbolID{},
	}
	for _, sym := range reg.Symbols() {
		l.bySymbol[sym.ID] = sym.Decl
		mod := moduleOfID(sym.ID)
		key := identityKey{kind: sym.ID.Kind, module: mod.Path, origin: mod.Origin, owner: sym.ID.Owner, name: sym.ID.Name}
		if _, exists := l.byIdent[key]; !exists {
			l.byIdent[key] = sym.ID
		}
	}
	var out []*ir.File
	for _, f := range files {
		if f == nil {
			continue
		}
		out = append(out, l.fileDecl(f))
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
func (l *lowerer) numericFor(id sema.SymbolID) (uint64, bool) {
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
	if id, ok := l.findEventSymbol(out.Name); ok {
		if v, ok2 := l.numericFor(id); ok2 {
			out.EventID, out.HasEventID = v, true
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

// findEventSymbol locates the event header identity for a
// listener name: same module first, then any origin (builtin
// listener signatures live in mirror modules).
func (l *lowerer) findEventSymbol(name string) (sema.SymbolID, bool) {
	if id, ok := l.findSymbol(sema.KindEvent, "", name); ok {
		return id, true
	}
	for _, sym := range l.reg.Symbols() {
		if sym.ID.Kind == sema.KindEvent && sym.ID.Name == name {
			return sym.ID, true
		}
	}
	return sema.SymbolID{}, false
}

func (l *lowerer) header(d ast.Decl) (ir.HeaderDecl, bool) {
	out := ir.HeaderDecl{Span: d.Span()}
	mark := func(kind ir.HeaderKind, name string, symKind sema.Kind) {
		out.Kind = kind
		out.Name = name
		if id, ok := l.findSymbol(symKind, "", name); ok {
			if v, ok2 := l.numericFor(id); ok2 {
				out.SymbolID, out.HasSymbol = v, true
			}
		}
	}
	switch h := d.(type) {
	case *ast.TupleDecl:
		mark(ir.HeaderTuple, h.Name.Type.Name, sema.KindTuple)
		p := &ir.TupleHeaderPayload{}
		for i := range h.Fields {
			p.Fields = append(p.Fields, l.field(&h.Fields[i]))
		}
		out.Payload = p
	case *ast.ComponentDecl:
		mark(ir.HeaderComponent, h.Name.Type.Name, sema.KindComponent)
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
		out.Payload = p
	case *ast.EnumDecl:
		mark(ir.HeaderEnum, h.Name.Type.Name, sema.KindEnum)
		p := &ir.EnumHeaderPayload{}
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
		out.Payload = p
	case *ast.DefineTypeDecl:
		mark(ir.HeaderDefine, h.Name.Name, sema.KindType)
		p := &ir.DefineHeaderPayload{}
		if h.Domain != nil {
			p.Domain = l.convertBySpanPtr(h.Domain)
		}
		out.Payload = p
	case *ast.DefineFuncPointDecl:
		mark(ir.HeaderFuncPoint, h.Name.Name, sema.KindFuncPoint)
		rs := l.sigOf(h, h.Sig, h.Async)
		p := &ir.FuncPointHeaderPayload{Func: l.funcTypeRef(rs, h.Sig, h.Span_)}
		out.Payload = p
	case *ast.AliasDecl:
		mark(ir.HeaderAlias, h.Name, sema.KindAlias)
		out.Payload = &ir.AliasHeaderPayload{Type: l.convertAlias(h.Type)}
	case *ast.FuncHeaderDecl:
		mark(ir.HeaderFunc, h.Name, sema.KindFunc)
		rs := l.sigOf(h, h.Sig, h.Async)
		fn := &ir.Func{Name: h.Name, NameSpan: h.NameSpan, Async: h.Async, Span: h.Span_}
		fn.Params = l.paramsFromSig(rs, h.Sig)
		fn.Result = l.resultFromSig(rs, h.Sig, h.Span_)
		out.Payload = &ir.FuncHeaderPayload{Func: fn}
	case *ast.EventHeaderDecl:
		mark(ir.HeaderEvent, h.Name, sema.KindEvent)
		p := &ir.EventHeaderPayload{}
		for _, prm := range h.Params {
			p.Params = append(p.Params, ir.Param{
				Name: prm.Name, NameSpan: prm.NameSpan,
				Type: l.convertBySpan(prm.Type), Slot: -1, Span: prm.Span_,
			})
		}
		out.Payload = p
	case *ast.DeclareGraphDecl:
		mark(ir.HeaderDeclareGraph, h.Name, sema.KindGraph)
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
		out.Payload = &ir.DeclareGraphHeaderPayload{Graph: g}
	default:
		l.diag(RuleLowerUnsupported, d.Span(), "unsupported header decl %T", d)
		return out, false
	}
	return out, true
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
