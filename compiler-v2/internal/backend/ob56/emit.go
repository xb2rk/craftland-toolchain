package ob56

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/internal/compwire"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// OB56 stock opcode/type constants (observed in stock mini decode / v1 provenance).
// Provenance: values match v1 bind/opcodes and stock mini decode (F-M4B-002).
// DEBT-M4B-004: subset only; expand via REA facts when mismatch found.
const (
	OpSetLocalVarByIndex   uint64 = 94
	OpGetLocalVarByIndex   uint64 = 95
	OpArithmetic           uint64 = 1061
	OpCompare              uint64 = 1060
	OpNot                  uint64 = 1065
	OpProcessCtlIf         uint64 = 1001
	OpProcessCtlWhile      uint64 = 1007
	OpProcessCtlBreak      uint64 = 1004
	OpProcessCtlContinue   uint64 = 1005
	OpProcessCtlReturn     uint64 = 1006
	OpCodeBlock            uint64 = 1011
	OpInvokeGraphFunc      uint64 = 1012
	OpInvokeFunc           uint64 = 1014
	OpDefLocalVar          uint64 = 2004
	OpSetSelfGraphProperty uint64 = 2013
	OpGetSelfGraphProperty uint64 = 2014
	OpThisEntity           uint64 = 10000
	OpGlobalEntity         uint64 = 10002
	OpGetGlobalEntity      uint64 = 10002

	RetVoid uint64 = 18446744073709551615 // -1
	RetSub  uint64 = 18446744073709551614 // -2
)

// Stock type IDs (observed). DEBT-M4B-005: minimal mapping.
const (
	TypeInt        uint64 = 3
	TypeEntity     uint64 = 100760
	TypeArithmetic uint64 = 7
)

type RuntimeTypeInterner interface {
	InternRuntimeEntity(name string) uint64
	InternFuncSig(sig string) uint64
}

type Emitter struct {
	schema            compwire.Schema
	ResolveStorageType func(typeName string) (uint64, bool)
	// BuiltinResultTypeID returns stock type ID for builtin call/result names (debt bridge).
	BuiltinResultTypeID func(name string) (uint64, bool)
	// IDAlloc is the deterministic allocator (stock-seq/hash). Used to compute type IDs
	// when no explicit override exists (F-M4B-003 root debt pay-down).
	IDAlloc *IDAlloc
	// SymAlloc is v1-ported symbol/type allocator core (F-M4B-003 root).
	SymAlloc RuntimeTypeInterner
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
	asset := g.SourceName
	if asset == "" { asset = g.Name + ".fcg" }
	asset = filepath.Base(asset)
	if !strings.Contains(asset, ".") { asset = asset + ".fcg" }
	msg.SetStr(1, StockGraphIDFromPath("./Assets/" + asset))
	msg.SetStr(5, g.Name)
	msg.SetVar(6, 21) // observed static graph declare (F-M4B-002/stock decode)

	fieldSpan := map[ir.SlotID]string{}
	fieldType := map[ir.SlotID]ir.TypeID{}
	for i := range g.Fields {
		f := &g.Fields[i]
		span := f.Span
		if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:field:%s", g.Name, f.Name) }
		fieldSpan[f.Slot] = span
		fieldType[f.Slot] = f.Type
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
	ft := resolveTypeID(f.TypeName, f.Type)
	m.SetVar(3, ft)
	if f.Init != nil {
		m.SetMsg(4, buildVarValue(*f.Init, ft))
	} else {
		// Stock emits default init for fields (proven: int field -> f4 msg {f5 var=0}).
		m.SetMsg(4, buildVarValue(zeroValueForType(f.TypeName, f.Type), ft))
	}
	_ = graphName
	return m
}

func (e *Emitter) buildFunc(graphName string, fn *ir.Func, fieldSpan map[ir.SlotID]string, fieldType map[ir.SlotID]ir.TypeID) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	span := fn.Span
	if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s", graphName, fn.Name) }
	m.SetStr(1, span)
	m.SetStr(2, fn.Name)
	m.SetVar(3, OpCodeBlock)

	localSpan := map[ir.SlotID]string{}
	if len(fn.Params) == 0 {
		// stock marker for no-param func
		marker := compwire.NewMsg("VarValue")
		marker.SetVar(1, 1)
		m.Fields[4] = append(m.Fields[4], compwire.M(marker))
	} else {
		pm := compwire.NewMsg("VarValue")
		for _, p := range fn.Params {
			inner := compwire.NewMsg("VarValue")
			ps := p.Span
			if ps == "" { ps = paramSpan(graphName, fn.Name, p.Name) }
			inner.SetStr(7, ps)
			pm.Fields[2] = append(pm.Fields[2], compwire.M(inner))
			localSpan[p.Slot] = ps
		}
		pm.SetVar(1, 1) // stock marker once per func
		pm.SetOrder(2, 1) // stock emits param descriptor(s) before marker
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	}
	for _, ins := range fn.Body {
		if ld, ok := ins.(*ir.LocalDeclInstr); ok {
			if ld.Span != "" { localSpan[ld.Slot] = ld.Span }
		}
	}

	for _, ins := range fn.Body {
		switch n := ins.(type) {
		case *ir.ReturnInstr:
			ret := e.buildReturn(graphName, fn.Name, n, fieldSpan, localSpan)
			m.Fields[5] = append(m.Fields[5], compwire.M(ret))
		case *ir.AssignInstr:
			as := e.buildAssign(graphName, fn, n, fieldSpan, localSpan)
			if as != nil {
				m.Fields[5] = append(m.Fields[5], compwire.M(as))
			}
		case *ir.LocalDeclInstr:
			ld := e.buildLocalDecl(graphName, fn.Name, n, fieldSpan, localSpan)
			m.Fields[5] = append(m.Fields[5], compwire.M(ld))
		case *ir.ExprInstr:
			ex := e.buildExprStmt(graphName, fn.Name, n, fieldSpan, localSpan)
			if ex != nil {
				m.Fields[5] = append(m.Fields[5], compwire.M(ex))
			}
		case *ir.IfInstr:
			m.Fields[5] = append(m.Fields[5], compwire.M(e.buildIf(graphName, fn.Name, n, fieldSpan, localSpan)))
		case *ir.WhileInstr:
			m.Fields[5] = append(m.Fields[5], compwire.M(e.buildWhile(graphName, fn.Name, n, fieldSpan, localSpan)))
		case *ir.BreakInstr:
			m.Fields[5] = append(m.Fields[5], compwire.M(e.buildSimpleStmt(n.Span, "Invoke ProcessCtlBreak", OpProcessCtlBreak)))
		case *ir.ContinueInstr:
			m.Fields[5] = append(m.Fields[5], compwire.M(e.buildSimpleStmt(n.Span, "Invoke ProcessCtlContinue", OpProcessCtlContinue)))
		case *ir.FieldAssignInstr:
			if fa := e.buildFieldAssign(graphName, fn.Name, n, fieldSpan, localSpan); fa != nil {
				m.Fields[5] = append(m.Fields[5], compwire.M(fa))
			}
		}
	}

	for _, p := range fn.Params {
		dpi := compwire.NewMsg("FuncDefParam")
		pt, ok := builtinTypeID(p.TypeName)
		if !ok { pt = resolveTypeID("", p.Type) }
		dpi.SetVar(2, pt)
		dpi.SetVar(3, pt)
		m.Fields[8] = append(m.Fields[8], compwire.M(dpi))
	}

	{
		rt := uint64(0)
		if id, ok := builtinTypeID(fn.ReturnTypeName); ok {
			rt = id
		} else if fn.ReturnTypeName == "" {
			rt = resolveTypeID("", fn.ReturnType)
			if rt == 0 && e.ResolveStorageType != nil { if id, ok := e.ResolveStorageType(fn.Name+":return"); ok { rt = id } }
		} else {
			if e.ResolveStorageType != nil { if id, ok := e.ResolveStorageType(fn.ReturnTypeName); ok { rt = id } }
			if rt == 0 && e.ResolveStorageType != nil { if id, ok := e.ResolveStorageType(fn.Name+":return"); ok { rt = id } }
			if rt == 0 && e.SymAlloc != nil && fn.ReturnTypeName != "" { rt = e.SymAlloc.InternFuncSig(fn.ReturnTypeName) } // debt: order-sensitive
			if rt == 0 && e.IDAlloc != nil && fn.ReturnTypeName != "" { rt = e.IDAlloc.ID("funcsig", fn.ReturnTypeName) } // debt: order-sensitive
		}
		if rt != 0 { m.SetVar(9, rt) } else { m.SetVar(9, RetVoid) }
	}
	_ = fieldType
	return m
}

func (e *Emitter) buildReturn(graphName, fnName string, r *ir.ReturnInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	span := r.Span
	if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:return", graphName, fnName) }
	m.SetStr(1, span)
	m.SetStr(2, "Invoke ProcessCtlReturn")
	m.SetVar(3, OpProcessCtlReturn)
	if r.Value != nil {
		pm := e.buildOperand(*r.Value, graphName, fnName, fieldSpan, localSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	} else {
		// Stock emits an empty f4 marker for void return (proven: Void fixture).
		m.Fields[4] = append(m.Fields[4], compwire.M(compwire.NewMsg("VarValue")))
	}
	return m
}

func (e *Emitter) buildAssign(graphName string, fn *ir.Func, a *ir.AssignInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	if fspan, isField := fieldSpan[a.Target]; isField {
		m := compwire.NewMsg("FuncCaller")
		span := a.Span
		if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:assign:%d", graphName, fn.Name, a.Target) }
		m.SetStr(1, span)
		m.SetStr(2, "Invoke SetSelfGraphProperty")
		m.SetVar(3, OpSetSelfGraphProperty)
		ref := compwire.NewMsg("VarValue")
		ref.SetStr(7, fspan)
		m.Fields[4] = append(m.Fields[4], compwire.M(ref))
		val := e.buildOperand(a.Value, graphName, fn.Name, fieldSpan, localSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(val))
		fl := compwire.NewMsg("VarValue")
		fl.SetVar(5, 0)
		m.Fields[4] = append(m.Fields[4], compwire.M(fl))
		m.SetVar(9, RetSub)
		return m
	}
	if declSpan, isLocal := localSpan[a.Target]; isLocal {
		// Stock-proven (AssignLocal): SetLocalVarByIndex op 94, args [index, value, 0, declSpan], f9=RetSub.
		m := compwire.NewMsg("FuncCaller")
		span := a.Span
		if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:assign_local:%d", graphName, fn.Name, a.Target) }
		m.SetStr(1, span)
		m.SetStr(2, "Invoke SetLocalVarByIndex")
		m.SetVar(3, OpSetLocalVarByIndex)
		idx := compwire.NewMsg("VarValue"); idx.SetVar(5, uint64(a.Target)); m.Fields[4] = append(m.Fields[4], compwire.M(idx))
		val := e.buildOperand(a.Value, graphName, fn.Name, fieldSpan, localSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(val))
		fl := compwire.NewMsg("VarValue"); fl.SetVar(5, 0); m.Fields[4] = append(m.Fields[4], compwire.M(fl))
		ds := compwire.NewMsg("VarValue"); ds.SetStr(7, declSpan); m.Fields[4] = append(m.Fields[4], compwire.M(ds))
		m.SetVar(9, RetSub)
		return m
	}
	return nil
}

func (e *Emitter) storageTypeID(name string, fallback ir.TypeID) uint64 {
	if name != "" && e.ResolveStorageType != nil {
		if id, ok := e.ResolveStorageType(name); ok { return id }
	}
	// Provenance: compiler/testdata/toolchain/BuiltinSymbol.json (bool=2,int=3,float=4,string=5).
	// object storage: PinObject/zero (stock evidence: Symbols.fcg).
	switch name {
	case "int":
		return TypeInt
	case "bool":
		return 2
	case "string":
		return 5
	case "float":
		return 4
	case "object":
		return 0 // stock evidence: Symbols.fcg object local encodes as PinObject (f16=1 only, no f17)
	case "":
		return resolveTypeID("", fallback)
	default:
		// unknown/custom: deterministic stable ID (consistent with fccb emitter)
		return hashID("type", name)
	}
}

func (e *Emitter) buildLocalDecl(graphName, fnName string, n *ir.LocalDeclInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	declSpan := n.Span
	if declSpan == "" { declSpan = fmt.Sprintf("./Assets/%s.fcg:func:%s:local:%s", graphName, fnName, n.Name) }
	m.SetStr(1, declSpan)
	m.SetStr(2, "Invoke DefLocalVar")
	m.SetVar(3, OpDefLocalVar)
	// arg0: declaration span
	a0 := compwire.NewMsg("VarValue")
	a0.SetStr(7, declSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(a0))
	// arg1: value
	if n.Init != nil {
		pm := e.buildOperand(*n.Init, graphName, fnName, fieldSpan, localSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	} else {
		// Stock emits typed zero default for no-init locals (proven: LocalNoInit int -> f5 var=0).
		pm := buildVarValue(zeroValueForType(n.TypeName, n.Type), 0)
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
	}
	// arg2: type operand (boxed type / StorageID).
	// Stock/provenance (v1 bind): storageTypeIDFor(alias)=PinObject(0, f16 only),
	// plain int => type id (e.g. 3) encoded as f17 then f16.
	to := compwire.NewMsg("VarValue")
	typeID := e.storageTypeID(n.TypeName, n.Type)
	// Infer only when source omitted type (var x = 1). Do not override explicit typed locals.
	if typeID == 0 && n.Init != nil && n.TypeName == "" {
		typeID = inferValueTypeID(*n.Init)
	}
	if typeID != 0 {
		to.SetVar(17, typeID)
		to.SetVar(16, 1) // IsInt64
		to.SetOrder(17, 16)
	} else {
		to.SetVar(16, 1) // IsInt64; zero value omitted (PinObject/zero)
	}
	m.Fields[4] = append(m.Fields[4], compwire.M(to))
	m.SetVar(9, RetSub)
	return m
}


func inferValueTypeID(v ir.Value) uint64 {
	switch v.Kind {
	case ir.ValueInt:
		return TypeInt
	case ir.ValueBool:
		return 2
	case ir.ValueFloat:
		return 4 // stock-proven
	case ir.ValueString:
		return 5 // BuiltinSymbol.json
	default:
		return 0
	}
}
func (e *Emitter) buildExprStmt(graphName, fnName string, n *ir.ExprInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	if n.Value.Kind == ir.ValueCall && n.Value.Call != nil {
		m := e.buildCall(graphName, fnName, n.Value.Call, fieldSpan, localSpan, n.Value.Span)
		if n.Value.Span != "" { m.SetStr(1, n.Value.Span) } else if n.Span != "" { m.SetStr(1, n.Span) }
		return m
	}
	return nil
}

// buildOperand returns an arg-ready VarValue (stock-shaped).
// Scalars encode as plain VarValue fields; complex exprs wrap a FuncCaller in f3.
func (e *Emitter) buildOperand(v ir.Value, graphName, fnName string, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	switch v.Kind {
	case ir.ValueInt:
		pm := compwire.NewMsg("VarValue")
		pm.SetVar(5, uint64(v.Int))
		return pm
	case ir.ValueFloat:
		pm := compwire.NewMsg("VarValue")
		pm.SetF32(6, float32(v.Float)) // DEBT: confirm stock float wire (f32 vs f64) via REA
		return pm
	case ir.ValueBool:
		pm := compwire.NewMsg("VarValue")
		if v.Bool { pm.SetVar(4, 1) } else { pm.SetVar(4, 0) }
		return pm
	case ir.ValueString:
		pm := compwire.NewMsg("VarValue")
		pm.SetStr(7, v.String)
		return pm
	case ir.ValueNil, ir.ValueNone:
		return compwire.NewMsg("VarValue")
	default:
		inner := e.buildValueExpr(graphName, fnName, v, fieldSpan, localSpan)
		pm := compwire.NewMsg("VarValue")
		pm.SetMsg(3, inner)
		return pm
	}
}

func (e *Emitter) builtinResultTypeID(name, runtimeName string) (uint64, bool) {
	if e.BuiltinResultTypeID != nil {
		if id, ok := e.BuiltinResultTypeID(name); ok { return id, true }
	}
	if e.SymAlloc != nil {
		return e.SymAlloc.InternRuntimeEntity(runtimeName), true
	}
	return 0, false
}

func (e *Emitter) buildValueExpr(graphName, fnName string, v ir.Value, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	switch v.Kind {
	case ir.ValueNameRef:
		if fspan, ok := fieldSpan[v.RefSlot]; ok {
			m := compwire.NewMsg("FuncCaller")
			span := v.Span
			if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:get:%s", graphName, fnName, v.RefName) }
			m.SetStr(1, span)
			m.SetStr(2, "Invoke GetSelfGraphProperty")
			m.SetVar(3, OpGetSelfGraphProperty)
			ref := compwire.NewMsg("VarValue")
			ref.SetStr(7, fspan)
			m.Fields[4] = append(m.Fields[4], compwire.M(ref))
			return m
		}
		m := compwire.NewMsg("FuncCaller")
		span := v.Span
		if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:local:%s", graphName, fnName, v.RefName) }
		m.SetStr(1, span)
		m.SetStr(2, "Invoke GetLocalVarByIndex")
		m.SetVar(3, OpGetLocalVarByIndex)
		idx := compwire.NewMsg("VarValue")
		idx.SetVar(5, uint64(v.RefSlot))
		m.Fields[4] = append(m.Fields[4], compwire.M(idx))
		// second arg: reference to the local/param declaration span (stock shape)
		declSpan := localSpan[v.RefSlot]
		if declSpan == "" { declSpan = span }
		ps := compwire.NewMsg("VarValue")
		ps.SetStr(7, declSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(ps))
		return m
	case ir.ValueInt:
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(2, "Literal")
		pm := compwire.NewMsg("VarValue")
		pm.SetVar(5, uint64(v.Int))
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
		return m
	case ir.ValueFloat:
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(2, "Literal")
		pm := compwire.NewMsg("VarValue")
		pm.SetF32(6, float32(v.Float)) // DEBT
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
		return m
	case ir.ValueCall:
		if v.Call == nil {
			return unknownExpr()
		}
		m := e.buildCall(graphName, fnName, v.Call, fieldSpan, localSpan, v.Span)
		if v.Span != "" { m.SetStr(1, v.Span) }
		return m
	case ir.ValueBinary:
		m := e.buildBinary(graphName, fnName, v.Binary, fieldSpan, localSpan)
		if v.Span != "" { m.SetStr(1, v.Span) }
		return m
	case ir.ValueUnary:
		m := e.buildUnary(graphName, fnName, v.Unary, fieldSpan, localSpan)
		if v.Span != "" { m.SetStr(1, v.Span) }
		return m
	case ir.ValueBool:
		m := compwire.NewMsg("FuncCaller")
		m.SetStr(2, "Literal")
		pm := compwire.NewMsg("VarValue")
		if v.Bool { pm.SetVar(4, 1) } else { pm.SetVar(4, 0) }
		m.Fields[4] = append(m.Fields[4], compwire.M(pm))
		return m
	case ir.ValueGlobalEntity:
		m := compwire.NewMsg("FuncCaller")
		if v.Span != "" { m.SetStr(1, v.Span) }
		m.SetStr(2, "Invoke GetGlobalEntity")
		m.SetVar(3, OpGlobalEntity)
		if id, ok := e.builtinResultTypeID("GetGlobalEntity", "globalEntity"); ok { m.SetVar(9, id) }
		return m
	case ir.ValueThisEntity:
		m := compwire.NewMsg("FuncCaller")
		if v.Span != "" { m.SetStr(1, v.Span) }
		m.SetStr(2, "Invoke ThisEntity")
		m.SetVar(3, OpThisEntity)
		if id, ok := e.builtinResultTypeID("ThisEntity", "thisEntity"); ok { m.SetVar(9, id) }
		return m
	case ir.ValueNil, ir.ValueNone:
		return unknownExpr()
	default:
		return unknownExpr()
	}
}

func (e *Emitter) buildBinary(graphName, fnName string, b *ir.BinaryValue, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	opcode, name, sel, retType := binarySpec(b.Op)
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:bin", graphName, fnName))
	m.SetStr(2, name)
	m.SetVar(3, opcode)
	left := e.buildOperand(b.Left, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(left))
	selMsg := compwire.NewMsg("VarValue")
	selMsg.SetVar(5, sel)
	m.Fields[4] = append(m.Fields[4], compwire.M(selMsg))
	right := e.buildOperand(b.Right, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(right))
	m.SetVar(9, retType)
	return m
}

// binarySpec maps a lowered binary op to (opcode, name, selector, retType).
// Provenance: v1 bind/operators.go + opcodes.go (OpCompare=1060, OpArithmetic=1061).
func binarySpec(op ir.BinaryOp) (uint64, string, uint64, uint64) {
	switch op {
	case ir.OpAdd:
		return OpArithmetic, "Invoke Arithmetic", 1, TypeArithmetic
	case ir.OpSub:
		return OpArithmetic, "Invoke Arithmetic", 2, TypeArithmetic
	case ir.OpMul:
		return OpArithmetic, "Invoke Arithmetic", 3, TypeArithmetic
	case ir.OpDiv:
		return OpArithmetic, "Invoke Arithmetic", 4, TypeArithmetic
	case ir.OpLt:
		return OpCompare, "Invoke Compare", 1, 2
	case ir.OpLe:
		return OpCompare, "Invoke Compare", 2, 2
	case ir.OpGe:
		return OpCompare, "Invoke Compare", 3, 2
	case ir.OpGt:
		return OpCompare, "Invoke Compare", 4, 2
	case ir.OpEq:
		return OpCompare, "Invoke Compare", 5, 2
	case ir.OpNe:
		return OpCompare, "Invoke Compare", 6, 2
	case ir.OpAnd:
		return OpCompare, "Invoke Compare", 7, 2
	case ir.OpOr:
		return OpCompare, "Invoke Compare", 8, 2
	default:
		return OpArithmetic, "Invoke Arithmetic", 1, TypeArithmetic
	}
}



func (e *Emitter) buildFieldAssign(graphName, fnName string, n *ir.FieldAssignInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	// DEBT: full v1 field-assign shape (self vs object, property ids) not fully ported.
	// Generic best-effort: SetSelfGraphProperty when field span known on this graph.
	m := compwire.NewMsg("FuncCaller")
	if n.Span != "" { m.SetStr(1, n.Span) }
	// Try resolve as self graph property by matching field name span
	for _, span := range fieldSpan {
		// fieldSpan keyed by slot; we don't have name->span map here, so fall back below.
		_ = span
		break
	}
	// Fallback: emit SetGraphField-style call with object + field name + value.
	m.SetStr(2, "Invoke SetGraphField")
	m.SetVar(3, 2002) // OpSetGraphField
	obj := e.buildOperand(n.Object, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(obj))
	name := compwire.NewMsg("VarValue")
	name.SetStr(7, n.Field)
	m.Fields[4] = append(m.Fields[4], compwire.M(name))
	val := e.buildOperand(n.Value, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(val))
	m.SetVar(9, RetSub)
	return m
}
func (e *Emitter) buildSimpleStmt(span, name string, op uint64) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	if span != "" { m.SetStr(1, span) }
	m.SetStr(2, name)
	m.SetVar(3, op)
	m.SetVar(9, RetSub)
	return m
}

func exprLeftSpan(v ir.Value, localSpan map[ir.SlotID]string) string {
	switch v.Kind {
	case ir.ValueNameRef:
		// stock uses the use-site span (e.g. condition left operand) for CodeBlock f1.
		return v.Span
	case ir.ValueBinary:
		if v.Binary != nil { return exprLeftSpan(v.Binary.Left, localSpan) }
	case ir.ValueUnary:
		if v.Unary != nil { return exprLeftSpan(v.Unary.X, localSpan) }
	}
	return v.Span
}

func (e *Emitter) emitBodyInstrs(dst *compwire.Msg, graphName, fnName string, body []ir.Instr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) {
	for _, ins := range body {
		switch n := ins.(type) {
		case *ir.ReturnInstr:
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildReturn(graphName, fnName, n, fieldSpan, localSpan)))
		case *ir.AssignInstr:
			if as := e.buildAssign(graphName, &ir.Func{Name: fnName}, n, fieldSpan, localSpan); as != nil {
				dst.Fields[5] = append(dst.Fields[5], compwire.M(as))
			}
		case *ir.LocalDeclInstr:
			if n.Span != "" { localSpan[n.Slot] = n.Span }
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildLocalDecl(graphName, fnName, n, fieldSpan, localSpan)))
		case *ir.ExprInstr:
			if ex := e.buildExprStmt(graphName, fnName, n, fieldSpan, localSpan); ex != nil {
				dst.Fields[5] = append(dst.Fields[5], compwire.M(ex))
			}
		case *ir.IfInstr:
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildIf(graphName, fnName, n, fieldSpan, localSpan)))
		case *ir.WhileInstr:
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildWhile(graphName, fnName, n, fieldSpan, localSpan)))
		case *ir.BreakInstr:
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildSimpleStmt(n.Span, "Invoke ProcessCtlBreak", OpProcessCtlBreak)))
		case *ir.ContinueInstr:
			dst.Fields[5] = append(dst.Fields[5], compwire.M(e.buildSimpleStmt(n.Span, "Invoke ProcessCtlContinue", OpProcessCtlContinue)))
		case *ir.FieldAssignInstr:
			if fa := e.buildFieldAssign(graphName, fnName, n, fieldSpan, localSpan); fa != nil {
				dst.Fields[5] = append(dst.Fields[5], compwire.M(fa))
			}
		}
	}
}

func (e *Emitter) buildCodeBlock(graphName, fnName string, body []ir.Instr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string, span string) *compwire.Msg {
	b := compwire.NewMsg("FuncCaller")
	if span != "" { b.SetStr(1, span) }
	b.SetStr(2, "CodeBlock")
	b.SetVar(3, OpCodeBlock)
	marker := compwire.NewMsg("VarValue")
	marker.SetVar(1, 1)
	b.Fields[4] = append(b.Fields[4], compwire.M(marker))
	e.emitBodyInstrs(b, graphName, fnName, body, fieldSpan, localSpan)
	return b
}

func (e *Emitter) buildIf(graphName, fnName string, n *ir.IfInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	if n.Span != "" { m.SetStr(1, n.Span) }
	m.SetStr(2, "Invoke ProcessCtlIf")
	m.SetVar(3, OpProcessCtlIf)
	cond := e.buildOperand(n.Cond, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(cond))
	if len(n.Else) > 0 {
		// Stock: extra f4{f4:1} param when else branch exists (v1 graphfile.go comment + live oracle).
		marker := compwire.NewMsg("VarValue")
		marker.SetVar(4, 1)
		m.Fields[4] = append(m.Fields[4], compwire.M(marker))
	}
	blockSpan := exprLeftSpan(n.Cond, localSpan)
	if blockSpan == "" { blockSpan = n.Span }
	thenB := e.buildCodeBlock(graphName, fnName, n.Then, fieldSpan, localSpan, blockSpan)
	m.Fields[5] = append(m.Fields[5], compwire.M(thenB))
	if len(n.Else) > 0 {
		elseSpan := n.ElseSpan
		if elseSpan == "" { elseSpan = exprLeftSpan(n.Cond, localSpan) }
		if elseSpan == "" { elseSpan = n.Span }
		elseB := e.buildCodeBlock(graphName, fnName, n.Else, fieldSpan, localSpan, elseSpan)
		m.Fields[5] = append(m.Fields[5], compwire.M(elseB))
	}
	m.SetVar(9, RetSub)
	return m
}

func (e *Emitter) buildWhile(graphName, fnName string, n *ir.WhileInstr, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	if n.Span != "" { m.SetStr(1, n.Span) }
	m.SetStr(2, "Invoke ProcessCtlWhile")
	m.SetVar(3, OpProcessCtlWhile)
	cond := e.buildOperand(n.Cond, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(cond))
	// Stock: while body statements are direct f5 children (no CodeBlock wrapper). Proven by live oracle.
	e.emitBodyInstrs(m, graphName, fnName, n.Body, fieldSpan, localSpan)
	m.SetVar(9, RetSub)
	return m
}
func (e *Emitter) buildUnary(graphName, fnName string, u *ir.UnaryValue, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(1, fmt.Sprintf("./Assets/%s.fcg:func:%s:unary", graphName, fnName))
	switch u.Op {
	case ir.OpNot:
		m.SetStr(2, "Invoke Not")
		m.SetVar(3, OpNot)
		m.SetVar(9, 2) // bool result (stock-proven)
	default:
		// Unary minus etc: fallback to arithmetic-like shape not yet confirmed.
		m.SetStr(2, "Invoke Arithmetic")
		m.SetVar(3, OpArithmetic)
	}
	x := e.buildOperand(u.X, graphName, fnName, fieldSpan, localSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(x))
	return m
}

func (e *Emitter) buildCall(graphName, fnName string, c *ir.CallValue, fieldSpan map[ir.SlotID]string, localSpan map[ir.SlotID]string, callSpan string) *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	span := callSpan
	if span == "" { span = fmt.Sprintf("./Assets/%s.fcg:func:%s:call:%s", graphName, fnName, c.Target.Name) }
	m.SetStr(1, span)
	m.SetStr(2, "Invoke "+c.Target.Name)
	if c.Target.Kind == ir.CallTargetLocal {
		// Stock self/local call: OpInvokeFunc (1014), target func span + args + marker. Proven by live oracle.
		m.SetVar(3, OpInvokeFunc)
		fs := compwire.NewMsg("VarValue")
		fs.SetStr(7, c.Target.FuncSpan)
		m.Fields[4] = append(m.Fields[4], compwire.M(fs))
		if len(c.Args) > 0 {
			// Stock packs args into one f4 VarValue: {f1=1, f2=arg0, f2=arg1, ...} (f2 before f1).
			argBox := compwire.NewMsg("VarValue")
			for _, a := range c.Args {
				arg := e.buildOperand(a, graphName, fnName, fieldSpan, localSpan)
				argBox.Fields[2] = append(argBox.Fields[2], compwire.M(arg))
			}
			argBox.SetVar(1, 1)
			argBox.SetOrder(2, 1)
			m.Fields[4] = append(m.Fields[4], compwire.M(argBox))
		} else if c.ResultType != 0 || c.Target.ReturnType != 0 || c.Target.ReturnTypeName != "" {
			marker := compwire.NewMsg("VarValue")
			marker.SetVar(1, 1)
			m.Fields[4] = append(m.Fields[4], compwire.M(marker))
		}
		if c.ResultType != 0 || c.Target.ReturnType != 0 || c.Target.ReturnTypeName != "" {
			rt := resolveTypeID(c.Target.ReturnTypeName, c.Target.ReturnType)
			if c.ResultType != 0 {
				rt = resolveTypeID("", c.ResultType)
			}
			m.SetVar(9, rt)
		} else {
			m.SetVar(9, RetSub)
		}
		return m
	}
	m.SetVar(3, OpInvokeGraphFunc)
	// receiver: global entity (stock span = call-site span)
	recv := compwire.NewMsg("FuncCaller")
	recv.SetStr(1, span)
	recv.SetStr(2, "Invoke GetGlobalEntity")
	recv.SetVar(3, OpGetGlobalEntity)
	recv.SetVar(9, TypeEntity)
	m.Fields[4] = append(m.Fields[4], compwire.M(wrapArg(recv)))
	// graph id
	gid := compwire.NewMsg("VarValue")
	gid.SetStr(7, c.Target.GraphID)
	m.Fields[4] = append(m.Fields[4], compwire.M(gid))
	// target func span
	fs := compwire.NewMsg("VarValue")
	fs.SetStr(7, c.Target.FuncSpan)
	m.Fields[4] = append(m.Fields[4], compwire.M(fs))
	// args
	for _, a := range c.Args {
		arg := e.buildOperand(a, graphName, fnName, fieldSpan, localSpan)
		// Stock: complex (f3) call-arg values are wrapped as f2{f3{...}} with f1=1 marker.
		if _, ok := arg.First(3); ok {
			wrapped := compwire.NewMsg("VarValue")
			wrapped.SetMsg(2, arg)
			wrapped.SetVar(1, 1)
			wrapped.SetOrder(2, 1)
			arg = wrapped
		}
		m.Fields[4] = append(m.Fields[4], compwire.M(arg))
	}
	if c.ResultType != 0 || c.Target.ReturnType != 0 || c.Target.ReturnTypeName != "" {
		// Value-returning call: end marker param + return type.
		marker := compwire.NewMsg("VarValue")
		marker.SetVar(1, 1)
		m.Fields[4] = append(m.Fields[4], compwire.M(marker))
		rt := resolveTypeID(c.Target.ReturnTypeName, c.Target.ReturnType)
		if c.ResultType != 0 {
			rt = resolveTypeID("", c.ResultType)
		}
		m.SetVar(9, rt)
	} else {
		// Void statement call: stock shows f9(RetSub). (f1 varint flag exists in
		// stock but placement is nested; schema/position needs a raw-field fix.)
		m.SetVar(9, RetSub)
	}
	return m
}

func wrapArg(inner *compwire.Msg) *compwire.Msg {
	pm := compwire.NewMsg("VarValue")
	pm.SetMsg(3, inner)
	return pm
}

func unknownExpr() *compwire.Msg {
	m := compwire.NewMsg("FuncCaller")
	m.SetStr(2, "Unknown")
	return m
}

func zeroValueForType(name string, typeID ir.TypeID) ir.Value {
	switch name {
	case "bool":
		return ir.Value{Kind: ir.ValueBool, Bool: false}
	case "float":
		return ir.Value{Kind: ir.ValueFloat, Float: 0}
	case "string":
		return ir.Value{Kind: ir.ValueString, String: ""}
	case "int":
		return ir.Value{Kind: ir.ValueInt, Int: 0}
	}
	switch uint64(typeID) {
	case 2:
		return ir.Value{Kind: ir.ValueBool, Bool: false}
	case 4:
		return ir.Value{Kind: ir.ValueFloat, Float: 0}
	case 5:
		return ir.Value{Kind: ir.ValueString, String: ""}
	default:
		return ir.Value{Kind: ir.ValueInt, Int: 0}
	}
}

func buildVarValue(v ir.Value, typeID uint64) *compwire.Msg {
	m := compwire.NewMsg("VarValue")
	switch v.Kind {
	case ir.ValueInt:
		m.SetVar(5, uint64(v.Int))
	case ir.ValueFloat:
		m.SetF32(6, float32(v.Float)) // DEBT
	case ir.ValueBool:
		if v.Bool {
			m.SetVar(4, 1)
		} else {
			m.SetVar(4, 0)
		}
	case ir.ValueString:
		m.SetStr(7, v.String)
	default:
		_ = typeID
	}
	return m
}

func paramSpan(graphName, fnName, pName string) string {
	return fmt.Sprintf("./Assets/%s.fcg:func:%s:param:%s", graphName, fnName, pName)
}

func builtinTypeID(name string) (uint64, bool) {
	// Provenance: compiler/testdata/toolchain/BuiltinSymbol.json (object=0,bool=2,int=3,float=4,string=5).
	// NOTE: "object" kept as 1 in graph param/return type encoding (existing behavior; differs from symbol-table 0) — DEBT.
	switch name {
	case "int":
		return TypeInt, true
	case "bool":
		return 2, true
	case "float":
		return 4, true
	case "string":
		return 5, true
	case "object":
		return 1, true
	default:
		return 0, false
	}
}

func builtinTypeIDFromIR(id ir.TypeID) (uint64, bool) {
	// Reverse of builtinTypeID for the cases where only ir.TypeID is carried.
	// Grounded in BuiltinSymbol.json: bool=2,int=3,float=4,string=5.
	switch uint64(id) {
	case 0:
		return 0, false
	case 1:
		return 1, true // object (graph-encoding convention; see DEBT note above)
	case 2:
		return 2, true
	case TypeInt:
		return TypeInt, true
	case 4:
		return 4, true
	case 5:
		return 5, true
	default:
		return 0, false
	}
}

func resolveTypeID(name string, id ir.TypeID) uint64 {
	if v, ok := builtinTypeID(name); ok {
		return v
	}
	if v, ok := builtinTypeIDFromIR(id); ok {
		return v
	}
	return mapType(id)
}

func mapType(t ir.TypeID) uint64 {
	// DEBT-M4B-005: dynamic TypeIDs without name mapping.
	if t != 0 {
		return TypeInt
	}
	return 0
}

// stockGraphIDPrefix observed constant across stock fixtures (F-M4A-003/F-M4B-002).
// DEBT-M4B-003: semantic meaning not REA-confirmed; value is stock-observed.
var stockGraphIDPrefix = []byte{0xBB, 0xAD, 0x73, 0xE0, 0x5C, 0x3D}

func graphID(name string) string {
	// Stock graph ID observed as base64url(prefix + "./Assets/<Name>.fcg").
	path := []byte("./Assets/" + name + ".fcg")
	b := make([]byte, 0, len(stockGraphIDPrefix)+len(path))
	b = append(b, stockGraphIDPrefix...)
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

// StockGraphIDFromPath returns stock-observed ID for an explicit asset path.
func StockGraphIDFromPath(path string) string {
	b := make([]byte, 0, len(stockGraphIDPrefix)+len(path))
	b = append(b, stockGraphIDPrefix...)
	b = append(b, []byte(path)...)
	return base64URLEncode(b)
}
