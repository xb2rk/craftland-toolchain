// Package emit encodes lowered IR into wire graph messages. It
// switches on IR kinds and sema RefKinds only — it never resolves
// names (archguard forbids Resolve* here, as in lower). Opcodes come
// from the dialect descriptor Lookup; carrier facts from CarrierSpec.
package emit

import (
	"fmt"

	"craftland/compiler-v3/internal/alloc"
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/sema"
	"craftland/compiler-v3/internal/toolchain"
	"craftland/compiler-v3/internal/wire"
)

// Result is emit output: one graph message per graph file, in input order.
type Result struct {
	Graphs      []EmittedGraph
	Diagnostics []contract.Diagnostic
}

// EmittedGraph pairs a source path with its encoded Graph message.
type EmittedGraph struct {
	Path string
	Msg  *wire.Msg
}

type fieldInfo struct {
	pos string
	typ ir.TypeRef
}

type graphFuncInfo struct {
	module string
	pos    string
	slot   int
}

type anonFuncEntry struct {
	module    string
	graphName string
	fields    map[string]string
	fn        *ir.Func
	slot      int
	startSlot int
}

type builder struct {
	diags []contract.Diagnostic
	gen   *toolchain.Generation
	ix    *sema.Index
	alloc *alloc.Allocator
	ops   *dialect.Lookup

	graphFields  map[string]map[string]fieldInfo     // module path -> field name -> info
	graphFuncs   map[string]map[string]graphFuncInfo // module path -> func name -> info
	graphModules map[string][]string                 // graph name -> module paths
	tupleFields  map[sema.SymbolID][]ir.Field        // tuple symbol -> decl fields
	eventIDs     map[string]uint64                   // event name -> unique wire ID (built once)
	propIDs      map[string]uint64                   // comp\x00member -> unique wire ID (built once)
	graphIDs     map[string]string                   // source path -> canonical graph/blob ID
	anonFuncs    []anonFuncEntry
}

// EmitProject emits every graph file in files. ix may be nil
// (hermetic fixtures); gen supplies mirror/editor/descriptor. The
// allocator should come from sema.Allocate.
func EmitProject(files []*ir.File, ix *sema.Index, gen *toolchain.Generation, a *alloc.Allocator) Result {
	return EmitProjectWithGraphIDs(files, ix, gen, a, nil)
}

// EmitProjectWithGraphIDs emits graph files using canonical graph/blob IDs
// when provided (source path -> graph ID). This keeps Graph.ID and cross-graph
// references consistent with manifest/blob naming.
func EmitProjectWithGraphIDs(files []*ir.File, ix *sema.Index, gen *toolchain.Generation, a *alloc.Allocator, graphIDs map[string]string) Result {
	b := &builder{
		gen:          gen,
		ix:           ix,
		alloc:        a,
		graphFields:  map[string]map[string]fieldInfo{},
		graphFuncs:   map[string]map[string]graphFuncInfo{},
		graphModules: map[string][]string{},
		tupleFields:  map[sema.SymbolID][]ir.Field{},
		eventIDs:     map[string]uint64{},
		propIDs:      map[string]uint64{},
		graphIDs:     graphIDs,
	}
	desc := dialect.OB56Descriptor()
	if gen != nil && gen.Descriptor != nil {
		desc = gen.Descriptor
	}
	b.ops = dialect.NewLookup(desc)
	b.indexLookups()
	b.indexFiles(files)
	out := Result{}
	for _, f := range files {
		if f == nil || f.Graph == nil {
			continue
		}
		out.Graphs = append(out.Graphs, EmittedGraph{Path: f.Path, Msg: b.emitGraph(f)})
	}
	out.Diagnostics = b.diags
	return out
}

func (b *builder) indexFiles(files []*ir.File) {
	indexGraph := func(path string, g *ir.Graph) {
		if g == nil {
			return
		}
		b.graphModules[g.Name] = append(b.graphModules[g.Name], path)
		fm := map[string]fieldInfo{}
		for _, fld := range g.Fields {
			p := posString(fld.NameSpan)
			if p == "" {
				p = posString(fld.Span)
			}
			ft := ir.TypeRef{}
			if fld.Type != nil {
				ft = *fld.Type
			} else if fld.Init != nil && fld.Init.HasType {
				ft = fld.Init.Type
			}
			fm[fld.Name] = fieldInfo{pos: p, typ: ft}
		}
		b.graphFields[path] = fm
		gf := map[string]graphFuncInfo{}
		for i, fn := range g.Funcs {
			p := posString(fn.NameSpan)
			if p == "" {
				p = posString(fn.Span)
			}
			gf[fn.Name] = graphFuncInfo{module: path, pos: p, slot: i}
		}
		b.graphFuncs[path] = gf
	}
	for _, f := range files {
		if f == nil {
			continue
		}
		indexGraph(f.Path, f.Graph)
		for _, h := range f.Headers {
			if h.Kind == ir.HeaderTuple && h.HasSymbol {
				b.tupleFields[h.SymbolID] = h.Fields
			}
			indexGraph(f.Path, h.Graph)
		}
	}
}

func (b *builder) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	b.diags = append(b.diags, contract.Diagnostic{
		Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseEmit,
		Span: span, Message: fmt.Sprintf(format, args...),
	})
}

func (b *builder) unsupported(span contract.Span, format string, args ...any) {
	b.diag(contract.RuleEmitUnsupported, span, format, args...)
}

// opcode resolves a pinned opcode number from the descriptor.
// A miss means descriptor drift (ValidatePins should have failed
// closed earlier); instruction callers diagnose on 0.
func (b *builder) opcode(name dialect.OpcodeName) uint64 {
	code, _ := b.ops.Opcode(name)
	return uint64(code)
}

func (b *builder) graphID(path string) string {
	if b != nil && b.graphIDs != nil {
		if id, ok := b.graphIDs[path]; ok && id != "" {
			return id
		}
	}
	if b.gen != nil {
		return b.gen.GraphID(path)
	}
	return "own://" + toolchain.DisplayPath(path)
}

// graphDeclareValue (V1 bind/graph.go): base 12, +1 static, +8 when
// not platform_client (server flags are the default).
func graphDeclareValue(static, client bool) uint64 {
	v := uint64(12)
	if static {
		v++
	}
	if !client {
		v += 8
	}
	return v
}

func posString(span contract.Span) string {
	if span.Path == "" || span.StartLine == 0 {
		return ""
	}
	// Stock wire positions use 0-based columns (seed evidence:
	// lab/stock-oracle S002 func name at source col 8 → wire :4:7);
	// our parser spans are 1-based.
	col := span.StartCol - 1
	if col < 0 {
		col = 0
	}
	return fmt.Sprintf("%s:%d:%d", toolchain.DisplayPath(span.Path), span.StartLine, col)
}

// stmtCaller builds a plain FuncCaller (no return-type sentinel).
func stmtCaller(pos contract.Span, name string, op uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1(name),
		wire.FuncCallerFieldType: wire.V64(op),
	})
	if p := posString(pos); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	if len(params) > 0 {
		m.V[wire.FuncCallerFieldParams] = wire.MsgsToAny(params)
	}
	if len(subs) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(subs)
	}
	return m
}

// statementCaller is stmtCaller with the RetSub (-2) return sentinel
// used by statement-shaped control/assign callers.
func statementCaller(pos contract.Span, name string, op uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := stmtCaller(pos, name, op, params, subs)
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(retSub)
	return m
}

// stmtCallerByOp builds a plain caller for a pinned opcode, taking
// both the numeric code and display name from the dialect tables.
func (b *builder) stmtCallerByOp(pos contract.Span, op dialect.OpcodeName, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	return stmtCaller(pos, dialect.CallerName(op), b.opcode(op), params, subs)
}

// statementCallerByOp is stmtCallerByOp with the RetSub sentinel.
func (b *builder) statementCallerByOp(pos contract.Span, op dialect.OpcodeName, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := b.stmtCallerByOp(pos, op, params, subs)
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(retSub)
	return m
}

const (
	retVoid = ^uint64(0)     // -1
	retSub  = ^uint64(0) - 1 // -2
)

func one(m *wire.Msg) []*wire.Msg {
	if m == nil {
		return nil
	}
	return []*wire.Msg{m}
}
