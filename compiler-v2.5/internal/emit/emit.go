package emit

import (
	"fmt"
	"strconv"
	"strings"

	"craftland/compiler-v2.5/internal/contract"
	"craftland/compiler-v2.5/internal/dialect"
	"craftland/compiler-v2.5/internal/frontend/ast"
	"craftland/compiler-v2.5/internal/ir"
	"craftland/compiler-v2.5/internal/toolchain"
	"craftland/compiler-v2.5/internal/wire"
)

// Result is emit output.
type Result struct {
	Graphs      []*wire.Msg
	Diagnostics []contract.Diagnostic
}

type builder struct {
	diags []contract.Diagnostic
	gen   *toolchain.Generation
}

const (
	// Evidence: archived/compiler-v1/internal/bind/opcodes.go
	opSetLocalVarByIndex   = uint64(94)
	opGetLocalVarByIndex   = uint64(95)
	opBitwiseCommon        = uint64(117)
	opProcessCtlIf         = uint64(1001)
	opProcessCtlForIndex   = uint64(1002)
	opProcessCtlBreak      = uint64(1004)
	opProcessCtlContinue   = uint64(1005)
	opProcessCtlReturn     = uint64(1006)
	opProcessCtlWhile      = uint64(1007)
	opFuncDefCaller        = uint64(1011) // OpCodeBlock / func-def caller type
	opInvokeLocalFunc      = uint64(1014)
	opProcessCtlForRange   = uint64(1020)
	opCompare              = uint64(1060)
	opArithmetic           = uint64(1061)
	opNot                  = uint64(1065)
	opDefLocalVar          = uint64(2004)
	opSetSelfGraphProperty = uint64(2013)
	opGetSelfGraphProperty = uint64(2014)
	opThisEntity           = uint64(10000)
	opGlobalEntity         = uint64(10002)

	retVoid = uint64(18446744073709551615) // -1
	retSub  = uint64(18446744073709551614) // -2
)

func displayPath(file string) string {
	file = strings.ReplaceAll(file, "\\", "/")
	file = strings.TrimPrefix(file, "./")
	if strings.HasPrefix(file, "Assets/") {
		return "./" + file
	}
	return "./Assets/" + file
}

func posString(span contract.Span) string {
	if span.Path == "" || span.StartLine == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d:%d", displayPath(span.Path), span.StartLine, span.StartCol)
}

func graphRegistrationID(path string) string {
	// V1 fallback when no editor snapshot: own:// + displayPath(file).
	// TODO(P7): use editor BlobID (base64(prefix+displayPath)) when editor snapshot/prefix is wired.
	return "own://" + displayPath(path)
}

func graphDeclareValue(static bool) uint64 {
	// V1 evidence: bind/graph.go graphDeclareValue: base 12 + static(+1) + non-client(+8).
	v := uint64(12)
	if static {
		v++
	}
	v += 8 // platform not modeled in v2.5 IR yet; default/non-client
	return v
}

func (b *builder) typeIDOf(t ir.TypeRef) uint64 {
	name := t.Name
	if name == "" {
		switch t.Builtin {
		case dialect.BuiltinBool:
			name = "bool"
		case dialect.BuiltinInt:
			name = "int"
		case dialect.BuiltinInt64:
			name = "int64"
		case dialect.BuiltinFloat:
			name = "float"
		case dialect.BuiltinString:
			name = "string"
		case dialect.BuiltinObject:
			name = "object"
		case dialect.BuiltinColor:
			name = "Color"
		case dialect.BuiltinVector2:
			name = "Vector2"
		case dialect.BuiltinVector3:
			name = "Vector3"
		case dialect.BuiltinQuaternion:
			name = "Quaternion"
		case dialect.BuiltinLocString:
			name = "LocString"
		case dialect.BuiltinTypeType:
			name = "Type"
		}
	}
	if name == "" || b.gen == nil || b.gen.Mirror == nil {
		return 0
	}
	if id, ok := b.gen.Mirror.TypeID(name); ok {
		return uint64(id)
	}
	if id, ok := b.gen.Mirror.EnumID(name); ok && id != 0 {
		return uint64(id)
	}
	// TODO(P7): resolve editor/project/component/alias/tuple/generic storage type IDs.
	return 0
}

func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	// TODO(P7): full V1 storageTypeIDFor semantics (collections erased, aliases->object, funcpoint, etc.).
	return b.typeIDOf(t)
}

type localSlot struct {
	Name  string
	Pos   string
	Type  ir.TypeRef
	Index int
}

type scope struct {
	parent *scope
	slots  map[string]localSlot
}

func newScope(parent *scope) *scope { return &scope{parent: parent, slots: map[string]localSlot{}} }

func (s *scope) lookup(name string) (localSlot, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if sl, ok := cur.slots[name]; ok {
			return sl, true
		}
	}
	return localSlot{}, false
}

type fnCtx struct {
	b        *builder
	graph    *ir.Graph
	params   []localSlot
	paramBy  map[string]localSlot
	scope    *scope
	nextSlot int
	fields   map[string]string // name -> pos
}

func (f *fnCtx) declare(name, pos string, t ir.TypeRef) localSlot {
	sl := localSlot{Name: name, Pos: pos, Type: t, Index: f.nextSlot}
	f.scope.slots[name] = sl
	f.nextSlot++
	return sl
}

func (f *fnCtx) lookup(name string) (localSlot, bool) {
	if sl, ok := f.scope.lookup(name); ok {
		return sl, true
	}
	if sl, ok := f.paramBy[name]; ok {
		return sl, true
	}
	return localSlot{}, false
}

// Emit emits lowered IR modules into wire graph messages (P7 in progress).
func Emit(prog ir.Program, gen *toolchain.Generation) Result {
	b := &builder{gen: gen}
	out := Result{}
	for _, m := range prog.Modules {
		if m.Kind != ir.ModuleGraph || m.Graph == nil {
			continue
		}
		out.Graphs = append(out.Graphs, b.emitGraph(m))
	}
	out.Diagnostics = b.diags
	return out
}

func (b *builder) emitGraph(m ir.Module) *wire.Msg {
	g := m.Graph
	msg := wire.NewMsg(map[int][]any{
		wire.GraphFieldID:   wire.S1(graphRegistrationID(m.Path)),
		wire.GraphFieldName: wire.S1(g.Name),
		6:                   wire.V64(graphDeclareValue(g.Static)),
	})
	fieldPos := map[string]string{}
	if len(g.Vars) > 0 {
		vars := make([]*wire.Msg, 0, len(g.Vars))
		for _, v := range g.Vars {
			vm, pos := b.emitVarDef(m.Path, v)
			if pos != "" {
				fieldPos[v.Name] = pos
			}
			vars = append(vars, vm)
		}
		msg.V[wire.GraphFieldVariables] = wire.MsgsToAny(vars)
	}
	if len(g.Funcs) > 0 {
		fns := make([]*wire.Msg, 0, len(g.Funcs))
		for _, fn := range g.Funcs {
			fns = append(fns, b.emitFunc(m.Path, g, fieldPos, fn))
		}
		msg.V[wire.GraphFieldFunctions] = wire.MsgsToAny(fns)
	}
	if len(g.Events) > 0 {
		rules := make([]*wire.Msg, 0, len(g.Events))
		for _, ev := range g.Events {
			rules = append(rules, b.emitEventRule(m.Path, g, fieldPos, ev))
		}
		if len(rules) > 0 {
			msg.V[wire.GraphFieldRules] = wire.MsgsToAny(rules)
		}
	}
	return msg
}

func (b *builder) emitVarDef(path string, v ir.VarDecl) (*wire.Msg, string) {
	pos := fmt.Sprintf("%s:0:0", displayPath(path)) // TODO(P7): real field span/pos
	m := wire.NewMsg(map[int][]any{
		wire.VarDefFieldID:   wire.S1(pos),
		wire.VarDefFieldName: wire.S1(v.Name),
	})
	if id := b.storageTypeID(v.Type); id != 0 {
		m.V[wire.VarDefFieldTypeID] = wire.V64(id)
	}
	if v.Init != nil {
		m.V[wire.VarDefFieldValue] = wire.Sub(b.emitValueExpr(&fnCtx{b: b, fields: map[string]string{}}, *v.Init))
	}
	return m, pos
}

func (b *builder) emitFunc(path string, g *ir.Graph, fields map[string]string, fn ir.Func) *wire.Msg {
	fc := &fnCtx{b: b, graph: g, params: nil, paramBy: map[string]localSlot{}, scope: newScope(nil), fields: fields}
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1(fn.Name),
		wire.FuncCallerFieldType: wire.V64(opFuncDefCaller),
	})
	if p := posString(fn.Span); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	keys := make([]*wire.Msg, 0, len(fn.Params))
	defs := make([]*wire.Msg, 0, len(fn.Params))
	anyOut := false
	for i, p := range fn.Params {
		// TODO(P7): use real param span from IR/AST.
		pPos := fmt.Sprintf("%s:%d:%d", displayPath(path), fn.Span.StartLine, fn.Span.StartCol+i+1)
		keys = append(keys, wire.VarValueString(pPos))
		sl := localSlot{Name: p.Name, Pos: pPos, Type: p.Type, Index: i}
		fc.params = append(fc.params, sl)
		fc.paramBy[p.Name] = sl
		fc.nextSlot = i + 1
		def := wire.NewMsg(map[int][]any{})
		tid := b.storageTypeID(p.Type)
		if tid != 0 {
			def.V[wire.FuncDefParamFieldType] = wire.V64(tid)
			def.V[wire.FuncDefParamFieldOutType] = wire.V64(tid)
		}
		if p.Out {
			anyOut = true
			def.V[wire.FuncDefParamFieldIsUpvalue] = wire.V64(1)
			if strID, ok := b.mirrorTypeID("string"); ok {
				def.V[wire.FuncDefParamFieldType] = wire.V64(strID)
			}
		}
		defs = append(defs, def)
	}
	m.V[wire.FuncCallerFieldParams] = wire.Sub(wire.ListVal(keys))
	if len(defs) > 0 {
		m.V[wire.FuncCallerFieldDefParamInfos] = wire.MsgsToAny(defs)
	}
	if anyOut {
		m.V[wire.FuncCallerFieldUseUpvalue] = wire.V64(1)
	}
	body := b.emitStmts(fc, fn.Body)
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	retID := retVoid
	if fn.Result != nil {
		if id := b.storageTypeID(*fn.Result); id != 0 {
			retID = id
		} else {
			retID = 0 // TODO(P7): unresolved result type
		}
	}
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(retID)
	return m
}

func (b *builder) mirrorTypeID(name string) (uint64, bool) {
	if b.gen == nil || b.gen.Mirror == nil {
		return 0, false
	}
	id, ok := b.gen.Mirror.TypeID(name)
	if !ok || id == 0 {
		return 0, false
	}
	return uint64(id), true
}

func (b *builder) emitEventRule(path string, g *ir.Graph, fields map[string]string, ev ir.EventListener) *wire.Msg {
	// TODO(P7): real event type ID resolution + listener param/position binding.
	fn := b.emitFunc(path, g, fields, ir.Func{
		Name:   eventName(ev.Segments),
		Params: ev.Params,
		Body:   ev.Body,
	})
	_ = fn
	// Without resolved event ID, emit no fake rule.
	b.diag(contract.RuleEmitUnsupported, contract.Span{Path: path}, "unsupported emit event rule %s (missing event ID mapping)", eventName(ev.Segments))
	return nil
}

func eventName(segs []string) string {
	if len(segs) == 0 {
		return "event"
	}
	return segs[len(segs)-1]
}

func (b *builder) emitStmts(fc *fnCtx, stmts []ir.Stmt) []*wire.Msg {
	out := make([]*wire.Msg, 0, len(stmts))
	for _, s := range stmts {
		if m := b.emitStmt(fc, s); m != nil {
			out = append(out, m)
		}
	}
	return out
}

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

func statementCaller(pos contract.Span, name string, op uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := stmtCaller(pos, name, op, params, subs)
	m.V[wire.FuncCallerFieldReturnType] = wire.V64(retSub)
	return m
}

func (b *builder) emitStmt(fc *fnCtx, s ir.Stmt) *wire.Msg {
	switch s.Kind {
	case ir.StmtReturn:
		var params []*wire.Msg
		if s.Return != nil && s.Return.Value != nil {
			params = []*wire.Msg{b.emitValueExpr(fc, *s.Return.Value)}
		}
		return stmtCaller(s.Span, "Invoke ProcessCtlReturn", opProcessCtlReturn, params, nil)

	case ir.StmtVar:
		if s.Var == nil {
			return nil
		}
		pos := posString(s.Span)
		slot := fc.declare(s.Var.Name, pos, s.Var.Type)
		init := b.zeroValue(slot.Type)
		if s.Var.Init != nil {
			init = b.emitValueExpr(fc, *s.Var.Init)
		}
		typeInfo := wire.NewMsg(map[int][]any{wire.VarValueFieldIsInt64: wire.V64(1)})
		if tid := b.storageTypeID(slot.Type); tid != 0 {
			typeInfo.V[wire.VarValueFieldInt64Value] = wire.V64(tid)
		}
		params := []*wire.Msg{wire.VarValueString(pos), init, typeInfo}
		return statementCaller(s.Span, "Invoke DefLocalVar", opDefLocalVar, params, nil)

	case ir.StmtAssign:
		if s.Assign == nil {
			return nil
		}
		return b.emitAssign(fc, s.Span, s.Assign.Target, s.Assign.Value)

	case ir.StmtCompoundAssign:
		if s.Compound == nil {
			return nil
		}
		// TODO(P7): lower compound via operator/value write semantics (V1 lowerValueWrite mode + arithmetic).
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt compound_assign (needs op lowering)")
		return nil

	case ir.StmtIncDec:
		// TODO(P7): ++/-- => assignment with mode +/- 1 by type.
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt incdec")
		return nil

	case ir.StmtIf:
		if s.If == nil {
			return nil
		}
		params := []*wire.Msg{b.emitValueExpr(fc, s.If.Cond)}
		subs := []*wire.Msg{b.emitCodeBlock(fc, s.If.Then)}
		if len(s.If.Else) > 0 {
			params = append(params, wire.VarValueBool(true)) // V2/V1 else-arm condition placeholder
			subs = append(subs, b.emitCodeBlock(fc, s.If.Else))
		}
		return statementCaller(s.Span, "Invoke ProcessCtlIf", opProcessCtlIf, params, subs)

	case ir.StmtWhile:
		if s.While == nil {
			return nil
		}
		params := []*wire.Msg{b.emitValueExpr(fc, s.While.Cond)}
		subs := b.emitStmts(fc, s.While.Body)
		return statementCaller(s.Span, "Invoke ProcessCtlWhile", opProcessCtlWhile, params, subs)

	case ir.StmtFor:
		if s.For == nil {
			return nil
		}
		return b.emitFor(fc, s)

	case ir.StmtBreak:
		return stmtCaller(s.Span, "Invoke ProcessCtlBreak", opProcessCtlBreak, nil, nil)

	case ir.StmtContinue:
		return stmtCaller(s.Span, "Invoke ProcessCtlContinue", opProcessCtlContinue, nil, nil)

	case ir.StmtBlock:
		// TODO(P7): decide stock block representation (CodeBlock caller vs flattened).
		fc2 := &fnCtx{b: b, graph: fc.graph, params: fc.params, scope: newScope(fc.scope), nextSlot: fc.nextSlot, fields: fc.fields}
		msgs := b.emitStmts(fc2, s.Block)
		if len(msgs) == 0 {
			return nil
		}
		// flatten for now
		// caller expects one stmt; wrap in CodeBlock
		return b.codeBlockFromMsgs(s.Span, msgs)

	case ir.StmtExpr:
		if s.Expr == nil {
			return nil
		}
		if s.Expr.Kind == ir.ExprCall && s.Expr.Call != nil {
			return b.emitCallStmt(fc, s.Span, s.Expr.Call)
		}
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit expr-stmt %s", exprKindName(s.Expr.Kind))
		return nil

	case ir.StmtCall:
		if s.Call == nil {
			return nil
		}
		return b.emitCallStmt(fc, s.Span, s.Call)

	case ir.StmtSwitch, ir.StmtFuncPointAssign:
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt %s", stmtKindName(s.Kind))
		return nil
	default:
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit stmt %s", stmtKindName(s.Kind))
		return nil
	}
}

func (b *builder) emitAssign(fc *fnCtx, span contract.Span, target ir.Expr, value ir.Expr) *wire.Msg {
	rhs := b.emitValueExpr(fc, value)
	switch target.Kind {
	case ir.ExprIdent:
		if target.Ident == nil {
			return nil
		}
		name := target.Ident.Name
		if sl, ok := fc.lookup(name); ok {
			params := []*wire.Msg{wire.VarValueInt(localSlotIndex(fc, sl)), rhs, wire.VarValueInt(0), wire.VarValueString(sl.Pos)}
			_ = params
			// V1 evidence: local slot set uses slot index + rhs + mode + decl pos.
			return statementCaller(span, "Invoke SetLocalVarByIndex", opSetLocalVarByIndex, []*wire.Msg{wire.VarValueInt(localSlotIndex(fc, sl)), rhs, wire.VarValueInt(0), wire.VarValueString(sl.Pos)}, nil)
		}
		if fpos, ok := fc.fields[name]; ok {
			return statementCaller(span, "Invoke SetSelfGraphProperty", opSetSelfGraphProperty, []*wire.Msg{wire.VarValueString(fpos), rhs, wire.VarValueInt(0)}, nil)
		}
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target ident %s (unresolved slot/field)", name)
		return nil
	default:
		b.diag(contract.RuleEmitUnsupported, span, "unsupported assign target %s", exprKindName(target.Kind))
		return nil
	}
}

func localSlotIndex(_ *fnCtx, sl localSlot) int64 {
	return int64(sl.Index)
}

func (b *builder) emitFor(fc *fnCtx, s ir.Stmt) *wire.Msg {
	fr := s.For
	if fr.Range != nil {
		// TODO(P7): range key/value slot spans + ProcessCtlForLoopRange full layout.
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit for-range (needs slot spans)")
		return nil
	}
	if fr.Clause == nil {
		b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit for (missing clause)")
		return nil
	}
	// TODO(P7): numeric for needs iterator decl span/slot and exact param ordering.
	b.diag(contract.RuleEmitUnsupported, s.Span, "unsupported emit numeric-for (needs iterator slot layout)")
	return nil
}

func (b *builder) emitCodeBlock(fc *fnCtx, stmts []ir.Stmt) *wire.Msg {
	body := b.emitStmts(fc, stmts)
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1("CodeBlock"),
		wire.FuncCallerFieldType: wire.V64(opFuncDefCaller),
		wire.FuncCallerFieldParams: wire.Sub(wire.ListVal(nil)),
	})
	if len(body) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(body)
	}
	return m
}

func (b *builder) codeBlockFromMsgs(span contract.Span, msgs []*wire.Msg) *wire.Msg {
	m := wire.NewMsg(map[int][]any{
		wire.FuncCallerFieldName: wire.S1("CodeBlock"),
		wire.FuncCallerFieldType: wire.V64(opFuncDefCaller),
		wire.FuncCallerFieldParams: wire.Sub(wire.ListVal(nil)),
	})
	if p := posString(span); p != "" {
		m.V[wire.FuncCallerFieldID] = wire.S1(p)
	}
	if len(msgs) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = wire.MsgsToAny(msgs)
	}
	return m
}

func (b *builder) emitCallStmt(fc *fnCtx, span contract.Span, c *ir.CallExpr) *wire.Msg {
	// TODO(P7): resolve call target (local/graph/builtin/indirect/start/wait), API IDs, receiver/args roles.
	name := "call"
	if c.Callee.Kind == ir.ExprIdent && c.Callee.Ident != nil {
		name = c.Callee.Ident.Name
	} else if c.Callee.Kind == ir.ExprMember && c.Callee.Member != nil {
		name = c.Callee.Member.Name
	}
	// Best-effort local call only.
	if c.Callee.Kind == ir.ExprIdent && c.Callee.Ident != nil {
		if _, ok := fc.lookup(c.Callee.Ident.Name); !ok {
			// could be local func name; without func table we can't map pos/id. mark unsupported.
		}
	}
	b.diag(contract.RuleEmitUnsupported, span, "unsupported emit call %s (needs target/ID/role resolution)", name)
	return nil
}

func (b *builder) emitValueExpr(fc *fnCtx, e ir.Expr) *wire.Msg {
	switch e.Kind {
	case ir.ExprLiteral:
		return b.emitLiteral(e)
	case ir.ExprIdent:
		if e.Ident == nil {
			return wire.VarValueString("")
		}
		name := e.Ident.Name
		if sl, ok := fc.lookup(name); ok {
			params := []*wire.Msg{wire.VarValueInt(localSlotIndex(fc, sl)), wire.VarValueString(sl.Pos)}
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GetLocalVarByIndex", opGetLocalVarByIndex, params, nil))
		}
		if fpos, ok := fc.fields[name]; ok {
			params := []*wire.Msg{wire.VarValueString(fpos)}
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GetSelfGraphProperty", opGetSelfGraphProperty, params, nil))
		}
		// may be enum/name literal; TODO(P7)
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported ident value %s (unresolved)", name)
		return wire.VarValueString(name)
	case ir.ExprParen:
		if e.Inner != nil {
			return b.emitValueExpr(fc, *e.Inner)
		}
		return wire.VarValueInt(0)
	case ir.ExprEntityRef:
		if e.Entity != nil && e.Entity.Global {
			return wire.FuncVal(stmtCaller(e.Span, "Invoke GlobalEntity", opGlobalEntity, nil, nil))
		}
		return wire.FuncVal(stmtCaller(e.Span, "Invoke ThisEntity", opThisEntity, nil, nil))
	case ir.ExprUnary:
		if e.Unary == nil { return wire.NewMsg(map[int][]any{}) }
		return b.emitUnary(fc, e.Span, e.Unary.Op, e.Unary.Expr)
	case ir.ExprBinary:
		if e.Binary == nil { return wire.NewMsg(map[int][]any{}) }
		return b.emitBinary(fc, e.Span, e.Binary.Op, e.Binary.Left, e.Binary.Right)
	default:
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported emit expr %s", exprKindName(e.Kind))
		return wire.NewMsg(map[int][]any{})
	}
}

func (b *builder) emitUnary(fc *fnCtx, span contract.Span, op ast.UnaryOp, expr ir.Expr) *wire.Msg {
	v := b.emitValueExpr(fc, expr)
	switch op {
	case ast.OpNot:
		m := stmtCaller(span, "Invoke Not", opNot, []*wire.Msg{v}, nil)
		if id, ok := b.mirrorTypeID("bool"); ok { m.V[wire.FuncCallerFieldReturnType] = wire.V64(id) }
		return wire.FuncVal(m)
	case ast.OpNeg:
		// V1 lowers unary minus as Arithmetic multiply by -1 (or numeric-specific). TODO(P7): full parity.
		m := stmtCaller(span, "Invoke Arithmetic", opArithmetic, []*wire.Msg{wire.VarValueInt(-1), wire.VarValueInt(3), v}, nil)
		if id, ok := b.mirrorTypeID("int"); ok { m.V[wire.FuncCallerFieldReturnType] = wire.V64(id) }
		return wire.FuncVal(m)
	default:
		b.diag(contract.RuleEmitUnsupported, span, "unsupported unary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
}

func (b *builder) emitBinary(fc *fnCtx, span contract.Span, op ast.BinaryOp, left, right ir.Expr) *wire.Msg {
	l := b.emitValueExpr(fc, left)
	r := b.emitValueExpr(fc, right)
	name, opcode, selector, retName, bitwise := binaryOpInfo(op)
	if opcode == 0 {
		b.diag(contract.RuleEmitUnsupported, span, "unsupported binary op %d", op)
		return wire.NewMsg(map[int][]any{})
	}
	var params []*wire.Msg
	if bitwise {
		params = []*wire.Msg{l, r, wire.VarValueInt(selector)}
	} else {
		params = []*wire.Msg{l, wire.VarValueInt(selector), r}
	}
	m := stmtCaller(span, name, opcode, params, nil)
	if retName != "" {
		if id, ok := b.mirrorTypeID(retName); ok { m.V[wire.FuncCallerFieldReturnType] = wire.V64(id) }
	}
	return wire.FuncVal(m)
}

func binaryOpInfo(op ast.BinaryOp) (name string, opcode uint64, selector int64, ret string, bitwise bool) {
	switch op {
	case ast.OpLt:
		return "Invoke Compare", opCompare, 1, "bool", false
	case ast.OpLte:
		return "Invoke Compare", opCompare, 2, "bool", false
	case ast.OpGte:
		return "Invoke Compare", opCompare, 3, "bool", false
	case ast.OpGt:
		return "Invoke Compare", opCompare, 4, "bool", false
	case ast.OpEq:
		return "Invoke Compare", opCompare, 5, "bool", false
	case ast.OpNeq:
		return "Invoke Compare", opCompare, 6, "bool", false
	case ast.OpAnd:
		return "Invoke Compare", opCompare, 7, "bool", false
	case ast.OpOr:
		return "Invoke Compare", opCompare, 8, "bool", false
	case ast.OpAdd:
		return "Invoke Arithmetic", opArithmetic, 1, "int", false // TODO(P7): numeric type inference
	case ast.OpSub:
		return "Invoke Arithmetic", opArithmetic, 2, "int", false
	case ast.OpMul:
		return "Invoke Arithmetic", opArithmetic, 3, "int", false
	case ast.OpDiv:
		return "Invoke Arithmetic", opArithmetic, 4, "int", false
	case ast.OpMod:
		return "Invoke Arithmetic", opArithmetic, 5, "int", false
	case ast.OpBitAnd:
		return "Invoke BitwiseCommon", opBitwiseCommon, 6, "int", true
	case ast.OpBitOr:
		return "Invoke BitwiseCommon", opBitwiseCommon, 7, "int", true
	case ast.OpBitXor:
		return "Invoke BitwiseCommon", opBitwiseCommon, 8, "int", true
	case ast.OpShl:
		return "Invoke BitwiseCommon", opBitwiseCommon, 9, "int", true
	case ast.OpShr:
		return "Invoke BitwiseCommon", opBitwiseCommon, 10, "int", true
	default:
		return "", 0, 0, "", false
	}
}

func (b *builder) zeroValue(t ir.TypeRef) *wire.Msg {
	switch t.Builtin {
	case dialect.BuiltinBool:
		return wire.VarValueBool(false)
	case dialect.BuiltinInt, dialect.BuiltinInt64, dialect.BuiltinColor, dialect.BuiltinTypeType:
		return wire.VarValueInt(0)
	case dialect.BuiltinFloat:
		return wire.VarValueFloat(0)
	case dialect.BuiltinString, dialect.BuiltinLocString:
		return wire.VarValueString("")
	}
	// TODO(P7): proper defaults by carrier/type.
	return wire.NewMsg(map[int][]any{})
}

func (b *builder) emitLiteral(e ir.Expr) *wire.Msg {
	if e.Literal == nil {
		return wire.VarValueInt(0)
	}
	lit := e.Literal
	switch lit.Kind {
	case ir.LitInt:
		return wire.VarValueInt(parseInt64(lit.Text, lit.Neg))
	case ir.LitFloat:
		return wire.VarValueFloat(parseFloat(lit.Text, lit.Neg))
	case ir.LitString:
		return wire.VarValueString(unquote(lit.Text))
	case ir.LitBool:
		return wire.VarValueBool(lit.Text == "true")
	case ir.LitNil:
		return wire.NewMsg(map[int][]any{})
	case ir.LitColor:
		if v, ok := parseColorLiteral(lit.Text); ok {
			return wire.VarValueInt(v)
		}
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported color literal %q", lit.Text)
		return wire.VarValueInt(0)
	default:
		b.diag(contract.RuleEmitUnsupported, e.Span, "unsupported literal kind %d", lit.Kind)
		return wire.VarValueInt(0)
	}
}

func parseInt64(s string, neg bool) int64 {
	var v int64
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			break
		}
		v = v*10 + int64(c-'0')
	}
	if neg {
		return -v
	}
	return v
}

func parseFloat(s string, neg bool) float64 {
	var ip, fp int64
	var fracDiv float64 = 1
	seenDot := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '.' {
			seenDot = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		d := int64(c - '0')
		if !seenDot {
			ip = ip*10 + d
		} else {
			fp = fp*10 + d
			fracDiv *= 10
		}
	}
	v := float64(ip)
	if fracDiv > 1 {
		v += float64(fp) / fracDiv
	}
	if neg {
		v = -v
	}
	return v
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

func parseColorLiteral(text string) (int64, bool) {
	hex, ok := strings.CutPrefix(text, "#")
	if !ok {
		return 0, false
	}
	switch len(hex) {
	case 3:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]}) + "ff"
	case 4:
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2], hex[3], hex[3]})
	case 6:
		hex += "ff"
	case 8:
	default:
		return 0, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, false
	}
	return int64(int32(v)), true
}

func (b *builder) diag(rule contract.RuleID, span contract.Span, format string, args ...any) {
	b.diags = append(b.diags, contract.Diagnostic{Rule: rule, Severity: contract.SeverityError, Phase: contract.PhaseEmit, Span: span, Message: fmt.Sprintf(format, args...)})
}

func stmtKindName(k ir.StmtKind) string {
	switch k {
	case ir.StmtVar:
		return "var"
	case ir.StmtAssign:
		return "assign"
	case ir.StmtCompoundAssign:
		return "compound_assign"
	case ir.StmtIncDec:
		return "incdec"
	case ir.StmtFuncPointAssign:
		return "funcpoint_assign"
	case ir.StmtReturn:
		return "return"
	case ir.StmtIf:
		return "if"
	case ir.StmtFor:
		return "for"
	case ir.StmtWhile:
		return "while"
	case ir.StmtSwitch:
		return "switch"
	case ir.StmtBlock:
		return "block"
	case ir.StmtExpr:
		return "expr"
	case ir.StmtCall:
		return "call"
	case ir.StmtBreak:
		return "break"
	case ir.StmtContinue:
		return "continue"
	default:
		return fmt.Sprintf("stmt(%d)", k)
	}
}

func exprKindName(k ir.ExprKind) string {
	switch k {
	case ir.ExprLiteral:
		return "literal"
	case ir.ExprIdent:
		return "ident"
	case ir.ExprEntityRef:
		return "entity_ref"
	case ir.ExprMember:
		return "member"
	case ir.ExprIndex:
		return "index"
	case ir.ExprCall:
		return "call"
	case ir.ExprUnary:
		return "unary"
	case ir.ExprBinary:
		return "binary"
	case ir.ExprCast:
		return "cast"
	case ir.ExprTypeof:
		return "typeof"
	case ir.ExprList:
		return "list"
	case ir.ExprMap:
		return "map"
	case ir.ExprTuple:
		return "tuple"
	case ir.ExprVector:
		return "vector"
	case ir.ExprParen:
		return "paren"
	case ir.ExprOutVar:
		return "outvar"
	case ir.ExprGenericPostfix:
		return "generic_postfix"
	case ir.ExprIdentLiteral:
		return "ident_literal"
	case ir.ExprAnonFunc:
		return "anon_func"
	case ir.ExprLocString:
		return "locstring"
	default:
		return fmt.Sprintf("expr(%d)", k)
	}
}
