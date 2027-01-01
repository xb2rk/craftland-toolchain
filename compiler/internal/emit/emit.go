package emit

import (
	"context"
	"fmt"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/parallel"
	"craftland/compiler/internal/sema"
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

// Deps carries the non-IR inputs encode may consult (D4): emit
// is a pure IR→wire encoder — every semantic ID arrives stamped
// on IR by lower (D3), and the only external data left is the
// frozen intrinsic API table and the assembly-owned spelling
// seams. A nil IntrinsicAPIs table misses every intrinsic
// lookup and diagnoses at the call site.
// GraphID/DisplayPath are the canonical-spelling seams owned by
// internal/assembly (assembly.GraphIDFunc /
// assembly.DisplayPathFunc): emit never invents a spelling — a
// nil DisplayPath passes paths through unchanged and a
// nil/empty GraphID diagnoses missing_id.
type Deps struct {
	// IntrinsicAPIs is the frozen (library, name) -> stock API
	// ID table for emit-synthesized intrinsic calls (Connect,
	// replication, collection/vector ABI), built by session via
	// BuildIntrinsicAPIs over IntrinsicAPINames. Emit holds no
	// Registry, allocator, mirror, or editor snapshot.
	IntrinsicAPIs map[APIKey]dialect.ID
	// GraphID/DisplayPath are the canonical-spelling seams
	// owned by internal/assembly.
	GraphID     func(path string) string
	DisplayPath func(path string) string
	// HasEditor reports an editor generation is present;
	// TupleAssembly is its contract gate for tuple/layout
	// assembly emission.
	HasEditor     bool
	TupleAssembly bool
	// Debug is the stock -d compile mode: debug compiles keep
	// StdLibrary log/assert calls; non-debug compiles strip them.
	Debug bool
	// MsgCache, when set, memoizes per-file emit results
	// (graphs and assemblies) across compiles. GraphKey /
	// AssemblyKey derive opaque cache keys per IR file
	// (session-owned: source+interface+generation
	// digests); a nil key func or empty key disables
	// caching for that file. Hits must return a message
	// byte-identical to a fresh emit — key construction
	// is the caller's correctness contract.
	MsgCache    MsgEmitCache
	GraphKey    func(f *ir.File) string
	AssemblyKey func(f *ir.File) string
}

// MsgEmitCache is the session-provided per-file emit memo:
// Lookup returns a previously encoded message (decoded
// under kind) with its diagnostics, Store publishes a
// fresh one. Implementations treat keys as opaque.
type MsgEmitCache interface {
	Lookup(key string, kind wire.MessageKind) (*wire.Msg, []contract.Diagnostic, bool)
	Store(key string, msg *wire.Msg, diags []contract.Diagnostic)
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
// authoritative slot numbers and declPos anchors (stamped
// DeclSpan on ident payloads); nextSlot only verifies
// declaration order and allocates $modify temps.
type fnCtx struct {
	b         *builder
	graph     *ir.Graph
	module    string
	graphName string
	fields    map[string]string
	nextSlot  int
	slotBase  int
	// tupleDefaultDepth counts nested tuple-default expansions
	// on this context path; the sema recursive-default check
	// is primary, this bound is the emit backstop so a missed
	// cycle degrades to a diagnostic instead of stack overflow.
	tupleDefaultDepth int
}

func newFnCtx(b *builder, g *ir.Graph, module string, fields map[string]string, paramStart int) *fnCtx {
	graphName := ""
	if g != nil {
		graphName = g.Name
	}
	return &fnCtx{
		b: b, graph: g, module: module, graphName: graphName,
		fields: fields, nextSlot: paramStart, slotBase: paramStart,
	}
}

type builder struct {
	deps *Deps
	bag  *contract.Bag

	graphFields  map[string]map[string]graphFieldInfo
	graphFuncs   map[string]map[string]graphFuncInfo
	graphModules map[string][]string
	tupleFields  map[sema.SymbolID][]ir.Field
	anonFuncs    []anonFuncEntry

	// assembly-pass state (reset per file)
	curPath       string
	assemblyTypes map[uint64]*wire.Msg
}

// cloneForFile returns a per-file builder sharing the
// read-only indexes and deps, with its own Bag and per-file
// state reset (graphs: anonFuncs; assemblies: curPath/
// assemblyTypes). Single owner of the clone-reset contract
// shared by EmitGraphs and EmitAssemblies.
func (b *builder) cloneForFile() *builder {
	nb := *b
	nb.bag = &contract.Bag{}
	nb.anonFuncs = nil
	nb.curPath = ""
	nb.assemblyTypes = nil
	return &nb
}

func newBuilder(files []*ir.File, deps *Deps) *builder {
	b := &builder{
		deps:         deps,
		bag:          &contract.Bag{},
		graphFields:  map[string]map[string]graphFieldInfo{},
		graphFuncs:   map[string]map[string]graphFuncInfo{},
		graphModules: map[string][]string{},
		tupleFields:  map[sema.SymbolID][]ir.Field{},
	}
	b.indexFiles(files)
	return b
}

// EmitGraphs encodes every graph file in files, in input
// order. Header files produce no graph output.
//
// Graphs encode in parallel: the
// index maps built by indexFiles are read-only during encode
// (audit: emitGraph only reads graphFields/graphFuncs/
// graphModules/tupleFields + deps) and the only per-graph
// mutable state is anonFuncs (reset at emitGraph entry, drained
// at exit) and the diagnostic Bag. Each file therefore gets a
// clone sharing the indexes with its own Bag; messages and
// diagnostics merge back in input order, byte-identical for
// any worker count.
func EmitGraphs(files []*ir.File, deps Deps, workers int) Result {
	base := newBuilder(files, &deps)
	type emitted struct {
		msg *wire.Msg
		bag *contract.Bag
	}
	results := parallel.Map(context.Background(), parallel.Effective(workers), len(files), func(i int) emitted {
		f := files[i]
		if f == nil || f.Graph == nil {
			return emitted{}
		}
		if deps.MsgCache != nil && deps.GraphKey != nil {
			if key := deps.GraphKey(f); key != "" {
				if msg, diags, ok := deps.MsgCache.Lookup(key, wire.MsgGraph); ok {
					bag := &contract.Bag{}
					for _, d := range diags {
						bag.Add(d)
					}
					return emitted{msg: msg, bag: bag}
				}
				b := base.cloneForFile()
				em := emitted{msg: b.emitGraph(f), bag: b.bag}
				deps.MsgCache.Store(key, em.msg, em.bag.Items())
				return em
			}
		}
		b := base.cloneForFile()
		return emitted{msg: b.emitGraph(f), bag: b.bag}
	})
	res := Result{Diags: &contract.Bag{}}
	for i, f := range files {
		if results[i].bag != nil { // graph file (Bag set even if Msg were nil)
			res.Diags.Merge(results[i].bag)
			res.Graphs = append(res.Graphs, EmittedGraph{Path: f.Path, Msg: results[i].msg})
		}
	}
	return res
}

func (b *builder) indexFiles(files []*ir.File) {
	for _, f := range files {
		if f == nil {
			continue
		}
		for _, h := range f.Headers {
			if h.Kind == ir.HeaderTuple && h.Symbol.Name != "" {
				if pl, ok := h.Payload.(*ir.TupleHeaderPayload); ok {
					b.tupleFields[h.Symbol] = pl.Fields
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
	// Stock spells wire positions with a 0-based column for
	// the same token the lexer numbers 1-based (every
	// stock/candidate pair on one token differs by exactly
	// this one, in VarDef.ID and FuncCaller.ID alike).
	col := span.StartCol - 1
	if col < 0 {
		col = 0
	}
	return fmt.Sprintf("%s:%d:%d", b.displayPath(span.Path), span.StartLine, col)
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

// callerMsg builds a FuncCaller message:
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
