package lowering

import (
	"fmt"
	"path/filepath"
	"strings"

	"craftland/compiler-v2/internal/alloc"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

type TypeKind uint8

const (
	TypeKindUnknown TypeKind = iota
	TypeKindAlias
	TypeKindComponent
	TypeKindEnum
)

// GraphIndex provides cross-file symbol info needed for lowering/emission.
// Built by driver from all parsed+resolved files (deterministic order).
type GraphIndex struct {
	Graphs map[string]*GraphInfo
	Types  map[string]TypeKind
}

func (idx *GraphIndex) TypeKindOf(name string) TypeKind {
	if idx == nil || idx.Types == nil { return TypeKindUnknown }
	return idx.Types[name]
}

func (idx *GraphIndex) AddType(name string, k TypeKind) {
	if idx.Types == nil { idx.Types = map[string]TypeKind{} }
	idx.Types[name] = k
}

type GraphInfo struct {
	Name    string
	GraphID string
	Funcs   map[string]FuncInfo
	Fields  map[string]FieldInfo
}

type FuncInfo struct {
	Name           string
	Slot           ir.SlotID
	ReturnType     ir.TypeID
	ReturnTypeName string
	Span           string
	ParamTypes     []ir.TypeID
}

type FieldInfo struct {
	Name string
	Slot ir.SlotID
	Type ir.TypeID
	Span string
}

func NewGraphIndex() *GraphIndex { return &GraphIndex{Graphs: map[string]*GraphInfo{}} }

func (idx *GraphIndex) Add(g *GraphInfo) {
	if idx.Graphs == nil {
		idx.Graphs = map[string]*GraphInfo{}
	}
	idx.Graphs[g.Name] = g
}

func (idx *GraphIndex) LookupFunc(graphName, funcName string) (FuncInfo, bool) {
	g, ok := idx.Graphs[graphName]
	if !ok {
		return FuncInfo{}, false
	}
	f, ok := g.Funcs[funcName]
	return f, ok
}

type SpanFunc func(diag.Pos) string

func Lower(file *ir.File) (*ir.Program, diag.Diagnostics) {
	return LowerWithIndex(file, nil, nil)
}

func LowerWithIndex(file *ir.File, index *GraphIndex, span SpanFunc) (*ir.Program, diag.Diagnostics) {
	l := &lowerer{
		alloc:  alloc.New(),
		slots:  map[ir.SymbolID]ir.SlotID{},
		index:  index,
		spanFn: span,
	}
	prog := l.lowerFile(file)
	return prog, l.diags
}

type lowerer struct {
	alloc  *alloc.Allocator
	diags  diag.Diagnostics
	slots  map[ir.SymbolID]ir.SlotID
	index  *GraphIndex
	spanFn SpanFunc

	graphName  string
	imports    map[string]string // alias -> graph name
	localTypes map[ir.SlotID]ir.TypeID
	fieldSlots map[ir.SlotID]bool
	nextLocal  ir.SlotID
}

func (l *lowerer) lowerFile(file *ir.File) *ir.Program {
	out := &ir.Program{}
	for _, d := range file.Decls {
		switch g := d.(type) {
		case *ir.GraphDecl:
			out.Graphs = append(out.Graphs, l.lowerGraph(file, g))
		case *ir.AliasDecl, *ir.ComponentDecl:
			// non-graph top-level decls: no graph IR to emit (handled by assembly path)
		default:
			l.errorf(d.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported top-level decl %s", d.NodeKind())
		}
	}
	return out
}

func (l *lowerer) lowerGraph(file *ir.File, g *ir.GraphDecl) ir.Graph {
	l.graphName = g.Name
	l.imports = map[string]string{}
	for _, imp := range file.Imports {
		base := filepath.Base(imp.Path)
		name := strings.TrimSuffix(base, filepath.Ext(base))
		l.imports[imp.Alias] = name
	}

	lg := ir.Graph{ID: l.alloc.Graph(), Name: g.Name}

	// Pre-assign slots for fields and funcs in declaration order.
	for _, m := range g.Members {
		switch n := m.(type) {
		case *ir.FieldDecl:
			if n.Symbol.IsValid() {
				l.slots[n.Symbol] = l.alloc.Slot()
			}
		case *ir.FuncDecl:
			if n.Symbol.IsValid() {
				l.slots[n.Symbol] = l.alloc.Slot()
			}
		}
	}

	l.fieldSlots = map[ir.SlotID]bool{}
	for _, m := range g.Members {
		switch n := m.(type) {
		case *ir.FieldDecl:
			lg.Fields = append(lg.Fields, l.lowerField(n))
		case *ir.FuncDecl:
			lg.Funcs = append(lg.Funcs, l.lowerFunc(n))
		default:
			l.errorf(m.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported member %s", m.NodeKind())
		}
	}
	return lg
}

func (l *lowerer) lowerField(f *ir.FieldDecl) ir.Field {
	slot := l.slots[f.Symbol]
	l.fieldSlots[slot] = true
	out := ir.Field{Name: f.Name, Type: f.TypeID, TypeName: typeNameOf(f), Slot: slot, Span: l.span(f.Span)}
	if f.Init != nil {
		v := l.lowerExpr(f.Init)
		out.Init = &v
	}
	return out
}

func (l *lowerer) lowerFunc(fn *ir.FuncDecl) ir.Func {
	out := ir.Func{Slot: l.slots[fn.Symbol], Name: fn.Name, Span: l.span(fn.Span)}
	if fn.Return != nil {
		out.ReturnType = fn.Return.TypeID
		out.ReturnTypeName = fn.Return.Name
	}

	// Local index space is per-function (params then locals), 0-based.
	// This matches stock GetLocalVarByIndex/DefLocalVar slot numbering.
	nextLocal := ir.SlotID(0)
	l.localTypes = map[ir.SlotID]ir.TypeID{}
	for _, p := range fn.Params {
		slot := nextLocal
		nextLocal++
		if p.Symbol.IsValid() {
			l.slots[p.Symbol] = slot
		}
		out.Params = append(out.Params, ir.ParamSlot{Slot: slot, Name: p.Name, Type: p.TypeID, TypeName: typeNameOfParam(p), Span: l.span(p.Span)})
		l.localTypes[slot] = p.TypeID
	}

	// store counter on lowerer via closure-like field? simplest: use localTypes sentinel
	l.nextLocal = nextLocal
	if fn.Body != nil {
		out.Body = l.lowerBlock(fn.Body)
	}
	return out
}

func (l *lowerer) lowerBlock(b *ir.Block) []ir.Instr {
	var out []ir.Instr
	for _, s := range b.Stmts {
		out = append(out, l.lowerStmt(s)...)
	}
	return out
}

func (l *lowerer) lowerStmt(s ir.Stmt) []ir.Instr {
	switch n := s.(type) {
	case *ir.VarDecl:
		slot := l.nextLocal
		l.nextLocal++
		if n.Symbol.IsValid() {
			l.slots[n.Symbol] = slot
		}
		l.localTypes[slot] = n.TypeID
		li := &ir.LocalDeclInstr{Slot: slot, Name: n.Name, Type: n.TypeID, TypeName: typeNameOfLocal(n), Span: l.span(n.Span)}
		li.K = ir.InstrLocalDecl
		if n.Init != nil {
			v := l.lowerExpr(n.Init)
			li.Init = &v
		}
		return []ir.Instr{li}

	case *ir.ReturnStmt:
		ri := &ir.ReturnInstr{Span: l.span(n.Span)}
		ri.K = ir.InstrReturn
		if n.Value != nil {
			v := l.lowerExpr(n.Value)
			ri.Value = &v
		}
		return []ir.Instr{ri}

	case *ir.AssignStmt:
		// Member target: obj.field = v
		if mem, ok := n.Target.(*ir.MemberExpr); ok {
			obj := l.lowerExpr(mem.Object)
			v := l.lowerExpr(n.Value)
			fa := &ir.FieldAssignInstr{Object: obj, Field: mem.Name, Value: v, Span: l.span(n.Span)}
			fa.K = ir.InstrFieldAssign
			return []ir.Instr{fa}
		}
		targetSlot, ok := l.lowerTarget(n.Target)
		if !ok {
			l.errorf(n.Target.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported assignment target %s", n.Target.NodeKind())
			return nil
		}
		v := l.lowerExpr(n.Value)
		ai := &ir.AssignInstr{Target: targetSlot, Value: v, Span: l.span(n.Span)}
		ai.K = ir.InstrAssign
		return []ir.Instr{ai}

	case *ir.ExprStmt:
		v := l.lowerExpr(n.Expr)
		ei := &ir.ExprInstr{Value: v, Span: l.span(n.Span)}
		ei.K = ir.InstrExpr
		return []ir.Instr{ei}

	case *ir.IfStmt:
		cond := l.lowerExpr(n.Cond)
		var thenInstrs, elseInstrs []ir.Instr
		if n.Then != nil {
			for _, st := range n.Then.Stmts { thenInstrs = append(thenInstrs, l.lowerStmt(st)...) }
		}
		if n.Else != nil {
			for _, st := range n.Else.Stmts { elseInstrs = append(elseInstrs, l.lowerStmt(st)...) }
		}
		ii := &ir.IfInstr{Cond: cond, Then: thenInstrs, Else: elseInstrs, Span: l.span(n.Span)}
		if n.ElseSpan.Line != 0 || n.ElseSpan.Col != 0 {
			ii.ElseSpan = l.span(n.ElseSpan)
		}
		ii.K = ir.InstrIf
		return []ir.Instr{ii}

	case *ir.WhileStmt:
		cond := l.lowerExpr(n.Cond)
		var body []ir.Instr
		if n.Body != nil {
			for _, st := range n.Body.Stmts { body = append(body, l.lowerStmt(st)...) }
		}
		wi := &ir.WhileInstr{Cond: cond, Body: body, Span: l.span(n.Span)}
		wi.K = ir.InstrWhile
		return []ir.Instr{wi}

	case *ir.BreakStmt:
		bi := &ir.BreakInstr{Span: l.span(n.Span)}; bi.K = ir.InstrBreak; return []ir.Instr{bi}
	case *ir.ContinueStmt:
		ci := &ir.ContinueInstr{Span: l.span(n.Span)}; ci.K = ir.InstrContinue; return []ir.Instr{ci}

	default:
		l.errorf(s.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported statement %s", s.NodeKind())
		return nil
	}
}

func (l *lowerer) lowerTarget(e ir.Expr) (ir.SlotID, bool) {
	switch n := e.(type) {
	case *ir.NameExpr:
		if !n.Symbol.IsValid() {
			return 0, false
		}
		slot, ok := l.slots[n.Symbol]
		return slot, ok
	default:
		return 0, false
	}
}

func (l *lowerer) lowerExpr(e ir.Expr) ir.Value {
	switch n := e.(type) {
	case *ir.IntLit:
		var v int64
		_, err := fmt.Sscanf(n.Value, "%d", &v)
		if err != nil {
			l.errorf(n.Span, diag.CodeParseError, "invalid integer literal %q", n.Value)
		}
		return ir.Value{Kind: ir.ValueInt, Int: v}

	case *ir.FloatLit:
		var v float64
		_, err := fmt.Sscanf(n.Value, "%f", &v)
		if err != nil {
			l.errorf(n.Span, diag.CodeParseError, "invalid float literal %q", n.Value)
		}
		return ir.Value{Kind: ir.ValueFloat, Float: v}

	case *ir.BoolLit:
		return ir.Value{Kind: ir.ValueBool, Bool: n.Value}

	case *ir.NilLit:
		return ir.Value{Kind: ir.ValueNil, Span: l.span(n.Span)}

	case *ir.StringLit:
		return ir.Value{Kind: ir.ValueString, String: n.Value}

	case *ir.NameExpr:
		if n.Name == "nil" && !n.Symbol.IsValid() {
			return ir.Value{Kind: ir.ValueNil, Span: l.span(n.Span)}
		}
		if n.Name == "globalEntity" && !n.Symbol.IsValid() {
			return ir.Value{Kind: ir.ValueGlobalEntity, RefName: n.Name, Span: l.span(n.Span)}
		}
		if n.Name == "thisEntity" && !n.Symbol.IsValid() {
			return ir.Value{Kind: ir.ValueThisEntity, RefName: n.Name, Span: l.span(n.Span)}
		}
		slot := l.slots[n.Symbol]
		return ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: n.Name, Span: l.span(n.Span)}

	case *ir.BinaryExpr:
		left := l.lowerExpr(n.Left)
		right := l.lowerExpr(n.Right)
		return ir.Value{Kind: ir.ValueBinary, Binary: &ir.BinaryValue{Op: ir.BinaryOp(n.Op), Left: left, Right: right}, Span: l.span(n.Span)}

	case *ir.UnaryExpr:
		x := l.lowerExpr(n.X)
		// Stock folds unary minus on numeric literals into a literal (proven: Neg fixture).
		if n.Op == "-" {
			if x.Kind == ir.ValueInt {
				return ir.Value{Kind: ir.ValueInt, Int: -x.Int, Span: l.span(n.Span)}
			}
			if x.Kind == ir.ValueFloat {
				return ir.Value{Kind: ir.ValueFloat, Float: -x.Float, Span: l.span(n.Span)}
			}
		}
		return ir.Value{Kind: ir.ValueUnary, Unary: &ir.UnaryValue{Op: ir.UnaryOp(n.Op), X: x}, Span: l.span(n.Span)}

	case *ir.CastExpr:
		// DEBT: proper cast opcode/shape not ported; pass through inner for now.
		v := l.lowerExpr(n.X)
		v.Span = l.span(n.Span)
		return v

	case *ir.CallExpr:
		return l.lowerCall(n)

	case *ir.MemberExpr:
		if n.Symbol.IsValid() {
			slot := l.slots[n.Symbol]
			return ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: n.Name}
		}
		// v1-proven dialect element-enum literal.
		if n.EnumValue != nil && n.EnumValue.IsString {
			return ir.Value{Kind: ir.ValueString, String: n.EnumValue.String, Span: l.span(n.Span)}
		}
		// DEBT: full module/member binding not ported. Carry external member ref.
		if name, ok := n.Object.(*ir.NameExpr); ok {
			return ir.Value{Kind: ir.ValueExternalMember, External: &ir.ExternalMember{Object: name.Name, Member: n.Name}, Span: l.span(n.Span)}
		}
		l.errorf(n.Span, diag.CodeUnsupported, "lowering: unsupported member expression %s", n.Name)
		return ir.Value{Kind: ir.ValueNone}

	default:
		if e != nil {
			l.errorf(e.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported expression %s", e.NodeKind())
		}
		return ir.Value{Kind: ir.ValueNone}
	}
}

func (l *lowerer) lowerCall(n *ir.CallExpr) ir.Value {
	// cross-graph call: Alias.Func(...)
	if mem, ok := n.Callee.(*ir.MemberExpr); ok {
		if name, ok2 := mem.Object.(*ir.NameExpr); ok2 {
			if graphName, isImport := l.imports[name.Name]; isImport {
				target := ir.CallTarget{Kind: ir.CallTargetGraph, Name: mem.Name, GraphName: graphName}
				if l.index != nil {
					if g, ok := l.index.Graphs[graphName]; ok {
						target.GraphID = g.GraphID
					}
					if fi, ok := l.index.LookupFunc(graphName, mem.Name); ok {
						target.Slot = fi.Slot
						target.FuncSpan = fi.Span
						target.Name = fi.Name
						target.ReturnType = fi.ReturnType
						target.ReturnTypeName = fi.ReturnTypeName
					}
				}
				args := make([]ir.Value, 0, len(n.Args))
				for _, a := range n.Args {
					args = append(args, l.lowerExpr(a))
				}
				return ir.Value{Kind: ir.ValueCall, Call: &ir.CallValue{Target: target, Args: args}, Span: l.span(n.Span)}
			}
		}
		l.errorf(n.Span, diag.CodeUnsupported, "lowering: unsupported member call")
		return ir.Value{Kind: ir.ValueNone}
	}

	if name, ok := n.Callee.(*ir.NameExpr); ok {
		target := ir.CallTarget{Kind: ir.CallTargetLocal, Name: name.Name, GraphName: l.graphName}
		if name.Symbol.IsValid() {
			target.Slot = l.slots[name.Symbol]
		}
		if l.index != nil {
			if fi, ok := l.index.LookupFunc(l.graphName, name.Name); ok {
				target.ReturnType = fi.ReturnType
				target.ReturnTypeName = fi.ReturnTypeName
				target.FuncSpan = fi.Span
			}
		}
		args := make([]ir.Value, 0, len(n.Args))
		for _, a := range n.Args {
			args = append(args, l.lowerExpr(a))
		}
		return ir.Value{Kind: ir.ValueCall, Call: &ir.CallValue{Target: target, Args: args}, Span: l.span(n.Span)}
	}

	l.errorf(n.Span, diag.CodeUnsupported, "lowering: unsupported callee %s", n.Callee.NodeKind())
	return ir.Value{Kind: ir.ValueNone}
}

func typeNameOf(f *ir.FieldDecl) string {
	if f.Type != nil { return f.Type.Name }
	return ""
}
func typeNameOfParam(p *ir.Param) string {
	if p.Type != nil { return p.Type.Name }
	return ""
}
func typeNameOfLocal(n *ir.VarDecl) string {
	if n.Type != nil { return n.Type.Name }
	return ""
}

func (l *lowerer) span(pos diag.Pos) string {
	if l.spanFn != nil { return l.spanFn(pos) }
	return ""
}

func (l *lowerer) errorf(pos diag.Pos, code diag.Code, format string, args ...any) {
	l.diags = append(l.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Code:     code,
		Pos:      pos,
		Message:  fmt.Sprintf(format, args...),
	})
}
