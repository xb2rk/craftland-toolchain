package sema

import (
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
)

// Diagnostic rules emitted by the checker. Declared here beside
// the checker that emits them (contract.RuleID stays Phase 1-2
// vocabulary); parity maps these to stock error codes later.
const (
	RuleSemaUnresolvedName    contract.RuleID = "sema.unresolved_name"
	RuleSemaAmbiguousName     contract.RuleID = "sema.ambiguous_name"
	RuleSemaTypeUnknown       contract.RuleID = "sema.type_unknown"
	RuleSemaAssignMismatch    contract.RuleID = "sema.assign_mismatch"
	RuleSemaReturnMismatch    contract.RuleID = "sema.return_mismatch"
	RuleSemaConditionInvalid  contract.RuleID = "sema.condition_invalid"
	RuleSemaOperandInvalid    contract.RuleID = "sema.operand_invalid"
	RuleSemaJumpOutsideLoop   contract.RuleID = "sema.jump_outside_loop"
	RuleSemaSwitchUnsupported contract.RuleID = "sema.switch_unsupported"
	RuleSemaCallNone          contract.RuleID = "sema.call_none"
	RuleSemaCallAmbiguous     contract.RuleID = "sema.call_ambiguous"
	RuleSemaCallMode          contract.RuleID = "sema.call_mode"
	RuleSemaOutArg            contract.RuleID = "sema.out_arg"
	RuleSemaPlatform          contract.RuleID = "sema.platform"
	RuleSemaImport            contract.RuleID = "sema.import"
	RuleSemaUnhandled         contract.RuleID = "sema.unhandled"
)

// RuleID is checker diagnostic vocabulary shorthand.
type RuleID = contract.RuleID

// Resolved is the checker's verdict for one AST node: the Ref
// lower copies into IR (when the node kind carries one), the
// resolved type, and the two statement-level facts lower/emit
// need that are not name resolutions (indexed-compound temp
// capture, synthesized for-index step). Structural nodes carry
// Type only and must have HasRef=false; value nodes whose kind
// requires a Ref are HasRef=true. Lower fails closed on any
// node violating that split.
type Resolved struct {
	Ref          Ref
	HasRef       bool
	Type         TypeHandle
	HasType      bool
	TempCapture  bool
	StepDelta    int64
	HasStepDelta bool
}

// ResolvedParam is one resolved signature parameter.
type ResolvedParam struct {
	Name       string
	NameSpan   contract.Span
	Type       TypeHandle
	HasType    bool
	Out        bool
	HasDefault bool
	Default    *Resolved
}

// ResolvedSig is one resolved signature (func decl, header
// func, anon func, declare func). Lower renders it into IR
// without re-resolving any spelling.
type ResolvedSig struct {
	Async     bool
	Params    []ResolvedParam
	Result    TypeHandle
	HasResult bool
}

// ResolvedField is one field declaration's resolved type:
// declared, or inferred from its initializer during the graph
// pre-pass (V1 bindGraphFields order).
type ResolvedField struct {
	Type    TypeHandle
	HasType bool
}

// CheckResult is the immutable output of CheckProgram. ByNode
// is keyed by AST node pointer identity (parser nodes are
// distinct allocations); Sigs/Fields are keyed by the decl
// nodes that own signatures and field declarations, because
// DomainType values are neither hashable nor pointer-stable.
type CheckResult struct {
	ByNode   map[ast.Node]Resolved
	Sigs     map[ast.Node]ResolvedSig
	Fields   map[*ast.FieldDecl]ResolvedField
	Diags    *contract.Bag
	Elements *ElementEnumRecorder
	// TypesBySpan records every type position the checker
	// resolved by its source span: DomainType values are not
	// pointer-stable keys, so body type positions (cast,
	// typeof, generic args, literal element types, var-decl
	// declared types) are keyed by span for lower to copy
	// without re-resolving spellings.
	TypesBySpan map[contract.Span]TypeHandle
}

type localVar struct {
	typ     TypeHandle
	hasType bool
}

type retCtx struct {
	result    TypeHandle
	hasResult bool
	async     bool
}

type checker struct {
	reg      *Registry
	gate     PlatformGate
	rec      *ElementEnumRecorder
	res      *CheckResult
	bag      *contract.Bag
	file     *ast.File
	mod      Module
	graph    *ast.GraphDecl
	graphID  SymbolID
	hasGraph bool
	fields   map[string]fieldInfo
	scopes   []map[string]localVar
	loops    *LoopState
	rets     []retCtx
	// outputs + deferOut implement V1 commitOutputs timing:
	// while deferOut > 0 (checking a control header), out-var
	// declarations queue instead of defining; endHeader commits
	// them into the current scope before the body is checked.
	outputs  *OutputBuffer
	deferOut int
	// graphs resolves cross-graph field types (declared, then
	// memoized on-demand inference via inferGraphField).
	graphs *GraphResolver
}

// CheckProgram walks already-parsed files once and records a
// Resolved verdict per node. It consumes the Phase 3 pure cores
// (cast/call/operators/control/collections/vector/tuple/graph
// refs/element-enums/platform) and owns only the traversal:
// scopes, expected-type propagation, candidate gathering, and
// member resolution. It never allocates IDs (alloc freeze is
// the session boundary) and never touches disk.
func CheckProgram(reg *Registry, files []*ast.File, gate PlatformGate) CheckResult {
	res := CheckResult{
		ByNode:      map[ast.Node]Resolved{},
		Sigs:        map[ast.Node]ResolvedSig{},
		Fields:      map[*ast.FieldDecl]ResolvedField{},
		Diags:       &contract.Bag{},
		Elements:    NewElementEnumRecorder(),
		TypesBySpan: map[contract.Span]TypeHandle{},
	}
	c := &checker{reg: reg, gate: gate, rec: res.Elements, res: &res, bag: res.Diags, loops: &LoopState{}, outputs: NewOutputBuffer()}
	c.graphs = NewGraphResolver(reg, c.inferGraphField)
	for _, f := range files {
		if f == nil {
			continue
		}
		c.checkFile(f)
	}
	c.recordUnwalkedSignatures()
	return res
}

// recordUnwalkedSignatures records verdicts for the parameter
// types and basic-literal defaults of builtin/editor header
// declarations. The checker walks project files only, but
// lower pads omitted trailing call defaults from stock header
// signatures (e.g. ColorRGB's `a int = 255`) and copies
// verdicts by span/node — lower/emit never resolve types
// themselves (archguard). Recording stays in the checker,
// which owns resolution; bodies of stock headers do not exist.
func (c *checker) recordUnwalkedSignatures() {
	saveMod := c.mod
	for i := range c.reg.symbols {
		s := &c.reg.symbols[i]
		if s.ID.Owner != "" || s.ID.Origin == OriginProject {
			continue
		}
		var sig ast.Signature
		switch d := s.Decl.(type) {
		case *ast.FuncHeaderDecl:
			sig = d.Sig
		case *ast.FuncDecl:
			sig = d.Sig
		case *ast.DeclareFuncDecl:
			sig = d.Sig
		default:
			continue
		}
		c.mod = moduleOf(s.ID)
		for _, prm := range sig.Params {
			h, ok := c.resolveType(prm.Type)
			if prm.Default != nil && ok {
				c.checkExprExpected(prm.Default, h)
			}
		}
	}
	c.mod = saveMod
}

func (c *checker) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	c.bag.Errorf(rule, contract.PhaseSema, span, format, args...)
}

func (c *checker) record(n ast.Node, r Resolved) {
	if n == nil {
		return
	}
	c.res.ByNode[n] = r
}

func (c *checker) lookupLocal(name string) (localVar, bool) {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if v, ok := c.scopes[i][name]; ok {
			return v, true
		}
	}
	return localVar{}, false
}

func (c *checker) localShadowed(name string) bool {
	_, ok := c.lookupLocal(name)
	return ok
}

func (c *checker) defineLocal(name string, typ TypeHandle, hasType bool) {
	if name == "" || len(c.scopes) == 0 {
		return
	}
	c.scopes[len(c.scopes)-1][name] = localVar{typ: typ, hasType: hasType}
}

// defineOutLocal declares one winning call's `out var` argument.
// Inside a control header (deferOut > 0) the declaration queues
// in the OutputBuffer and stays invisible until endHeader —
// V1 commitOutputs timing (bind/control.go) — so a header operand
// can never read its own output. Outside headers it defines
// immediately, which is the same commit point for a statement
// call (after the call binds, before the next statement).
func (c *checker) defineOutLocal(name string, typ TypeHandle, hasType bool) {
	if c.deferOut > 0 && c.outputs != nil && c.outputs.Queue(name, typ) {
		return
	}
	c.defineLocal(name, typ, hasType)
}

// beginHeader opens a deferral window for out-var declarations
// produced while checking one control header.
func (c *checker) beginHeader() { c.deferOut++ }

// commitOutputs flushes queued out-var declarations into the
// current scope. V1 binds successive operands with bindAfter,
// which exposes earlier operands' outputs to later ones
// (bindOperator's right operand, bindControl's read sequence);
// the checker mirrors that by committing between operands —
// see the BinaryExpr case in checkExprInner and the header
// sequences in checkFor/checkSwitch. Queued declarations stay
// invisible to the operand that produced them, exactly like
// V1's private overlay.
func (c *checker) commitOutputs() {
	if c.outputs == nil {
		return
	}
	for _, decl := range c.outputs.Commit() {
		c.defineLocal(decl.Name, decl.Type, decl.Type.Valid())
	}
}

// endHeader closes the window; at the outermost header it
// commits every remaining queued output into the current
// scope (the body scope chain sees them, exactly like V1
// declareTypedSlot running before bindBlock).
func (c *checker) endHeader() {
	c.deferOut--
	if c.deferOut > 0 {
		return
	}
	c.commitOutputs()
}

func (c *checker) pushScope() {
	c.scopes = append(c.scopes, map[string]localVar{})
}

func (c *checker) popScope() {
	c.scopes = c.scopes[:len(c.scopes)-1]
}

func (c *checker) checkFile(f *ast.File) {
	c.file = f
	c.mod = c.reg.SourceModule(f.Path)
	c.graph = nil
	c.hasGraph = false
	c.fields = nil
	for _, im := range c.reg.ImportsOf(c.mod) {
		if im.Module.Path == "" && im.Import != nil {
			c.diag(RuleSemaImport, im.Import.Span(), "unresolved import %s", im.Import.Path)
		}
	}
	if f.Graph != nil {
		c.checkGraph(f.Graph)
	}
	for _, d := range f.HeaderDecls {
		c.checkHeaderDecl(d)
	}
}

// graphSymbol finds the registry identity of a graph decl in
// the current module (index order is deterministic).
func (c *checker) graphSymbol(name string) (SymbolID, bool) {
	res := c.reg.Resolve(c.mod, c.mod.Origin, KindGraph, name, false)
	if res.Status == LookupFound {
		return res.Symbol.ID, true
	}
	return SymbolID{}, false
}

func (c *checker) checkGraph(g *ast.GraphDecl) {
	c.graph = g
	c.fields = map[string]fieldInfo{}
	// Platform context is the enclosing graph's decorator
	// platform (V1 bindGraph platform): call/property points
	// inside check against it. Restored on exit (graphs nest
	// only via on-demand field inference, which mirrors this).
	savedGate := c.gate
	if p := PlatformFromDecorators(g.Decorators); p != PlatformAny {
		c.gate.Context = p
	}
	defer func() { c.gate = savedGate }()
	if id, ok := c.graphSymbol(g.Name); ok {
		c.graphID = id
		c.hasGraph = true
	}
	c.pushScope()
	// Field pre-pass in source order: later fields may infer
	// from earlier ones, funcs see the complete field set.
	for _, d := range g.Body {
		if fd, ok := d.(*ast.FieldDecl); ok {
			c.checkFieldDecl(fd, true)
		}
	}
	c.popScope()
	for _, d := range g.Body {
		switch m := d.(type) {
		case *ast.FuncDecl:
			c.checkFuncDecl(m)
		case *ast.EventListenerDecl:
			c.checkEventListener(m)
		case *ast.FieldDecl:
			// done in pre-pass
		default:
			c.diag(RuleSemaUnhandled, d.Span(), "unhandled graph member %T", d)
		}
	}
}

// graphFieldType resolves a cross-graph field read through
// the GraphResolver (declared types first, then memoized
// on-demand inference; the main pass re-checks in source
// order, and Bag dedupe makes any repeated initializer
// diagnostic identical).
func (c *checker) graphFieldType(tgt GraphTarget, name string) (TypeHandle, bool) {
	return c.graphs.FieldType(tgt, name)
}

// inferGraphField is the GraphResolver's inference hook: it
// checks the owning graph's untyped field declaration in that
// graph's context and returns the inferred type. Memoization
// and cycle guards live in the resolver, not here.
func (c *checker) inferGraphField(tgt GraphTarget, name string) (TypeHandle, bool) {
	d, ok := c.reg.declOf(tgt.Graph).(*ast.GraphDecl)
	if !ok {
		return TypeHandle{}, false
	}
	var fd *ast.FieldDecl
	for i := range d.Body {
		if f, ok := d.Body[i].(*ast.FieldDecl); ok && f.Name == name {
			fd = f
			break
		}
	}
	if fd == nil {
		return TypeHandle{}, false
	}
	saveMod, saveGraph, saveID, saveHas, saveFields := c.mod, c.graph, c.graphID, c.hasGraph, c.fields
	saveGate := c.gate
	if p := PlatformFromDecorators(d.Decorators); p != PlatformAny {
		c.gate.Context = p
	}
	c.mod, c.graph, c.graphID, c.hasGraph = tgt.Module, d, tgt.Graph, true
	c.fields = map[string]fieldInfo{}
	for i := range d.Body {
		f, ok := d.Body[i].(*ast.FieldDecl)
		if !ok || f == fd || f.Type == nil {
			continue
		}
		if h, ok := c.reg.ResolveType(tgt.Module, *f.Type); ok {
			c.fields[f.Name] = fieldInfo{typ: h, hasType: true}
		}
	}
	c.pushScope()
	c.checkFieldDecl(fd, false)
	c.popScope()
	c.mod, c.graph, c.graphID, c.hasGraph, c.fields = saveMod, saveGraph, saveID, saveHas, saveFields
	c.gate = saveGate
	res := c.res.Fields[fd]
	return res.Type, res.HasType
}

// checkFieldDecl resolves one field's type (declared or
// inferred from its initializer) and records it in Fields and,
// for graph fields, the enclosing graph's field table.
func (c *checker) checkFieldDecl(fd *ast.FieldDecl, graphField bool) {
	var declared TypeHandle
	hasDeclared := false
	if fd.Type != nil {
		h, ok := c.resolveType(*fd.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, fd.Type.Span(), "unknown field type %s", fd.Type.Type.Name)
		} else {
			declared, hasDeclared = h, true
		}
	}
	var initT TypeHandle
	if fd.Init != nil {
		if hasDeclared {
			initT = c.checkExprExpected(fd.Init, declared)
		} else {
			initT = c.checkExpr(fd.Init)
		}
	}
	if hasDeclared && fd.Init != nil {
		if vv := c.valueOf(fd.Init); (vv.Type.Valid() || vv.Form.Kind == FormNil) &&
			!c.reg.CompatibleValue(declared, vv, AssignCompat(false)) {
			c.diag(RuleSemaAssignMismatch, fd.Init.Span(), "field %s initializer type mismatch", fd.Name)
		}
	}
	final := declared
	if !hasDeclared {
		final = initT
	}
	c.res.Fields[fd] = ResolvedField{Type: final, HasType: final.Valid()}
	if graphField && c.fields != nil {
		c.fields[fd.Name] = fieldInfo{typ: final, hasType: final.Valid()}
	}
}

func (c *checker) checkFuncDecl(fn *ast.FuncDecl) {
	sig := c.resolveSignature(fn.Sig, fn.Async)
	c.res.Sigs[fn] = sig
	c.pushScope()
	for _, p := range sig.Params {
		c.defineLocal(p.Name, p.Type, p.HasType)
	}
	// V1 bindFunctionBody: async context follows function signature.
	c.rets = append(c.rets, retCtx{result: sig.Result, hasResult: sig.HasResult, async: sig.Async})
	savedLoops := c.loops
	c.loops = &LoopState{}
	if fn.Body != nil {
		c.checkBlock(fn.Body)
	}
	c.loops = savedLoops
	c.rets = c.rets[:len(c.rets)-1]
	c.popScope()
}

func (c *checker) checkEventListener(ev *ast.EventListenerDecl) {
	// Params come from the listener's own declaration; the
	// matching event header (when present) supplies platform.
	platform := PlatformAny
	if c.graph != nil {
		platform = PlatformFromDecorators(c.graph.Decorators)
	}
	if hdr, ok := c.findEventHeader(ev); ok {
		platform = hdr.platform
		if hdr.hasTarget {
			// Listener→header binding verdict for lower
			// (V1 listenerID): lower copies the target and
			// joins its allocated/mirror ID, never resolving
			// the header itself.
			c.record(ev, Resolved{Ref: NewEventValueRef(hdr.target), HasRef: true})
		}
	}
	listenerName := ""
	if len(ev.Segments) > 0 {
		listenerName = ev.Segments[len(ev.Segments)-1]
	}
	if v := c.gate.Check(platform, PointListener, listenerName); v != nil {
		c.diag(RuleSemaPlatform, ev.NameSpan, "platform violation %s at listener", v.Code)
	}
	c.pushScope()
	for _, p := range ev.Params {
		h, ok := c.resolveType(p.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, p.Type.Span(), "unknown event param type %s", p.Type.Type.Name)
		}
		c.defineLocal(p.Name, h, ok)
	}
	// V1 bindFunctionBody(listener): event handler body is async context.
	c.rets = append(c.rets, retCtx{async: true})
	savedLoops := c.loops
	c.loops = &LoopState{}
	if ev.Body != nil {
		c.checkBlock(ev.Body)
	}
	c.loops = savedLoops
	c.rets = c.rets[:len(c.rets)-1]
	c.popScope()
}

type eventHeaderInfo struct {
	platform  Platform
	params    []ast.Param
	target    SymbolID
	hasTarget bool
}

// findEventHeader looks up the header declaring this listener's
// event (own module first, then builtin) for platform facts.
func (c *checker) findEventHeader(ev *ast.EventListenerDecl) (eventHeaderInfo, bool) {
	name := ""
	if len(ev.Segments) > 0 {
		name = ev.Segments[len(ev.Segments)-1]
	}
	qualifier := ""
	if len(ev.Segments) > 1 {
		qualifier = ev.Segments[0]
	}
	qualified := name
	if qualifier != "" {
		qualified = qualifier + "." + name
	}
	for _, origin := range [3]Origin{OriginProject, OriginBuiltin, OriginEditor} {
		res := c.reg.Resolve(c.mod, origin, KindEvent, qualified, origin != OriginProject)
		if res.Status != LookupFound {
			continue
		}
		if hd, ok := res.Symbol.Decl.(*ast.EventHeaderDecl); ok {
			return eventHeaderInfo{
				platform: PlatformFromDecorators(hd.Decorators), params: hd.Params,
				target: res.Symbol.ID, hasTarget: true,
			}, true
		}
		return eventHeaderInfo{target: res.Symbol.ID, hasTarget: true}, true
	}
	return eventHeaderInfo{}, false
}

// resolveSignature resolves every type position of a signature
// and checks default values. Defaults are checked with no
// frame (they are basic literals by grammar).
func (c *checker) resolveSignature(sig ast.Signature, async bool) ResolvedSig {
	out := ResolvedSig{Async: async}
	// GRAMMAR §4.7 + stock Error_NoReturnInAsyncFunc (lab
	// S017): an async func must not declare a result type;
	// results travel via out params instead.
	if async && sig.Result != nil {
		c.diag(RuleSemaReturnMismatch, sig.Result.Span(), "async func must not declare a result type")
	}
	for _, p := range sig.Params {
		rp := ResolvedParam{Name: p.Name, NameSpan: p.NameSpan, Out: p.Out}
		h, ok := c.resolveType(p.Type)
		if !ok {
			c.diag(RuleSemaTypeUnknown, p.Type.Span(), "unknown parameter type")
		} else {
			rp.Type, rp.HasType = h, true
		}
		if p.Default != nil {
			rp.HasDefault = true
			c.checkExpr(p.Default)
			if r, ok2 := c.res.ByNode[p.Default]; ok2 {
				rr := r
				rp.Default = &rr
			}
		}
		out.Params = append(out.Params, rp)
	}
	if sig.Result != nil {
		h, ok := c.resolveType(*sig.Result)
		if !ok {
			c.diag(RuleSemaTypeUnknown, sig.Result.Span(), "unknown result type")
		} else {
			out.Result, out.HasResult = h, true
		}
	}
	return out
}

func funcHandleFromSig(sig ResolvedSig) TypeHandle {
	return FuncType(sig.Async, func() []ParamType {
		var ps []ParamType
		for _, prm := range sig.Params {
			ps = append(ps, ParamType{Type: prm.Type, Out: prm.Out})
		}
		return ps
	}(), sig.Result, sig.HasResult)
}

// headerCheckCtx is the per-declaration input of sema's
// header-check row table (Phase 8R Inc3): each Try asserts
// ctx.d to its own ast decl type. Rows key on ast types, not
// ir.HeaderKind, because ir imports sema (Ref slot) — the
// correspondence is pinned by name (HeaderDeclKinds) and by
// archguard's count check against ir.AllHeaderKinds.
type headerCheckCtx struct {
	c *checker
	d ast.Decl
}

// headerCheckRow couples a GRAMMAR decl-kind name with its
// ordered rule row; Name is what HeaderDeclKinds publishes.
type headerCheckRow struct {
	Name string
	Row  contract.Row[headerCheckCtx, bool]
}

// headerCheckRows is sema's decl-kind handler table. Rows
// match disjoint ast types, so order is provenance, not
// priority.
// The trailing Graph row covers a graph decl in a header
// file, which lowers as a graph file, not a header kind.
var headerCheckRows = []headerCheckRow{
	{Name: "Func", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-func", Why: "func header resolves its signature", Source: "GRAMMAR §4 decl *ast.FuncHeaderDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.FuncHeaderDecl)
			if !ok {
				return false, false
			}
			ctx.c.res.Sigs[h] = ctx.c.resolveSignature(h.Sig, h.Async)
			return true, true
		}}},
	{Name: "Event", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-event", Why: "event header checks param domain types", Source: "GRAMMAR §4 decl *ast.EventHeaderDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EventHeaderDecl)
			if !ok {
				return false, false
			}
			for _, p := range h.Params {
				ctx.c.checkDomainType(p.Type)
			}
			return true, true
		}}},
	{Name: "Tuple", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-tuple", Why: "tuple decl checks name domain and fields", Source: "GRAMMAR §4 decl *ast.TupleDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.TupleDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			for i := range h.Fields {
				ctx.c.checkFieldDecl(&h.Fields[i], false)
			}
			return true, true
		}}},
	{Name: "Component", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-component", Why: "component decl checks name, [combine] bases, and fields", Source: "GRAMMAR §4 decl *ast.ComponentDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.ComponentDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			for _, dec := range h.Decorators {
				if dec.Kind == ast.DecoratorCombine {
					for _, bt := range dec.Types {
						ctx.c.checkDomainType(bt)
					}
				}
			}
			for i := range h.Fields {
				ctx.c.checkFieldDecl(&h.Fields[i], false)
			}
			return true, true
		}}},
	{Name: "Enum", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-enum", Why: "enum decl checks name domain and member values", Source: "GRAMMAR §4 decl *ast.EnumDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.EnumDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(h.Name)
			for _, m := range h.Members {
				if m.Value != nil {
					ctx.c.checkExpr(m.Value)
				}
			}
			return true, true
		}}},
	{Name: "Alias", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-alias", Why: "alias decl checks its alias expression", Source: "GRAMMAR §4 decl *ast.AliasDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.AliasDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkAliasExpr(h.Type)
			return true, true
		}}},
	{Name: "Define", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-define", Why: "define decl checks name and domain types", Source: "GRAMMAR §4 decl *ast.DefineTypeDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineTypeDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(ast.DomainType{Type: h.Name})
			if h.Domain != nil {
				ctx.c.checkDomainType(*h.Domain)
			}
			return true, true
		}}},
	{Name: "FuncPoint", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-funcpoint", Why: "funcpoint decl checks name and resolves signature", Source: "GRAMMAR §4 decl *ast.DefineFuncPointDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DefineFuncPointDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkDomainType(ast.DomainType{Type: h.Name})
			ctx.c.res.Sigs[h] = ctx.c.resolveSignature(h.Sig, h.Async)
			return true, true
		}}},
	{Name: "DeclareGraph", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-declaregraph", Why: "declare graph checks member types and signatures", Source: "GRAMMAR §4 decl *ast.DeclareGraphDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.DeclareGraphDecl)
			if !ok {
				return false, false
			}
			for _, m := range h.Body {
				switch mm := m.(type) {
				case *ast.DeclarePropDecl:
					ctx.c.checkDomainType(mm.Type)
				case *ast.DeclareFuncDecl:
					ctx.c.res.Sigs[mm] = ctx.c.resolveSignature(mm.Sig, mm.Async)
				default:
					ctx.c.diag(RuleSemaUnhandled, m.Span(), "unhandled declare member %T", m)
				}
			}
			return true, true
		}}},
	{Name: "Graph", Row: contract.Row[headerCheckCtx, bool]{
		Rule: contract.Rule{ID: "check-header-graph", Why: "a graph decl in a header file checks like a graph file", Source: "GRAMMAR §4 decl *ast.GraphDecl"},
		Try: func(ctx headerCheckCtx) (bool, bool) {
			h, ok := ctx.d.(*ast.GraphDecl)
			if !ok {
				return false, false
			}
			ctx.c.checkGraph(h)
			return true, true
		}}},
}

var headerCheckRunRows = func() []contract.Row[headerCheckCtx, bool] {
	out := make([]contract.Row[headerCheckCtx, bool], 0, len(headerCheckRows))
	for _, r := range headerCheckRows {
		out = append(out, r.Row)
	}
	return out
}()

// HeaderDeclKinds lists the decl-kind names sema's header
// table handles, in table order: the 9 GRAMMAR header kinds
// plus Graph (a graph decl in a header file). Archguard
// checks the count against ir.AllHeaderKinds (Phase 8R Inc3).
func HeaderDeclKinds() []string {
	out := make([]string, 0, len(headerCheckRows))
	for _, r := range headerCheckRows {
		out = append(out, r.Name)
	}
	return out
}

func (c *checker) checkHeaderDecl(d ast.Decl) {
	c.record(d, Resolved{})
	if _, _, handled := contract.RunOrdered(headerCheckCtx{c: c, d: d}, headerCheckRunRows); !handled {
		c.diag(RuleSemaUnhandled, d.Span(), "unhandled header decl %T", d)
	}
}

// resolveType resolves a type position in the current module,
// with one checker-level addition over ResolveType: graph
// names as generic arguments (entity<Other>): the named-type
// attempts deliberately exclude KindGraph (graphs are not
// value types), but postfix projections name them in type
// position; resolve the visible graph. (Bare `entity`
// resolves in ResolveType itself since Phase 7.)
func (c *checker) resolveType(dt ast.DomainType) (TypeHandle, bool) {
	if h, ok := c.reg.ResolveType(c.mod, dt); ok {
		c.recordTypeSpan(dt, h)
		return h, true
	}
	if dt.Qualifier == "" && dt.Type.Kind == ast.TypeNamed {
		// Alias-to-module resolution first (V1 graphImport):
		// the alias need not equal the graph name.
		if h, ok := c.reg.resolveGraphTypeArg(c.mod, dt); ok {
			c.recordTypeSpan(dt, h)
			return h, true
		}
		for _, origin := range [3]Origin{OriginProject, OriginEditor, OriginBuiltin} {
			res := c.reg.Resolve(c.mod, origin, KindGraph, dt.Type.Name, origin != OriginProject)
			if res.Status == LookupFound {
				h := NamedType(res.Symbol.ID)
				c.recordTypeSpan(dt, h)
				return h, true
			}
		}
	}
	return TypeHandle{}, false
}

// recordTypeSpan stores a resolved type position for lower.
// Synthesized DomainTypes carry the zero span and are skipped:
// they have no source occurrence to key on.
func (c *checker) recordTypeSpan(dt ast.DomainType, h TypeHandle) {
	span := dt.Span()
	if span == (contract.Span{}) {
		return
	}
	if c.res.TypesBySpan == nil {
		c.res.TypesBySpan = map[contract.Span]TypeHandle{}
	}
	c.res.TypesBySpan[span] = h
}

func (c *checker) checkDomainType(dt ast.DomainType) {
	if _, ok := c.resolveType(dt); !ok {
		c.diag(RuleSemaTypeUnknown, dt.Span(), "unknown type %s", dt.Type.Name)
	}
}

func (c *checker) checkAliasExpr(e ast.AliasExpr) {
	switch a := e.(type) {
	case *ast.AliasTypeExpr:
		c.checkDomainType(a.Type)
	case *ast.AliasParenExpr:
		c.checkAliasExpr(a.Inner)
	case *ast.AliasBinaryExpr:
		c.checkAliasExpr(a.Left)
		c.checkAliasExpr(a.Right)
	case nil:
		return
	default:
		c.diag(RuleSemaUnhandled, e.Span(), "unhandled alias expr %T", e)
	}
}

// valueOf classifies a checked node as a cast operand: literal
// text for basic literals, enum form for resolved enum items,
// nil for the nil literal, runtime otherwise. This is the one
// place operand shapes are classified for the pure cores.
func (c *checker) valueOf(e ast.Expr) CastValue {
	r, ok := c.res.ByNode[e]
	if lit, isLit := e.(*ast.LiteralExpr); isLit && lit.Kind == ast.LitNil {
		return NilCastValue()
	}
	if !ok || !r.HasType {
		if lit, isLit := e.(*ast.LiteralExpr); isLit && lit.Kind == ast.LitNil {
			return NilCastValue()
		}
		return RuntimeValue(TypeHandle{})
	}
	if r.HasRef && r.Ref.Kind == RefEnumValue {
		if p, ok2 := r.Ref.Payload.(*EnumValueRefPayload); ok2 {
			base, hasBase := scalarCarrierOf(p.Base)
			return EnumItemValue(r.Type, base, hasBase, hasBase && base == dialect.BuiltinString)
		}
	}
	if lit, isLit := e.(*ast.LiteralExpr); isLit {
		return LiteralValue(r.Type, lit.Value)
	}
	if r.HasRef && r.Ref.Kind == RefCall {
		if p, ok2 := r.Ref.Payload.(*CallRefPayload); ok2 && p.HasTarget {
			// Fresh-call identity for the constructor rule
			// (V1 value.Call.Target).
			return CastValue{Type: r.Type, Form: ValueForm{
				Kind: FormRuntime, CtorTarget: p.Target, HasCtor: true,
			}}
		}
	}
	return RuntimeValue(r.Type)
}

// literalCarrier maps an atomic literal kind to its carrier
// handle. The kind→class step is lexer vocabulary owned here
// (rune literals classify as int, imaginary as float, per
// GRAMMAR §10.2); the class→carrier step is the dialect row
// fact (CarrierByPrimitiveLiteral), never a second switch.
func literalCarrier(k ast.LiteralKind) dialect.BuiltinType {
	var class dialect.LiteralClass
	switch k {
	case ast.LitInt, ast.LitRune:
		class = dialect.LiteralInt
	case ast.LitFloat, ast.LitImag:
		class = dialect.LiteralFloat
	case ast.LitString:
		class = dialect.LiteralString
	case ast.LitBool:
		class = dialect.LiteralBool
	case ast.LitColor:
		class = dialect.LiteralColor
	default:
		return dialect.BuiltinUnknown
	}
	row, ok := dialect.CarrierByPrimitiveLiteral(class)
	if !ok {
		return dialect.BuiltinUnknown
	}
	return row.Type
}

func (c *checker) asyncContext() bool {
	if len(c.rets) == 0 {
		return false
	}
	return c.rets[len(c.rets)-1].async
}

func (c *checker) platformDiag(platform Platform, point PlatformPoint, name string, span contract.Span) {
	if v := c.gate.Check(platform, point, name); v != nil {
		c.diag(RuleSemaPlatform, span, "platform violation %s", v.Code)
	}
}

// namedTarget returns the SymbolID when h is a named type.
func namedTarget(h TypeHandle) (SymbolID, bool) {
	if h.Class != TypeNamed {
		return SymbolID{}, false
	}
	p, ok := h.Payload.(*NamedTypePayload)
	if !ok {
		return SymbolID{}, false
	}
	return p.Target, true
}
