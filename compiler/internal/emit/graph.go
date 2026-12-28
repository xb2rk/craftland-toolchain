package emit

import (
	"fmt"
	"strings"

	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// graphDeclareValue (V1 graphDeclareValue): base 12, +1 static,
// +8 when not platform_client (server flags are the default).
func graphDeclareValue(g *ir.Graph) uint64 {
	v := uint64(12)
	if g.Static {
		v++
	}
	if !g.PlatformClient {
		v += 8
	}
	return v
}

func (b *builder) emitGraph(f *ir.File) *wire.Msg {
	g := f.Graph
	b.anonFuncs = nil
	msg := wire.NewMsg(wire.MsgGraph)
	msg.Set(wire.Graph_ID, wire.StringValue(b.graphID(f.Path)))
	msg.Set(wire.Graph_Name, wire.StringValue(g.Name))
	msg.Set(wire.Graph_Declare, wire.VarintValue(graphDeclareValue(g)))
	fieldPos := map[string]string{}
	for _, fld := range g.Fields {
		if p := b.posString(fld.NameSpan); p != "" {
			fieldPos[fld.Name] = p
		}
	}
	if len(g.Fields) > 0 {
		for i := range g.Fields {
			msg.Add(wire.Graph_Variables, wire.MessageValue{Msg: b.emitVarDef(f.Path, g, &g.Fields[i], fieldPos)})
		}
	}
	var fns []*wire.Msg
	for i := range g.Funcs {
		fns = append(fns, b.emitFunc(f.Path, g, fieldPos, &g.Funcs[i], 0))
	}
	if len(g.Events) > 0 {
		for i := range g.Events {
			if r := b.emitEventRule(f.Path, g, fieldPos, &g.Events[i]); r != nil {
				msg.Add(wire.Graph_Rules, wire.MessageValue{Msg: r})
			}
		}
	}
	for i := 0; i < len(b.anonFuncs); i++ {
		fns = append(fns, b.emitAnonFunc(b.anonFuncs[i]))
	}
	for _, fn := range fns {
		msg.Add(wire.Graph_Functions, wire.MessageValue{Msg: fn})
	}
	return msg
}

func fieldTypeOf(fld *ir.Field) ir.TypeRef {
	if fld.Type != nil {
		return *fld.Type
	}
	if fld.Init != nil && fld.Init.HasType {
		return fld.Init.Type
	}
	return ir.TypeRef{Class: ir.TypeUnknown}
}

func (b *builder) emitVarDef(path string, g *ir.Graph, fld *ir.Field, fieldPos map[string]string) *wire.Msg {
	pos := b.posString(fld.NameSpan)
	if pos == "" {
		b.unsupported(fld.NameSpan, "vardef %s missing name span", fld.Name)
	}
	m := wire.NewMsg(wire.MsgVarDef)
	m.Set(wire.VarDef_ID, wire.StringValue(pos))
	m.Set(wire.VarDef_Name, wire.StringValue(fld.Name))
	typ := fieldTypeOf(fld)
	if id, ok := b.storageTypeIDOK(typ); ok {
		if id != 0 {
			m.Set(wire.VarDef_TypeID, wire.VarintValue(id))
		}
	} else if typePresent(typ) {
		b.diag(RuleEmitMissingID, fld.NameSpan, "vardef %s unresolved storage type ID", fld.Name)
	}
	var initVal *wire.Msg
	if fld.Init != nil {
		fc := newFnCtx(b, g, path, fieldPos, 0)
		initVal = b.emitValueExpr(fc, fld.Init)
	} else {
		initVal = b.zeroValue(typ)
	}
	if initVal != nil && len(initVal.V) > 0 {
		m.Set(wire.VarDef_Value, wire.MessageValue{Msg: initVal})
	}
	return m
}

func (b *builder) emitFunc(path string, g *ir.Graph, fields map[string]string, fn *ir.Func, paramStart int) *wire.Msg {
	fc := newFnCtx(b, g, path, fields, paramStart)
	m := wire.NewMsg(wire.MsgFuncCaller)
	namePos := b.posString(fn.NameSpan)
	if namePos == "" {
		namePos = b.posString(fn.Span)
	}
	if namePos != "" {
		m.Set(wire.FuncCaller_ID, wire.StringValue(namePos))
	}
	m.Set(wire.FuncCaller_Name, wire.StringValue(fn.Name))
	m.Set(wire.FuncCaller_Type, wire.VarintValue(b.opcode(dialect.OpCodeBlock, fn.Span)))
	var keys []*wire.Msg
	var defs []*wire.Msg
	anyOut := false
	for _, p := range fn.Params {
		// Stock param-key position: the out keyword span for
		// out params (Param.Span starts there), name token
		// otherwise.
		pPos := b.posString(p.NameSpan)
		if p.Out {
			if sp := b.posString(p.Span); sp != "" {
				pPos = sp
			}
		}
		if pPos == "" {
			pPos = b.posString(fn.Span)
		}
		if pPos == "" {
			b.unsupported(p.NameSpan, "param %s of %s missing name span", p.Name, fn.Name)
		}
		keys = append(keys, wire.VarValueString(pPos))
		fc.declareLocal(p.Name, b.posString(p.NameSpan), p.Slot, p.NameSpan)
		def := wire.NewMsg(wire.MsgFuncDefParam)
		tid, tidOK := b.storageTypeIDOK(p.Type)
		if tidOK && tid != 0 {
			def.Set(wire.FuncDefParam_Type, wire.VarintValue(tid))
			def.Set(wire.FuncDefParam_OutType, wire.VarintValue(tid))
		} else if !tidOK && typePresent(p.Type) {
			b.diag(RuleEmitMissingID, p.NameSpan, "param %s unresolved storage type ID", p.Name)
		}
		if p.Out {
			anyOut = true
			def.Set(wire.FuncDefParam_IsUpvalue, wire.VarintValue(1))
			// V1 lowerParams: out params carry the string type
			// in the primary Type slot (the upvalue name type).
			if strID, ok := pinOf(dialect.BuiltinString); ok {
				def.Set(wire.FuncDefParam_Type, wire.VarintValue(strID))
			}
		}
		defs = append(defs, def)
	}
	m.Set(wire.FuncCaller_Params, wire.MessageValue{Msg: listVal(keys)})
	if len(defs) > 0 {
		for _, d := range defs {
			m.Add(wire.FuncCaller_DefParamInfos, wire.MessageValue{Msg: d})
		}
	}
	if anyOut {
		m.Set(wire.FuncCaller_UseUpvalue, wire.VarintValue(1))
	}
	// $modify numbering offsets from the post-param frame base
	// (V3 fc.baseSlot reset before the body).
	fc.slotBase = fc.nextSlot
	body := b.emitStmts(fc, fn.Body)
	for _, s := range body {
		m.Add(wire.FuncCaller_SubCallerData, wire.MessageValue{Msg: s})
	}
	retID := dialect.RetVoid
	setRet := true
	if fn.Result != nil {
		if id, ok := b.returnTypeIDOf(*fn.Result); ok {
			retID = id
			if id == 0 {
				setRet = false // object result: V1 omits f9
			}
		} else {
			b.diag(RuleEmitMissingID, fn.NameSpan, "result type of %s unresolved", fn.Name)
			retID = 0
		}
	}
	if setRet {
		m.Set(wire.FuncCaller_ReturnType, wire.VarintValue(retID))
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
		b.diag(RuleEmitMissingID, ev.NameSpan, "event rule %s missing event ID mapping", ev.Segments[len(ev.Segments)-1])
		return nil
	}
	fn := &ir.Func{
		Name: ev.Segments[len(ev.Segments)-1], NameSpan: ev.NameSpan,
		Params: ev.Params, Body: ev.Body, Span: ev.Span,
	}
	m := b.emitFunc(path, g, fields, fn, 0)
	delete(m.V, wire.FuncCaller_ReturnType)
	r := wire.NewMsg(wire.MsgRule)
	r.Set(wire.Rule_EventType, wire.VarintValue(id))
	r.Set(wire.Rule_CallerData, wire.MessageValue{Msg: m})
	return r
}

// eventIDFor resolves a builtin event ID from the mirror
// (project events arrive with allocated IDs on the listener).
func (b *builder) eventIDFor(name string) (uint64, bool) {
	if b.deps.Mirror != nil {
		for _, file := range sortedKeys(b.deps.Mirror.EventsByFile) {
			if id, ok := b.deps.Mirror.EventsByFile[file][name]; ok && id != 0 {
				return uint64(id), true
			}
		}
	}
	return 0, false
}

func sortedKeys(m map[string]map[string]int64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

// registerAnon assigns the next funcpoint slot in a static
// graph (V1 anonymousTable: base = named func count).
func (b *builder) registerAnon(fc *fnCtx, fn *ir.Func) (int, bool) {
	if fc.graph == nil || !fc.graph.Static {
		b.unsupported(fn.Span, "anon func in non-static graph %s", fc.graphName)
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
