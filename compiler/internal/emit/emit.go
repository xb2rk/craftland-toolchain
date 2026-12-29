package emit

import (
	"fmt"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
	"craftland/compiler/internal/toolchain"
	"craftland/compiler/internal/wire"
)

// Diagnostic rules emitted by emit. Declared beside the
// package that emits them.
const (
	RuleEmitUnsupported contract.RuleID = "emit.unsupported"
	RuleEmitInvariant   contract.RuleID = "emit.invariant"
	RuleEmitMissingID   contract.RuleID = "emit.missing_id"
)

// RuleID is emit diagnostic vocabulary shorthand.
type RuleID = contract.RuleID

// Deps carries every numeric-identity source emit may consult.
// Alloc must be frozen (symbol phase complete). Mirror and
// Editor may be nil in hermetic generations; lookups against
// them then miss and diagnose. GraphID/DisplayPath are the
// canonical-spelling seams owned by internal/assembly
// (assembly.GraphIDFunc / assembly.DisplayPathFunc): emit never
// invents a spelling — a nil DisplayPath passes paths through
// unchanged and a nil/empty GraphID diagnoses missing_id.
type Deps struct {
	Alloc       *alloc.Allocator
	Reg         *sema.Registry
	Mirror      *toolchain.Mirror
	Editor      *toolchain.EditorSnapshot
	GraphID     func(path string) string
	DisplayPath func(path string) string
	// Generics carries the assembly generic declarations to
	// seed per header file (path -> derived IDs in encounter
	// order), computed by PreRegisterGenerics — session calls
	// it explicitly before EmitAssemblies (Phase 8R Inc3), so
	// encode never registers generics as a side-effect. Nil
	// means no pre-registration (gate-off generations).
	Generics map[string][]uint64
}

// EmittedGraph pairs a source path with its encoded Graph
// message.
type EmittedGraph struct {
	Path string
	Msg  *wire.Msg
}

// Result of EmitGraphs is the graph list plus collected
// diagnostics (Bag is always non-nil).
type Result struct {
	Graphs []EmittedGraph
	Diags  *contract.Bag
}

type graphFieldInfo struct {
	pos string
	typ ir.TypeRef
}

type graphFuncInfo struct {
	pos  string
	slot int
}

type anonFuncEntry struct {
	module    string
	graphName string
	fields    map[string]string
	fn        *ir.Func
	slot      int
	startSlot int
}

// fnCtx is emit's per-function frame tracker. IR carries the
// authoritative slot numbers; nextSlot only verifies
// declaration order and allocates $modify temps. declScopes
// tracks declaration position strings by local name (local
// reads encode [slot, declPos]).
type fnCtx struct {
	b          *builder
	graph      *ir.Graph
	module     string
	graphName  string
	fields     map[string]string
	nextSlot   int
	slotBase   int
	declScopes []map[string]string
}

func newFnCtx(b *builder, g *ir.Graph, module string, fields map[string]string, paramStart int) *fnCtx {
	graphName := ""
	if g != nil {
		graphName = g.Name
	}
	return &fnCtx{
		b: b, graph: g, module: module, graphName: graphName,
		fields: fields, nextSlot: paramStart, slotBase: paramStart,
		declScopes: []map[string]string{{}},
	}
}

func (fc *fnCtx) pushScope() {
	fc.declScopes = append(fc.declScopes, map[string]string{})
}

func (fc *fnCtx) popScope() {
	fc.declScopes = fc.declScopes[:len(fc.declScopes)-1]
}

// declareLocal records a declaration (verified against the
// IR slot) in the innermost scope.
func (fc *fnCtx) declareLocal(name, pos string, irSlot int, span contract.Span) {
	fc.declareChecked(name, irSlot, span)
	if len(fc.declScopes) == 0 {
		fc.declScopes = append(fc.declScopes, map[string]string{})
	}
	fc.declScopes[len(fc.declScopes)-1][name] = pos
}

func (fc *fnCtx) lookupDecl(name string) (string, bool) {
	for i := len(fc.declScopes) - 1; i >= 0; i-- {
		if p, ok := fc.declScopes[i][name]; ok {
			return p, true
		}
	}
	return "", false
}

type builder struct {
	deps *Deps
	bag  *contract.Bag

	symByID   map[sema.SymbolID]sema.Symbol
	numToSym  map[dialect.ID]sema.SymbolID
	tupleSyms map[sema.SymbolID]bool

	graphFields  map[string]map[string]graphFieldInfo
	graphFuncs   map[string]map[string]graphFuncInfo
	graphModules map[string][]string
	tupleFields  map[dialect.ID][]ir.Field
	anonFuncs    []anonFuncEntry

	// assembly-pass state (reset per file)
	curPath       string
	assemblyTypes map[uint64]*wire.Msg
}

func newBuilder(files []*ir.File, deps *Deps) *builder {
	b := &builder{
		deps:         deps,
		bag:          &contract.Bag{},
		symByID:      map[sema.SymbolID]sema.Symbol{},
		numToSym:     map[dialect.ID]sema.SymbolID{},
		tupleSyms:    map[sema.SymbolID]bool{},
		graphFields:  map[string]map[string]graphFieldInfo{},
		graphFuncs:   map[string]map[string]graphFuncInfo{},
		graphModules: map[string][]string{},
		tupleFields:  map[dialect.ID][]ir.Field{},
	}
	if deps.Reg != nil {
		for _, sym := range deps.Reg.Symbols() {
			b.symByID[sym.ID] = sym
			if sym.ID.Kind == sema.KindTuple {
				b.tupleSyms[sym.ID] = true
			}
			if space, ok := sema.SpaceForKind(sym.ID.Kind); ok && deps.Alloc != nil {
				if id, ok2 := deps.Alloc.IDFor(space, sym.ID.String()); ok2 {
					b.numToSym[id] = sym.ID
				}
			}
		}
	}
	b.indexFiles(files)
	return b
}

// EmitGraphs encodes every graph file in files, in input
// order. Header files produce no graph output.
func EmitGraphs(files []*ir.File, deps Deps) Result {
	b := newBuilder(files, &deps)
	res := Result{Diags: b.bag}
	for _, f := range files {
		if f == nil || f.Graph == nil {
			continue
		}
		res.Graphs = append(res.Graphs, EmittedGraph{Path: f.Path, Msg: b.emitGraph(f)})
	}
	return res
}

func (b *builder) indexFiles(files []*ir.File) {
	for _, f := range files {
		if f == nil {
			continue
		}
		for _, h := range f.Headers {
			if h.Kind == ir.HeaderTuple && h.HasSymbol {
				if pl, ok := h.Payload.(*ir.TupleHeaderPayload); ok {
					b.tupleFields[h.SymbolID] = pl.Fields
				}
			}
		}
		if f.Graph == nil {
			continue
		}
		g := f.Graph
		b.graphModules[g.Name] = append(b.graphModules[g.Name], f.Path)
		fm := map[string]graphFieldInfo{}
		for _, fld := range g.Fields {
			typ := fld.Type
			if typ == nil && fld.Init != nil && fld.Init.HasType {
				tt := fld.Init.Type
				typ = &tt
			}
			fi := graphFieldInfo{pos: b.posString(fld.NameSpan)}
			if typ != nil {
				fi.typ = *typ
			}
			fm[fld.Name] = fi
		}
		b.graphFields[f.Path] = fm
		gf := map[string]graphFuncInfo{}
		slot := 0
		for i := range g.Funcs {
			fn := &g.Funcs[i]
			gf[fn.Name] = graphFuncInfo{pos: b.posString(fn.NameSpan), slot: slot}
			slot++
		}
		b.graphFuncs[f.Path] = gf
	}
}

func (b *builder) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	b.bag.Errorf(rule, contract.PhaseEmit, span, format, args...)
}

func (b *builder) unsupported(span contract.Span, format string, args ...any) {
	b.diag(RuleEmitUnsupported, span, format, args...)
}

// displayPath delegates to the assembly-owned canonical
// spelling supplied in Deps. Nil passes the path through
// unchanged (hermetic test graphs); emit never re-derives the
// Assets/ rule itself.
func (b *builder) displayPath(path string) string {
	if b.deps.DisplayPath != nil {
		return b.deps.DisplayPath(path)
	}
	return path
}

func (b *builder) graphID(path string) string {
	if b.deps.GraphID != nil {
		if id := b.deps.GraphID(path); id != "" {
			return id
		}
	}
	b.diag(RuleEmitMissingID, contract.Span{Path: path}, "no graph ID supplied for %s", path)
	return ""
}

func (b *builder) posString(span contract.Span) string {
	if span.Path == "" || span.StartLine == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", b.displayPath(span.Path), span.StartLine, span.StartCol)
}

// opcode resolves a pinned opcode number from the dialect
// table. A miss is drift: diagnose instead of emitting 0.
func (b *builder) opcode(op dialect.Opcode, span contract.Span) uint64 {
	code, ok := op.Code()
	if !ok {
		b.diag(RuleEmitMissingID, span, "opcode %v has no pinned code", op)
		return 0
	}
	return code
}

// callerMsg builds a FuncCaller message (V1 wire.Caller shape):
// ID (position) when present, Name, Type=opcode, Params and
// SubCallerData as repeated message fields.
func callerMsg(pos, name string, op uint64, params, subs []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(wire.MsgFuncCaller)
	if pos != "" {
		m.Set(wire.FuncCaller_ID, wire.StringValue(pos))
	}
	m.Set(wire.FuncCaller_Name, wire.StringValue(name))
	m.Set(wire.FuncCaller_Type, wire.VarintValue(op))
	for _, p := range params {
		m.Add(wire.FuncCaller_Params, wire.MessageValue{Msg: p})
	}
	for _, s := range subs {
		m.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: s})
	}
	return m
}

// stmtCaller builds a statement-position caller (params are
// operands, subs the body).
// listVal wraps items as a VarValue list (IsList + repeated
// ListValue), the shape call arguments and arm bodies use.
func listVal(items []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(wire.MsgVarValue)
	m.Set(wire.VarValue_IsList, wire.VarintValue(1))
	for _, it := range items {
		m.Add(wire.VarValue_ListValue, wire.MessageValue{Msg: it})
	}
	return m
}

// funcVal wraps a caller message as a function-value VarValue.
func funcVal(caller *wire.Msg) *wire.Msg {
	m := wire.NewMsg(wire.MsgVarValue)
	m.Set(wire.VarValue_FuncValue, wire.MessageValue{Msg: caller})
	return m
}

// declareChecked verifies an IR-assigned slot against emit's
// declaration-order tracker. irSlot < 0 skips the check
// (synthetic positions emit owns itself).
func (fc *fnCtx) declareChecked(name string, irSlot int, span contract.Span) {
	if irSlot >= 0 && irSlot != fc.nextSlot {
		fc.b.diag(RuleEmitInvariant, span, "slot mismatch for %q: IR %d, emit tracker %d", name, irSlot, fc.nextSlot)
	}
	fc.nextSlot++
}
