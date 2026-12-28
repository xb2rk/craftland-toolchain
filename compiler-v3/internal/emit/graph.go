package emit

import (
	"fmt"
	"strings"

	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
	"craftland/compiler-v3/internal/ir"
	"craftland/compiler-v3/internal/wire"
)

func (b *builder) emitGraph(f *ir.File) *wire.Msg {
	g := f.Graph
	b.anonFuncs = nil
	msg := wire.NewMsg(map[int][]any{
		wire.GraphFieldID:      wire.S1(b.graphID(f.Path)),
		wire.GraphFieldName:    wire.S1(g.Name),
		wire.GraphFieldDeclare: wire.V64(graphDeclareValue(g.Static, g.PlatformClient)),
	})
	fieldPos := map[string]string{}
	for _, fld := range g.Fields {
		if p := posString(fld.NameSpan); p != "" {
			fieldPos[fld.Name] = p
		}
	}
	if len(g.Fields) > 0 {
		vars := make([]*wire.Msg, 0, len(g.Fields))
		for i := range g.Fields {
			vars = append(vars, b.emitVarDef(f.Path, g, &g.Fields[i], fieldPos))
		}
		msg.V[wire.GraphFieldVariables] = wire.MsgsToAny(vars)
	}
	var fns []*wire.Msg
	for i := range g.Funcs {
		fns = append(fns, b.emitFunc(f.Path, g, fieldPos, &g.Funcs[i], 0))
	}
	if len(g.Events) > 0 {
		var rules []*wire.Msg
		for i := range g.Events {
			if r := b.emitEventRule(f.Path, g, fieldPos, &g.Events[i]); r != nil {
				rules = append(rules, r)
			}
		}
		if len(rules) > 0 {
			msg.V[wire.GraphFieldRules] = wire.MsgsToAny(rules)
		}
	}
	for i := 0; i < len(b.anonFuncs); i++ {
		fns = append(fns, b.emitAnonFunc(b.anonFuncs[i]))
	}
	if len(fns) > 0 {
		msg.V[wire.GraphFieldFunctions] = wire.MsgsToAny(fns)
	}
	return msg
}

func (b *builder) emitVarDef(path string, g *ir.Graph, fld *ir.Field, fieldPos map[string]string) *wire.Msg {
	pos := posString(fld.NameSpan)
	if pos == "" {
		b.unsupported(fld.NameSpan, "unsupported emit vardef %s (missing name span)", fld.Name)
	}
	m := wire.NewMsg(map[int][]any{
		wire.VarDefFieldID:   wire.S1(pos),
		wire.VarDefFieldName: wire.S1(fld.Name),
	})
	typ := fieldTypeOf(fld)
	if id, ok := b.storageTypeIDOK(typ); ok {
		if id != 0 {
			m.V[wire.VarDefFieldTypeID] = wire.V64(id)
		}
	} else if typePresent(typ) {
		b.unsupported(fld.NameSpan, "unsupported emit vardef %s (unresolved storage type ID)", fld.Name)
	}
	// Stock emits the field zero when no initializer is present
	// (omitted only when the zero itself is the empty VarValue,
	// e.g. entity/object fields).
	var initVal *wire.Msg
	if fld.Init != nil {
		fc := &fnCtx{b: b, graph: g, module: path, graphName: g.Name, scope: newScope(nil), fields: fieldPos}
		initVal = b.emitValueExpr(fc, fld.Init)
	} else {
		initVal = b.zeroValue(typ)
	}
	if len(initVal.V) > 0 {
		m.V[wire.VarDefFieldValue] = wire.Sub(initVal)
	}
	return m
}

func fieldTypeOf(fld *ir.Field) ir.TypeRef {
	if fld.Type != nil {
		return *fld.Type
	}
	if fld.Init != nil && fld.Init.HasType {
		return fld.Init.Type
	}
	return ir.TypeRef{}
}

func (b *builder) emitFunc(path string, g *ir.Graph, fields map[string]string, fn *ir.Func, paramStart int) *wire.Msg {
	fc := &fnCtx{
		b: b, graph: g, module: path, graphName: g.Name,
		scope: newScope(nil), fields: fields, nextSlot: paramStart,
	}
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1(fn.Name),
		wire.FuncCallerFieldType: wire.V64(b.opcode(dialect.OpCodeBlock)),
	})
	if p := posString(fn.NameSpan); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	} else if p := posString(fn.Span); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	keys := make([]*wire.Msg, 0, len(fn.Params))
	defs := make([]*wire.Msg, 0, len(fn.Params))
	anyOut := false
	for _, p := range fn.Params {
		// Stock param key pos: name token, except out params key on
		// the `out` keyword (Param.Span starts there).
		pPos := posString(p.NameSpan)
		if p.Out && posString(p.Span) != "" {
			pPos = posString(p.Span)
		}
		if pPos == "" {
			pPos = posString(fn.Span)
		}
		if pPos == "" {
			b.unsupported(p.NameSpan, "unsupported emit param %s of %s (missing name span)", p.Name, fn.Name)
		}
		keys = append(keys, wire.VarValueString(pPos))
		sl := fc.declare(p.Name, pPos, p.Type)
		def := wire.NewMsg(map[int][]any{})
		tid, tidOK := b.storageTypeIDOK(p.Type)
		if tidOK && tid != 0 {
			def.V[wire.FuncDefParamFieldType] = wire.V64(tid)
			def.V[wire.FuncDefParamFieldOutType] = wire.V64(tid)
		} else if !tidOK && typePresent(p.Type) {
			b.unsupported(p.NameSpan, "unsupported emit param %s of %s (unresolved storage type ID)", p.Name, fn.Name)
		}
		if p.Out {
			anyOut = true
			def.V[wire.FuncDefParamFieldIsUpvalue] = wire.V64(1)
			if strID, ok := b.mirrorTypeID("string"); ok {
				def.V[wire.FuncDefParamFieldType] = wire.V64(strID)
			}
		}
		_ = sl
		defs = append(defs, def)
	}
	m.V[wire.FuncCallerFieldParams] = wire.Sub(wire.ListVal(keys))
	if len(defs) > 0 {
		m.V[wire.FuncCallerFieldDefParamInfos] = wire.MsgsToAny(defs)
	}
	if anyOut {
		m.V[wire.FuncCallerFieldUseUpvalue] = wire.V64(1)
	}
	fc.baseSlot = fc.nextSlot
	body := b.emitStmts(fc, fn.Body)
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	retID := retVoid
	setRet := true
	if fn.Result != nil {
		// Declared results use returnTypeID semantics (V1
		// entity_return.go): entity results intern by owner class,
		// everything else uses the storage projection.
		resolveRet := func() (uint64, bool) {
			if fn.Result.Family == ast.FamilyEntity {
				return b.returnEntityID(*fn.Result)
			}
			return b.storageTypeIDOK(*fn.Result)
		}
		if id, ok := resolveRet(); ok {
			retID = id
			if id == 0 {
				setRet = false // object result: V1 omits f9
			}
		} else {
			b.unsupported(fn.NameSpan, "unsupported emit result type of %s (unresolved storage type ID)", fn.Name)
			retID = 0
		}
	}
	if setRet {
		m.V[wire.FuncCallerFieldReturnType] = wire.V64(retID)
	}
	return m
}

func (b *builder) emitEventRule(path string, g *ir.Graph, fields map[string]string, ev *ir.EventListener) *wire.Msg {
	id, ok := ev.EventID, ev.HasEventID
	if !ok {
		id, ok = b.eventIDFor(strings.Join(ev.Segments, "."))
	}
	if !ok && len(ev.Segments) > 1 {
		id, ok = b.eventIDFor(ev.Segments[len(ev.Segments)-1])
	}
	if !ok {
		b.unsupported(ev.NameSpan, "unsupported emit event rule %s (missing event ID mapping)", ev.Segments[len(ev.Segments)-1])
		return nil
	}
	fn := &ir.Func{
		Name: ev.Segments[len(ev.Segments)-1], NameSpan: ev.NameSpan,
		Params: ev.Params, Body: ev.Body, Span: ev.Span,
	}
	m := b.emitFunc(path, g, fields, fn, 0)
	delete(m.V, wire.FuncCallerFieldReturnType)
	return wire.NewMsg(map[int][]any{
		wire.RuleFieldEventType:  wire.V64(id),
		wire.RuleFieldCallerData: wire.Sub(m),
	})
}

// registerAnon assigns the next funcpoint slot in a static graph
// (V1 anonymousTable: base = named func count).
func (b *builder) registerAnon(fc *fnCtx, fn *ir.Func) (int, bool) {
	if fc.graph == nil || !fc.graph.Static {
		b.unsupported(fn.Span, "unsupported emit anon func (only static graphs register anonymous funcs)")
		return 0, false
	}
	slot := len(b.graphFuncs[fc.module]) + len(b.anonFuncs)
	b.anonFuncs = append(b.anonFuncs, anonFuncEntry{
		module: fc.module, graphName: fc.graphName, fields: fc.fields,
		fn: fn, slot: slot, startSlot: fc.nextSlot,
	})
	return slot, true
}

func (b *builder) emitAnonFunc(e anonFuncEntry) *wire.Msg {
	fn := *e.fn
	fn.Name = "AnonFunc"
	if e.fn.Span.StartLine != 0 {
		fn.Name = fmt.Sprintf("AnonFunc:%d:%d", e.fn.Span.StartLine, e.fn.Span.StartCol)
		fn.NameSpan = e.fn.Span
	}
	g := &ir.Graph{Name: e.graphName, Static: true}
	return b.emitFunc(e.module, g, e.fields, &fn, e.startSlot)
}
