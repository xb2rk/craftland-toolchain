package lower

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/ir"
	"craftland/compiler-v2/sema"
)

// literalInt parses an FC integer literal via the carrier actor (fail-closed).
func literalInt(text string) (int64, bool) { return sema.ParseIntLiteral(text) }

func (l *lowerer) failLiteral(span string, text string) {
	_ = l.diags.AddRulePhase(contract.RuleUncompilableValue, contract.PhaseEmit, contract.Span{}, text)
	_ = span
}

// ImportedGraph describes one imported graph's call surface for cross-file
// call lowering (built by Session from the parsed project snapshot).
type ImportedGraph struct {
	GraphID     string            // stock-observed base64 graph ID
	NumericID   uint64            // key-addressed graph type ID
	FuncSpans   map[string]string // function name -> "./Assets/<file>:line:col0"
	ReturnTypes map[string]ir.TypeID
}

// CallIndex maps import alias -> imported graph call surface.
type CallIndex map[string]ImportedGraph

type lowerer struct {
	bf         *sema.BoundFile
	spanFn     func(contract.Span) string
	diags      *diag.Collector
	local      map[string]ir.SlotID
	localTypes map[string]string
	nextSlot   ir.SlotID
	fields     map[string]ir.SlotID
	funcs      map[string]ir.SlotID
	imports    CallIndex
	carriers   *sema.CarrierRegistry
	scopeStack []map[string]ir.SlotID
	scopeRec   []ir.Scope
	callMode   ir.CallMode
}

// pushScope opens a lexical block scope and begins recording its locals.
func (l *lowerer) pushScope() {
	l.scopeStack = append(l.scopeStack, map[string]ir.SlotID{})
	l.scopeRec = append(l.scopeRec, ir.Scope{})
}

// popScope closes the current block scope.
func (l *lowerer) popScope() {
	if len(l.scopeStack) > 0 {
		l.scopeStack = l.scopeStack[:len(l.scopeStack)-1]
	}
}

// declareLocal binds name in the innermost scope and records it.
func (l *lowerer) declareLocal(name string, slot ir.SlotID) {
	if len(l.scopeStack) == 0 {
		l.pushScope()
	}
	l.scopeStack[len(l.scopeStack)-1][name] = slot
	l.local[name] = slot
	last := len(l.scopeRec) - 1
	l.scopeRec[last].Locals = append(l.scopeRec[last].Locals, ir.ScopeLocal{Name: name, Slot: slot})
}

// lookupLocal resolves a local through the scope chain, innermost first.
func (l *lowerer) lookupLocal(name string) (ir.SlotID, bool) {
	for i := len(l.scopeStack) - 1; i >= 0; i-- {
		if slot, ok := l.scopeStack[i][name]; ok {
			return slot, true
		}
	}
	slot, ok := l.local[name]
	return slot, ok
}

// valueTypeName infers the carrier name of a lowered value for operator ABI.
func (l *lowerer) valueTypeName(v ir.Value) string {
	switch v.Kind {
	case ir.ValueInt:
		return "int"
	case ir.ValueFloat:
		return "float"
	case ir.ValueString:
		return "string"
	case ir.ValueBool:
		return "bool"
	case ir.ValueNameRef:
		if t, ok := l.localTypes[v.RefName]; ok {
			return t
		}
		if ti, ok := l.bf.Types[v.RefName]; ok {
			return ti.Name
		}
	case ir.ValueBinary:
		if v.Binary != nil && v.Binary.Opcode != "" {
			if v.Binary.Opcode == "Connect" {
				return "string"
			}
			if res, ok := l.carriers.OperatorABI(astBinaryOpOf(v.Binary.Op), l.valueTypeName(v.Binary.Left), l.valueTypeName(v.Binary.Right)); ok {
				return res.Carrier
			}
		}
	case ir.ValueVectorAxis:
		return "float"
	case ir.ValueVectorLit:
		if v.Vector != nil {
			return v.Vector.Kind
		}
	case ir.ValueEnum:
		if v.Enum != nil {
			return v.Enum.Enum
		}
	}
	return ""
}

// binaryValue builds a typed binary IR value with resolved wire ABI facts.
func (l *lowerer) binaryValue(op ast.BinaryOp, left, right ir.Value, span string) ir.Value {
	bv := &ir.BinaryValue{Op: lowerBinaryOp(op), Left: left, Right: right}
	if l.carriers != nil {
		if res, ok := l.carriers.OperatorABI(op, l.valueTypeName(left), l.valueTypeName(right)); ok {
			// IR is a leaf package (no dialect edge by DAG design): the
			// typed name crosses the boundary as a plain string.
			bv.Opcode = string(res.Opcode)
			bv.Selector = res.Selector
			if res.Carrier != "" {
				bv.Type = l.typeID(res.Carrier)
			}
		}
	}
	return ir.Value{Kind: ir.ValueBinary, Binary: bv, Span: span}
}

// SpanFunc builds the canonical stock span "./Assets/<name>:line:col0" from
// the original source bytes (G-086..G-088 span parity).
func SpanFunc(name string, src []byte) func(contract.Span) string {
	clean := filepath.Base(name)
	return func(sp contract.Span) string {
		off := int(sp.Start)
		if off > len(src) {
			off = len(src)
		}
		line, col := 1, 0
		for i := 0; i < off; i++ {
			if src[i] == '\n' {
				line++
				col = 0
			} else {
				col++
			}
		}
		return fmt.Sprintf("./Assets/%s:%d:%d", clean, line, col)
	}
}

// Lower converts one resolved file into a typed ir.Program.
func Lower(f *ast.File, bf *sema.BoundFile, sourceName string, src []byte) (*ir.Program, []contract.Diagnostic) {
	return LowerWithIndex(f, bf, sourceName, src, nil)
}

// LowerWithIndex additionally resolves cross-graph calls via the project's
// CallIndex (import alias -> graph ID / target func span / return type).
func LowerWithIndex(f *ast.File, bf *sema.BoundFile, sourceName string, src []byte, imports CallIndex) (*ir.Program, []contract.Diagnostic) {
	c := &diag.Collector{}
	prog := &ir.Program{}
	if f == nil || bf == nil {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseEmit, contract.Span{}, " lower: nil file or bound file")
		return prog, c.Sorted()
	}
	var carriers *sema.CarrierRegistry
	if bf.Witness.Registry != nil {
		carriers = sema.NewCarrierRegistry(nil, bf.Witness.Registry.Mirror)
	}
	l := &lowerer{
		bf: bf, spanFn: SpanFunc(sourceName, src), diags: c,
		local: map[string]ir.SlotID{}, localTypes: map[string]string{},
		fields: map[string]ir.SlotID{}, funcs: map[string]ir.SlotID{}, imports: imports,
		carriers: carriers,
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GraphDecl)
		if !ok {
			continue
		}
		prog.Graphs = append(prog.Graphs, l.lowerGraph(g, sourceName))
	}
	return prog, c.Sorted()
}

func (l *lowerer) typeID(name string) ir.TypeID {
	if ti, ok := l.bf.Types[name]; ok {
		return ir.TypeID(ti.ID)
	}
	return 0
}

func (l *lowerer) lowerGraph(g *ast.GraphDecl, sourceName string) ir.Graph {
	base := strings.TrimSuffix(filepath.Base(sourceName), filepath.Ext(sourceName))
	out := ir.Graph{
		ID: ir.GraphID(l.typeID(g.Name)), Name: g.Name, SourceName: filepath.Base(sourceName),
		Span: l.spanFn(g.Span),
	}
	_ = base
	// Field and function slots are assigned in declaration order (G-024, G-036).
	var fieldSlot, funcSlot ir.SlotID
	for _, m := range g.Decls {
		switch m.(type) {
		case *ast.FieldDecl:
			l.fields[m.(*ast.FieldDecl).Name] = fieldSlot
			fieldSlot++
		case *ast.FuncDecl:
			l.funcs[m.(*ast.FuncDecl).Name] = funcSlot
			funcSlot++
		case *ast.EventDecl:
			l.funcs[m.(*ast.EventDecl).Name] = funcSlot
			funcSlot++
		}
	}
	for _, m := range g.Decls {
		switch v := m.(type) {
		case *ast.FieldDecl:
			out.Fields = append(out.Fields, l.lowerField(v))
		case *ast.FuncDecl:
			out.Funcs = append(out.Funcs, l.lowerFunc(v))
		case *ast.EventDecl:
			out.Funcs = append(out.Funcs, l.lowerEvent(v))
		}
	}
	return out
}

func (l *lowerer) lowerField(f *ast.FieldDecl) ir.Field {
	out := ir.Field{
		Slot: l.fields[f.Name], Name: f.Name,
		Type: l.typeID(typeNameOf(f.Type)), TypeName: typeNameOf(f.Type),
		Span: l.spanFn(f.Span),
	}
	if f.Init != nil {
		v := l.lowerExpr(f.Init)
		out.Init = &v
	}
	return out
}

func typeNameOf(t ast.TypeRef) string {
	if t.Func != nil {
		return "func"
	}
	if t.Name != "" {
		return t.Name
	}
	return ""
}

func (l *lowerer) lowerFunc(fn *ast.FuncDecl) ir.Func {
	out := ir.Func{Slot: l.funcs[fn.Name], Name: fn.Name, Span: l.spanFn(fn.Span), NameSpan: l.spanFn(fn.NameSpan)}
	if fn.Result != nil {
		out.ReturnType = l.typeID(fn.Result.Name)
	}
	// 0-based local index space: parameters first, then locals (G-024..G-038).
	l.local = map[string]ir.SlotID{}
	l.localTypes = map[string]string{}
	l.scopeStack = nil
	l.scopeRec = nil
	l.nextSlot = 0
	l.pushScope()
	for _, p := range fn.Params {
		slot := l.nextSlot
		l.nextSlot++
		l.declareLocal(p.Name, slot)
		l.localTypes[p.Name] = typeNameOf(p.Type)
		out.Params = append(out.Params, ir.Param{
			Slot: slot, Name: p.Name, IsOut: p.IsOut,
			Type: l.typeID(typeNameOf(p.Type)), Span: l.spanFn(p.Span),
		})
	}
	if fn.Body != nil {
		out.Body = l.lowerStmts(fn.Body.Stmts)
	}
	out.Scopes = l.scopeRec
	l.scopeStack = nil
	l.scopeRec = nil
	return out
}

func (l *lowerer) lowerEvent(e *ast.EventDecl) ir.Func {
	fn := ast.FuncDecl{Name: e.Name, Params: e.Params, Body: e.Body, Span: e.Span}
	out := l.lowerFunc(&fn)
	out.IsEvent = true
	if e.QualifiedOwner != "" {
		out.Name = e.QualifiedOwner + "." + e.Name
	}
	return out
}

// storageTypeIDOf mirrors V1 storageTypeIDFor for the cases the
// candidate type table can decide: inferred nil locals keep the
// RetSub sentinel (-2), alias/define-typed locals store as object
// (0, so emit omits f17), function-point types store as FuncPoint,
// everything else stores under its declared type ID.
func (l *lowerer) storageTypeIDOf(typ *ast.TypeRef, init ast.Expr) uint64 {
	if typ == nil {
		if lit, ok := init.(*ast.LitExpr); ok && lit.Kind == ast.LitNil {
			return ^uint64(1) // RetSub sentinel (-2)
		}
		return 0
	}
	name := typeNameOf(*typ)
	if name == "nil" {
		return ^uint64(1)
	}
	if ti, ok := l.bf.Types[name]; ok && (ti.Kind == sema.DeclAlias || ti.Kind == sema.DeclDefine) {
		return 0
	}
	if typ.Func != nil {
		if ti, ok := l.bf.Types["FuncPoint"]; ok {
			return ti.ID
		}
		return 0
	}
	return uint64(l.typeID(name))
}

// decimalLiteralValue parses a decimal integer literal expression
// (optional sign, underscores allowed); non-decimal forms report
// ok=false so step synthesis stays conservative.
func decimalLiteralValue(e ast.Expr) (int64, bool) {
	lit, ok := e.(*ast.LitExpr)
	if !ok || lit.Kind != ast.LitInt {
		return 0, false
	}
	s := lit.Text
	body := s
	if strings.HasPrefix(body, "-") || strings.HasPrefix(body, "+") {
		body = body[1:]
	}
	if strings.HasPrefix(body, "0x") || strings.HasPrefix(body, "0X") ||
		strings.HasPrefix(body, "0b") || strings.HasPrefix(body, "0B") ||
		strings.HasPrefix(body, "0o") || strings.HasPrefix(body, "0O") {
		return 0, false
	}
	return sema.ParseIntLiteral(s)
}

func (l *lowerer) lowerStmts(stmts []ast.Stmt) []ir.Instr {
	var out []ir.Instr
	for _, s := range stmts {
		switch v := s.(type) {
		case *ast.VarStmt:
			slot := l.nextSlot
			l.nextSlot++
			l.declareLocal(v.Name, slot)
			if v.Type != nil {
				l.localTypes[v.Name] = typeNameOf(*v.Type)
			}
			li := &ir.LocalDeclInstr{
				InstrBase: ir.NewInstr(ir.InstrLocalDecl),
				Slot:      slot, Name: v.Name,
				Type: l.typeID(typeNameOf(derefType(v.Type))), TypeName: typeNameOf(derefType(v.Type)),
				StorageID: l.storageTypeIDOf(v.Type, v.Init),
				Span:      l.spanFn(firstSpan(v.NameSpan, v.Span)),
			}
			if v.Init != nil {
				val := l.lowerExpr(v.Init)
				li.Init = &val
				if v.Type == nil {
					l.localTypes[v.Name] = l.valueTypeName(val)
				}
			}
			out = append(out, li)
		case *ast.AssignStmt:
			if v.Op == ast.AssignInc || v.Op == ast.AssignDec {
				name := exprName(v.Target)
				slot, ok := l.lookupLocal(name)
				if !ok {
					slot = l.fields[name]
				}
				one := ir.Value{Kind: ir.ValueInt, Int: 1}
				op := ast.BinAdd
				if v.Op == ast.AssignDec {
					op = ast.BinSub
				}
				out = append(out, &ir.AssignInstr{
					InstrBase: ir.NewInstr(ir.InstrAssign), Target: slot,
					Value: l.binaryValue(op, ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: name}, one, l.spanFn(v.Span)),
					Span:  l.spanFn(v.Span),
				})
				continue
			}
			if mem, ok := v.Target.(*ast.MemberExpr); ok {
				out = append(out, &ir.FieldAssignInstr{
					InstrBase: ir.NewInstr(ir.InstrFieldAssign),
					Object:    l.lowerExpr(mem.Target), Field: mem.Name,
					Value: l.lowerExpr(v.Value), Op: assignBinaryOp(v.Op), Span: l.spanFn(v.Span),
				})
				continue
			}
			if idx, ok := v.Target.(*ast.IndexExpr); ok {
				out = append(out, &ir.IndexedAssignInstr{
					InstrBase: ir.NewInstr(ir.InstrIndexedAssign),
					Target:    l.collectionReadOf(idx),
					Value:     l.lowerExpr(v.Value), Op: assignBinaryOp(v.Op), Span: l.spanFn(v.Span),
				})
				continue
			}
			slot, ok := l.lookupLocal(exprName(v.Target))
			if !ok {
				slot = l.fields[exprName(v.Target)]
			}
			val := l.lowerExpr(v.Value)
			if v.Op != ast.AssignSet {
				if aop, ok2 := assignASTBinaryOp(v.Op); ok2 {
					val = l.binaryValue(aop, ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: exprName(v.Target)}, val, l.spanFn(v.Span))
				}
			}
			out = append(out, &ir.AssignInstr{
				InstrBase: ir.NewInstr(ir.InstrAssign), Target: slot, Value: val, Span: l.spanFn(v.Span),
			})
		case *ast.ReturnStmt:
			ri := &ir.ReturnInstr{InstrBase: ir.NewInstr(ir.InstrReturn), Span: l.spanFn(v.Span)}
			if v.Value != nil {
				val := l.lowerExpr(*v.Value)
				ri.Value = &val
				ri.Source = ir.ReturnValue
			}
			out = append(out, ri)
		case *ast.CallModeStmt:
			if v.Call != nil {
				prev := l.callMode
				switch v.Mode {
				case ast.CallStart:
					l.callMode = ir.CallStart
				case ast.CallWait:
					l.callMode = ir.CallWait
				default:
					l.callMode = ir.CallNormal
				}
				val := l.lowerExpr(v.Call)
				l.callMode = prev
				out = append(out, &ir.ExprInstr{InstrBase: ir.NewInstr(ir.InstrExpr), Value: val, Span: l.spanFn(v.Span)})
			}
		case *ast.ExprStmt:
			out = append(out, &ir.ExprInstr{InstrBase: ir.NewInstr(ir.InstrExpr), Value: l.lowerExpr(v.Expr), Span: l.spanFn(v.Span)})
		case *ast.IfStmt:
			ii := &ir.IfInstr{
				InstrBase: ir.NewInstr(ir.InstrIf), Cond: l.lowerExpr(v.Cond), Span: l.spanFn(v.Span),
			}
			if v.Then != nil {
				l.pushScope()
				ii.Then = l.lowerStmts(v.Then.Stmts)
				l.popScope()
			}
			if v.Else != nil {
				l.pushScope()
				ii.Else = l.lowerStmts(v.Else.Stmts)
				l.popScope()
			}
			out = append(out, ii)
		case *ast.WhileStmt:
			wi := &ir.WhileInstr{InstrBase: ir.NewInstr(ir.InstrWhile), Cond: l.lowerExpr(v.Cond), Span: l.spanFn(v.Span)}
			if v.Body != nil {
				l.pushScope()
				wi.Body = l.lowerStmts(v.Body.Stmts)
				l.popScope()
			}
			out = append(out, wi)
		case *ast.ForStmt:
			fi := &ir.ForInstr{InstrBase: ir.NewInstr(ir.InstrFor), Key: v.Key, Value: v.Value, Span: l.spanFn(v.Span)}
			if v.KeySpan.Start != 0 || v.KeySpan.End != 0 {
				fi.KeySpan = l.spanFn(v.KeySpan)
			}
			if v.ValueSpan.Start != 0 || v.ValueSpan.End != 0 {
				fi.ValueSpan = l.spanFn(v.ValueSpan)
			}
			for _, b := range v.Bounds {
				fi.Bounds = append(fi.Bounds, l.lowerExpr(b))
			}
			// Two-bound index form synthesizes the step operand
			// (+1, or -1 when start > end) from decimal literals,
			// mirroring V1 IndexControl binding.
			if v.Iter == nil && len(fi.Bounds) == 2 && len(v.Bounds) == 2 {
				if a, okA := decimalLiteralValue(v.Bounds[0]); okA {
					if b, okB := decimalLiteralValue(v.Bounds[1]); okB {
						step := int64(1)
						if a > b {
							step = -1
						}
						fi.Bounds = append(fi.Bounds, ir.Value{Kind: ir.ValueInt, Int: step})
					}
				}
			}
			l.pushScope()
			if v.Key != "" && v.Key != "_" {
				l.declareLocal(v.Key, l.nextSlot)
				l.nextSlot++
				l.localTypes[v.Key] = "int"
			}
			if v.Value != "" && v.Value != "_" {
				l.declareLocal(v.Value, l.nextSlot)
				l.nextSlot++
				l.localTypes[v.Value] = "object"
			}
			if v.Iter != nil {
				fi.Iter = l.lowerExpr(v.Iter)
				if v.Value != "" && v.Value != "_" {
					l.localTypes[v.Value] = l.valueTypeName(fi.Iter)
				}
			}
			if v.Body != nil {
				fi.Body = l.lowerStmts(v.Body.Stmts)
			}
			l.popScope()
			out = append(out, fi)
		case *ast.BreakStmt:
			out = append(out, &ir.BreakInstr{InstrBase: ir.NewInstr(ir.InstrBreak), Span: l.spanFn(v.Span)})
		case *ast.ContinueStmt:
			out = append(out, &ir.ContinueInstr{InstrBase: ir.NewInstr(ir.InstrContinue), Span: l.spanFn(v.Span)})
		}
	}
	return out
}

func firstSpan(a, b contract.Span) contract.Span {
	if a.Start != 0 || a.End != 0 {
		return a
	}
	return b
}

func derefType(t *ast.TypeRef) ast.TypeRef {
	if t == nil {
		return ast.TypeRef{}
	}
	return *t
}

func exprName(e ast.Expr) string {
	if id, ok := e.(*ast.IdentExpr); ok {
		return id.Name
	}
	return ""
}

// astBinaryOpOf maps an IR binary operator back to its AST operator.
func astBinaryOpOf(op ir.BinaryOp) ast.BinaryOp {
	switch op {
	case ir.BinAdd:
		return ast.BinAdd
	case ir.BinSub:
		return ast.BinSub
	case ir.BinMul:
		return ast.BinMul
	case ir.BinDiv:
		return ast.BinDiv
	case ir.BinMod:
		return ast.BinMod
	case ir.BinShl:
		return ast.BinShl
	case ir.BinShr:
		return ast.BinShr
	case ir.BinAnd:
		return ast.BinAnd
	case ir.BinXor:
		return ast.BinXor
	case ir.BinOr:
		return ast.BinOr
	case ir.BinEq:
		return ast.BinEq
	case ir.BinNeq:
		return ast.BinNeq
	case ir.BinLt:
		return ast.BinLt
	case ir.BinLe:
		return ast.BinLe
	case ir.BinGt:
		return ast.BinGt
	case ir.BinGe:
		return ast.BinGe
	case ir.BinLogAnd:
		return ast.BinLogAnd
	case ir.BinLogOr:
		return ast.BinLogOr
	}
	return 0
}

// assignASTBinaryOp maps a compound assignment to its binary operator.
func assignASTBinaryOp(op ast.AssignOp) (ast.BinaryOp, bool) {
	switch op {
	case ast.AssignAdd:
		return ast.BinAdd, true
	case ast.AssignSub:
		return ast.BinSub, true
	case ast.AssignMul:
		return ast.BinMul, true
	case ast.AssignDiv:
		return ast.BinDiv, true
	case ast.AssignMod:
		return ast.BinMod, true
	case ast.AssignAnd:
		return ast.BinAnd, true
	case ast.AssignXor:
		return ast.BinXor, true
	case ast.AssignOr:
		return ast.BinOr, true
	case ast.AssignRShift:
		return ast.BinShr, true
	case ast.AssignLShift:
		return ast.BinShl, true
	}
	return 0, false
}

// staticTypeName resolves the declared type name of an expression target
// without lowering it (identifiers, entity views, member chains).
func (l *lowerer) staticTypeName(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.IdentExpr:
		if lt, ok := l.localTypes[t.Name]; ok && lt != "" {
			return lt
		}
		if ti, ok := l.bf.Types[t.Name]; ok {
			return ti.Name
		}
		return t.Name
	case *ast.GenericExpr:
		return "entity"
	case *ast.MemberExpr:
		return l.staticTypeName(t.Target)
	}
	return ""
}

func (l *lowerer) collectionReadOf(idx *ast.IndexExpr) ir.CollectionReadValue {
	isMap := false
	if ti, ok := l.bf.Types[l.staticTypeName(idx.Target)]; ok && ti.Ref != nil && ti.Ref.Family == "Map" {
		isMap = true
	}
	if strings.HasPrefix(l.staticTypeName(idx.Target), "Map<") {
		isMap = true
	}
	return ir.CollectionReadValue{Target: l.lowerExpr(idx.Target), Index: l.lowerExpr(idx.Index), IsMap: isMap}
}

func (l *lowerer) registry() *sema.Registry {
	if l.bf == nil || l.bf.Witness.Registry == nil {
		return nil
	}
	return l.bf.Witness.Registry
}

// enumScalarOf converts a witnessed enum element into its IR scalar,
// decoding literal carriers (float/bool/Color) so emit never re-parses
// source text.
func enumScalarOf(ev sema.ElementValue) ir.ElementScalar {
	sc := ir.ElementScalar{
		Int: ev.Int, Str: ev.Str, Literal: ev.Literal, Carrier: ev.Carrier,
		IsString: ev.Kind == sema.ElementString,
	}
	switch ev.Carrier {
	case "float":
		if f, ok := sema.ParseFloatLiteral(ev.Literal); ok {
			sc.Float = f
		}
	case "bool":
		sc.Bool = ev.Literal == "true"
	case "Color":
		if n, ok := sema.ParseColorLiteral(ev.Literal); ok {
			sc.Int = n
		}
	}
	return sc
}

// lowerIdentLiteral lowers `Enum.Member` used as a value (field
// initializers, defaults). Unresolved names keep the NameRef fallback
// shape used by lowerMember.
func (l *lowerer) lowerIdentLiteral(v *ast.IdentLiteralValueExpr, span string) ir.Value {
	enumName := typeNameOf(v.Type)
	if reg := l.registry(); reg != nil && enumName != "" {
		if ev, found := reg.EnumValue(enumName, v.Name); found {
			return ir.Value{Kind: ir.ValueEnum, Enum: &ir.EnumValueIR{Enum: enumName, Member: v.Name, Value: enumScalarOf(ev), LocalType: ev.LocalType}, Span: span}
		}
	}
	return ir.Value{Kind: ir.ValueNameRef, RefName: enumName + "." + v.Name, Span: span}
}

// lowerMember lowers member access to typed payloads with legacy fallbacks.
func (l *lowerer) lowerMember(v *ast.MemberExpr, span string) ir.Value {
	reg := l.registry()
	// Enum member (bare or qualified target).
	enumName := ""
	switch t := v.Target.(type) {
	case *ast.IdentExpr:
		enumName = t.Name
	case *ast.MemberExpr:
		enumName = t.Name
	}
	if reg != nil && enumName != "" {
		if ev, found := reg.EnumValue(enumName, v.Name); found {
			return ir.Value{Kind: ir.ValueEnum, Enum: &ir.EnumValueIR{Enum: enumName, Member: v.Name, Value: enumScalarOf(ev), LocalType: ev.LocalType}, Span: span}
		}
	}
	ownerType := l.staticTypeName(v.Target)
	// Vector axis read.
	if (v.Name == "X" || v.Name == "Y" || v.Name == "Z" || v.Name == "W") && l.carriers != nil && l.carriers.IsVectorCarrier(ownerType) {
		return ir.Value{Kind: ir.ValueVectorAxis, VectorAxis: &ir.VectorAxisValue{Base: l.lowerExpr(v.Target), Axis: v.Name}, Span: span}
	}
	// Imported graph field read.
	if id, ok := v.Target.(*ast.IdentExpr); ok {
		if ig, found := l.imports[id.Name]; found {
			return ir.Value{Kind: ir.ValueGraphField, GraphField: &ir.GraphFieldRef{Graph: ig.GraphID, Name: v.Name}, Span: span}
		}
	}
	// Declared property read.
	if reg != nil && ownerType != "" {
		if pr, ok := reg.PropertyType(ownerType, v.Name); ok {
			return ir.Value{Kind: ir.ValueProperty, Property: &ir.PropertyValue{Owner: pr.Owner, Name: pr.Name, ID: pr.ID, ReadOnly: pr.ReadOnly}, Span: span}
		}
	}
	if name, ok := v.Target.(*ast.IdentExpr); ok {
		return ir.Value{Kind: ir.ValueNameRef, RefName: name.Name + "." + v.Name, Span: span}
	}
	return ir.Value{Kind: ir.ValueNameRef, RefName: v.Name, Span: span}
}

func assignBinaryOp(op ast.AssignOp) ir.BinaryOp {
	switch op {
	case ast.AssignAdd:
		return ir.BinAdd
	case ast.AssignSub:
		return ir.BinSub
	case ast.AssignMul:
		return ir.BinMul
	case ast.AssignDiv:
		return ir.BinDiv
	case ast.AssignMod:
		return ir.BinMod
	case ast.AssignAnd:
		return ir.BinAnd
	case ast.AssignXor:
		return ir.BinXor
	case ast.AssignOr:
		return ir.BinOr
	case ast.AssignRShift:
		return ir.BinShr
	case ast.AssignLShift:
		return ir.BinShl
	}
	return 0
}

func (l *lowerer) lowerExpr(e ast.Expr) ir.Value {
	if e == nil {
		return ir.Value{Kind: ir.ValueNone}
	}
	span := l.spanFn(exprSpan(e))
	switch v := e.(type) {
	case *ast.LitExpr:
		switch v.Kind {
		case ast.LitInt:
			n, ok := sema.ParseIntLiteral(v.Text)
			if !ok {
				l.failLiteral(span, v.Text)
				return ir.Value{Kind: ir.ValueNone, Span: span}
			}
			return ir.Value{Kind: ir.ValueInt, Int: n, Span: span}
		case ast.LitFloat:
			f, ok := sema.ParseFloatLiteral(v.Text)
			if !ok {
				l.failLiteral(span, v.Text)
				return ir.Value{Kind: ir.ValueNone, Span: span}
			}
			return ir.Value{Kind: ir.ValueFloat, Float: f, Span: span}
		case ast.LitBool:
			return ir.Value{Kind: ir.ValueBool, Bool: v.Text == "true", Span: span}
		case ast.LitString:
			return ir.Value{Kind: ir.ValueString, Str: sema.UnquoteFCString(v.Text), Span: span}
		default:
			return ir.Value{Kind: ir.ValueNil, Span: span}
		}
	case *ast.IdentExpr:
		if slot, ok := l.lookupLocal(v.Name); ok {
			return ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: v.Name, Span: span}
		}
		if slot, ok := l.fields[v.Name]; ok {
			return ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: v.Name, Span: span}
		}
		return ir.Value{Kind: ir.ValueNameRef, RefName: v.Name, Span: span}
	case *ast.BinaryExpr:
		return l.binaryValue(v.Op, l.lowerExpr(v.Left), l.lowerExpr(v.Right), span)
	case *ast.UnaryExpr:
		op := ir.UnNeg
		if v.Op == ast.UnNot {
			op = ir.UnNot
		} else if v.Op == ast.UnBitNot {
			op = ir.UnBitNot
		}
		// Stock folds unary minus on numeric literals (V1 lower.go:361-369).
		if op == ir.UnNeg {
			x := l.lowerExpr(v.Operand)
			if x.Kind == ir.ValueInt {
				x.Int = -x.Int
				return x
			}
			if x.Kind == ir.ValueFloat {
				x.Float = -x.Float
				return x
			}
		}
		return ir.Value{Kind: ir.ValueUnary, Unary: &ir.UnaryValue{Op: op, X: l.lowerExpr(v.Operand)}, Span: span}
	case *ast.CallExpr:
		target := ir.CallTarget{Name: exprName(v.Callee), Span: span}
		if mem, ok := v.Callee.(*ast.MemberExpr); ok {
			if ig, found := l.imports[exprName(mem.Target)]; found {
				target = ir.CallTarget{
					Kind: ir.CallGraph, Name: mem.Name,
					Graph: ig.GraphID, GraphID: ig.NumericID,
					Span:       ig.FuncSpans[mem.Name],
					ReturnType: ig.ReturnTypes[mem.Name],
				}
				span = l.spanFn(firstSpan(mem.NameSpan, mem.Span))
			}
		}
		if target.Kind == 0 {
			if slot, ok := l.funcs[target.Name]; ok {
				target.Kind, target.FuncSlot = ir.CallLocal, slot
			} else if id, ok := l.bf.Symbols["builtin\x00"+target.Name]; ok {
				target.Kind, target.BuiltinID = ir.CallBuiltin, id
			} else {
				target.Kind = ir.CallBuiltin
			}
		}
		args := make([]ir.Value, 0, len(v.Args))
		var outs []ir.OutArg
		for _, a := range v.Args {
			if out, ok := a.(*ast.OutArgExpr); ok {
				slot := l.nextSlot
				l.nextSlot++
				l.declareLocal(out.Name, slot)
				outs = append(outs, ir.OutArg{Name: out.Name, Slot: slot})
				continue
			}
			args = append(args, l.lowerExpr(a))
		}
		return ir.Value{Kind: ir.ValueCall, Call: &ir.CallValue{Target: target, Args: args, Outs: outs, Mode: l.callMode}, Span: span}
	case *ast.MemberExpr:
		return l.lowerMember(v, span)
	case *ast.IdentLiteralValueExpr:
		return l.lowerIdentLiteral(v, span)
	case *ast.CompositeExpr:
		val := ir.Value{Kind: ir.ValueComposite, Span: span}
		for _, it := range v.Items {
			val.Children = append(val.Children, l.lowerExpr(it))
		}
		for _, e := range v.Entries {
			val.Children = append(val.Children, l.lowerExpr(e.Value))
		}
		for _, me := range v.MapEntries {
			val.Children = append(val.Children, l.lowerExpr(me.Key), l.lowerExpr(me.Value))
		}
		return val
	case *ast.VectorLitExpr:
		items := make([]ir.Value, 0, len(v.Items))
		for _, it := range v.Items {
			items = append(items, l.lowerExpr(it))
		}
		return ir.Value{Kind: ir.ValueVectorLit, Vector: &ir.VectorLitValue{Kind: v.Kind, Items: items}, Span: span}
	case *ast.CastExpr:
		// E-021: literal cast to a different carrier produces target zero.
		if lit, ok := v.Value.(*ast.LitExpr); ok && lit.Kind == ast.LitInt {
			switch typeNameOf(v.Type) {
			case "bool":
				return ir.Value{Kind: ir.ValueBool, Bool: false, Span: span}
			case "string":
				return ir.Value{Kind: ir.ValueString, Str: "", Span: span}
			case "float":
				return ir.Value{Kind: ir.ValueFloat, Float: 0, Span: span}
			}
		}
		return l.lowerExpr(v.Value)
	case *ast.TypeofExpr:
		return ir.Value{Kind: ir.ValueNameRef, RefName: "typeof " + typeNameOf(v.Type), Span: span}
	case *ast.SelfEntityExpr:
		return ir.Value{Kind: ir.ValueThisEntity, Span: span}
	case *ast.GlobalEntityExpr:
		return ir.Value{Kind: ir.ValueGlobalEntity, Span: span}
	case *ast.IndexExpr:
		cr := l.collectionReadOf(v)
		return ir.Value{Kind: ir.ValueCollectionRead, CollectionRead: &cr, Span: span}
	case *ast.LocStringLitExpr:
		keyVal := l.lowerExpr(v.Key)
		keyStr := keyVal.Str
		if keyVal.Kind != ir.ValueString {
			keyStr = ""
		}
		return ir.Value{Kind: ir.ValueLocString, LocString: &ir.LocStringValue{Key: keyStr, Args: []ir.Value{l.lowerExpr(v.Args)}}, Span: span}
	case *ast.FuncLitExpr:
		fv := &ir.FunctionValueIR{Target: ir.CallTarget{Name: "anonymous"}}
		if v.Func.Result != nil {
			fv.ResultType = l.typeID(typeNameOf(*v.Func.Result))
		}
		return ir.Value{Kind: ir.ValueFuncValue, FuncValue: fv, Span: span}
	}
	return ir.Value{Kind: ir.ValueNone, Span: span}
}

func lowerBinaryOp(op ast.BinaryOp) ir.BinaryOp {
	switch op {
	case ast.BinAdd:
		return ir.BinAdd
	case ast.BinSub:
		return ir.BinSub
	case ast.BinMul:
		return ir.BinMul
	case ast.BinDiv:
		return ir.BinDiv
	case ast.BinMod:
		return ir.BinMod
	case ast.BinShl:
		return ir.BinShl
	case ast.BinShr:
		return ir.BinShr
	case ast.BinAnd:
		return ir.BinAnd
	case ast.BinXor:
		return ir.BinXor
	case ast.BinOr:
		return ir.BinOr
	case ast.BinEq:
		return ir.BinEq
	case ast.BinNeq:
		return ir.BinNeq
	case ast.BinLt:
		return ir.BinLt
	case ast.BinLe:
		return ir.BinLe
	case ast.BinGt:
		return ir.BinGt
	case ast.BinGe:
		return ir.BinGe
	case ast.BinLogAnd:
		return ir.BinLogAnd
	case ast.BinLogOr:
		return ir.BinLogOr
	}
	return 0
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '`') {
		return s[1 : len(s)-1]
	}
	return s
}

func exprSpan(e ast.Expr) contract.Span {
	if n, ok := e.(interface{ NodeSpan() contract.Span }); ok {
		return n.NodeSpan()
	}
	return contract.Span{}
}
