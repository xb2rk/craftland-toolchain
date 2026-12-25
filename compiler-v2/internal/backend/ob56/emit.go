package ob56

import (
	"fmt"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// OB56 stock opcode/type constants (observed in stock mini decode / v1 provenance).
// Provenance: values match v1 bind/opcodes and stock mini decode (F-M4B-002).
// DEBT-M4B-004: only values needed for current subset; expand via REA facts.
const (
	OpGetLocalVarByIndex   uint64 = 95
	OpProcessCtlReturn     uint64 = 1006
	OpCodeBlock            uint64 = 1011
	OpSetSelfGraphProperty uint64 = 2013
	OpGetSelfGraphProperty uint64 = 2014

	RetVoid uint64 = 18446744073709551615 // -1
	RetSub  uint64 = 18446744073709551614 // -2
)

// Stock type IDs (observed). DEBT-M4B-005: only int confirmed from stock decode.
const (
	TypeInt uint64 = 3
)

type Emitter struct {
	schema compwire.Schema
}

func NewEmitter(schema compwire.Schema) *Emitter {
	if schema == nil {
		schema = compwire.StockOB56Schema()
	}
	return &Emitter{schema: schema}
}

func (e *Emitter) Emit(prog *ir.Program) ([]byte, diag.Diagnostics) {
	if e.schema == nil {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "ob56 emit: nil schema"}}
	}
	if prog == nil || len(prog.Graphs) == 0 {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: "ob56 emit: no graph"}}
	}
	g := &prog.Graphs[0]
	msg := e.buildGraph(g)
	inner, err := compwire.Encode(msg, e.schema)
	if err != nil {
		return nil, diag.Diagnostics{{Severity: diag.SeverityError, Code: diag.CodeInvariantError, Message: err.Error()}}
	}
	return compwire.WrapBlob(inner), nil
}

func (e *Emitter) buildGraph(g *ir.Graph) *compwire.Msg {
	msg := compwire.NewMsg("Graph")
	msg.SetStr(1, graphID(g.Name))
	msg.SetStr(5, g.Name)
	msg.SetVar(6, 21) // observed static graph declare (F-M4B-002/stock decode)

	fieldSpan := map[ir.SlotID]string{}
	fieldType := map[ir.SlotID]uint64{}
	for i := range g.Fields {
		f := &g.Fields[i]
		span := fmt.Sprintf("./Assets/%s.fcg:field:%s", g.Name, f.Name)
		fieldSpan[f.Slot] = span
		fieldType[f.Slot] = mapType(f.Type)
		vd := e.buildVarDef(g.Name, f, span)
		msg.Fields[3] = append(msg.Fields[3], compwire.M(vd))
	}

	for i := range g.Funcs {
		fn := e.buildFunc(g.Name, &g.Funcs[i], fieldSpan, fieldType)
		msg.Fields[4] = append(msg.Fields[4], compwire.M(fn))
	}
	return msg
}

func (e *Emitter) buildVarDef(graphName string, f *ir.Field, span string) *compwire.Msg {
	m := compwire.NewMsg("VarDef")
	m.SetStr(1, span)
	m.SetStr(2, f.Name)
	m.SetVar(3, mapType(f.Type))
	if f.Init != nil {
		m.SetMsg(4, buildVarValue(*f.Init))
	}
	_ = graphName
	return m
}

func (e *Emitter) buildFunc(graphName string, fn *ir.Func, fieldSpan map[ir.SlotID]string, fieldType map[ir.SlotID]uint64) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	span := fmt.Sprintf("./Assets/%s.fcg:func:%s", graphName, fn.Name)
	m.SetStr(1, span)
	m.SetStr(2, fn.Name)
	m.SetVar(3, OpCodeBlock)

	for _, p := range fn.Params {
		pm := compwire.NewMsg("VarValue")
		inner := compwire.NewMsg("VarValue")
		inner.SetStr(7, paramSpan(graphName, fn.Name, p.Name))
		pm.SetMsg(2, inner)
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	}
	// stock shows an extra f4 {f1=1} marker on funcs
	marker := compwire.NewMsg("VarValue")
	marker.SetVar(1, 1)
	m.Fields[4] = append(m.Fields[4], compwire.M(marker))

	for _, ins := range fn.Body {
		switch n := ins.(type) {
		case *ir.ReturnInstr:
			ret := e.buildReturn(graphName, fn.Name, n, fieldSpan)
			m.Fields[5] = append(m.Fields[5], compwire.M(ret))
		case *ir.AssignInstr:
			as := e.buildAssign(graphName, fn, n, fieldSpan, fieldType)
			if as != nil {
				m.Fields[5] = append(m.Fields[5], compwire.M(as))
			}
		}
	}

	for _, p := range fn.Params {
		dpi := compwire.NewMsg("FuncDefParam")
		dpi.SetVar(2, mapType(p.Type))
		dpi.SetVar(3, mapType(p.Type))
		m.Fields[8] = append(m.Fields[8], compwire.M(dpi))
	}

	if fn.ReturnType != 0 {
		m.SetVar(9, mapType(fn.ReturnType))
	} else {
		m.SetVar(9, RetVoid)
	}
	_ = fieldType
	return m
}

func (e *Emitter) buildReturn(graphName, fnName string, r *ir.ReturnInstr, fieldSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:return", graphName, fnName))
	m.SetStr(2, "Invoke ProcessCtlReturn")
	m.SetVar(3, OpProcessCtlReturn)
	if r.Value != nil {
		arg := e.buildValueExpr(graphName, fnName, *r.Value, fieldSpan)
		pm := compwire.NewMsg("VarValue")
		pm.SetMsg(3, arg)
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	}
	return m
}

func (e *Emitter) buildAssign(graphName string, fn *ir.Func, a *ir.AssignInstr, fieldSpan map[ir.SlotID]string, fieldType map[ir.SlotID]uint64) *compwire.Msg {
	fspan, isField := fieldSpan[a.Target]
	if !isField {
		return nil
	}
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:assign:%d", graphName, fn.Name, a.Target))
	m.SetStr(2, "Invoke SetSelfGraphProperty")
	m.SetVar(3, OpSetSelfGraphProperty)
	ref := compwire.NewMsg("VarValue")
	ref.SetStr(7, fspan)
	m.Fields[4] = append(m.Fields[4], compwire.M(ref))
	val := e.buildValueExpr(graphName, fn.Name, a.Value, fieldSpan)
	pm := compwire.NewMsg("VarValue")
	pm.SetMsg(3, val)
	m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	fl := compwire.NewMsg("VarValue")
	fl.SetVar(5, 0)
	m.Fields[4] = append(m.Fields[4], compwire.M(fl))
	m.SetVar(9, RetSub)
	_ = fieldType
	return m
}

func (e *Emitter) buildValueExpr(graphName, fnName string, v ir.Value, fieldSpan map[ir.SlotID]string) *compwire.Msg {
	switch v.Kind {
	case ir.ValueNameRef:
		if fspan, ok := fieldSpan[v.RefSlot]; ok {
			m := compwire.NewMsg("FuncCaller")
			m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:get:%s", graphName, fnName, v.RefName))
			m.SetStr(2, "Invoke GetSelfGraphProperty")
			m.SetVar(3, OpGetSelfGraphProperty)
			ref := compwire.NewMsg("VarValue")
			ref.SetStr(7, fspan)
			m.Fields[4] = append(m.Fields[4], compwire.M(ref))
			return m
		}
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:local:%s", graphName, fnName, v.RefName))
		m.SetStr(2, "Invoke GetLocalVarByIndex")
		m.SetVar(3, OpGetLocalVarByIndex)
		idx := compwire.NewMsg("VarValue")
		idx.SetVar(5, uint64(v.RefSlot))
		m.Fields[4] = append(m.Fields[4], compwire.M(idx))
		ps := compwire.NewMsg("VarValue")
		ps.SetStr(7, paramSpan(graphName, fnName, v.RefName))
		m.Fields[4] = append(m.Fields[4], compwire.M(ps))
		return m
	case ir.ValueInt:
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(2, "Literal")
		pm := compwire.NewMsg("VarValue")
		pm.SetVar(5, uint64(v.Int))
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
		return m
	default:
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(2, "Unknown")
		return m
	}
}

func buildVarValue(v ir.Value) *compwire.Msg {
	m := compwire.NewMsg("VarValue")
	switch v.Kind {
	case ir.ValueInt:
		m.SetVar(5, uint64(v.Int))
	case ir.ValueBool:
		if v.Bool {
			m.SetVar(4, 1)
		} else {
			m.SetVar(4, 0)
		}
	case ir.ValueString:
		m.SetStr(7, v.String)
	}
	return m
}

func paramSpan(graphName, fnName, pName string) string {
	return fmt.Sprintf("./Assets/%s.fcg:func:%s:param:%s", graphName, fnName, pName)
}

func mapType(t ir.TypeID) uint64 {
	// v2 sema assigns dynamic TypeIDs; we need name-based mapping at emit time.
	// But lowered IR lost the name. For now: nonzero => int(3) for mini subset.
	// The real fix is to carry type names or a type table; tracked as DEBT-M4B-005.
	if t != 0 {
		return TypeInt
	}
	return 0
}

func graphID(name string) string {
	// Stock graph ID observed as base64url(prefix + "./Assets/<Name>.fcg").
	// Prefix bytes observed constant across mini fixture (F-M4A-003 / F-M4B-002).
	// DEBT-M4B-003: prefix meaning not REA-confirmed; confirm via REA+Ghidra.
	prefix := []byte{0xBB, 0xAD, 0x73, 0xE0, 0x5C, 0x3D}
	path := []byte("./Assets/" + name + ".fcg")
	b := make([]byte, 0, len(prefix)+len(path))
	b = append(b, prefix...)
	b = append(b, path...)
	return base64URLEncode(b)
}

func base64URLEncode(b []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	out := make([]byte, 0, (len(b)*4/3)+4)
	for i := 0; i < len(b); i += 3 {
		var n uint32
		remain := len(b) - i
		n |= uint32(b[i]) << 16
		if remain > 1 {
			n |= uint32(b[i+1]) << 8
		}
		if remain > 2 {
			n |= uint32(b[i+2])
		}
		out = append(out, alphabet[(n>>18)&63], alphabet[(n>>12)&63])
		if remain > 1 {
			out = append(out, alphabet[(n>>6)&63])
		} else {
			out = append(out, '=')
		}
		if remain > 2 {
			out = append(out, alphabet[n&63])
		} else {
			out = append(out, '=')
		}
	}
	return string(out)
}

// StockGraphID returns the stock-observed graph ID for a graph name/path basis.
// DEBT-M4B-003: prefix observed, not REA-confirmed.
func StockGraphID(name string) string { return graphID(name) }
