package lowering

import (
	"fmt"

	"craftland/compiler-v2/internal/alloc"
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// Lower transforms a resolved AST file into a lowered, emit-ready program.
//
// Why this pass exists: the backend should not walk syntax trees or re-derive
// meaning. Lowering normalizes the resolved AST into an explicit target-shaped
// IR and assigns deterministic IDs/slots in one place (single owner).
//
// Ordering rule (determinism): we walk declarations/members/statements in source
// order and allocate IDs/slots in that encounter order. Same input => same IDs.
func Lower(file *ir.File) (*ir.Program, diag.Diagnostics) {
	l := &lowerer{
		alloc:  alloc.New(),
		slots:  map[ir.SymbolID]ir.SlotID{},
	}
	prog := l.lowerFile(file)
	return prog, l.diags
}

type lowerer struct {
	alloc *alloc.Allocator
	diags diag.Diagnostics

	// slots maps resolved symbols to their allocated slots.
	// This lets name references lower to explicit slot refs.
	slots map[ir.SymbolID]ir.SlotID
}

func (l *lowerer) lowerFile(file *ir.File) *ir.Program {
	out := &ir.Program{}
	for _, d := range file.Decls {
		switch g := d.(type) {
		case *ir.GraphDecl:
			out.Graphs = append(out.Graphs, l.lowerGraph(g))
		default:
			l.errorf(d.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported top-level decl %s", d.NodeKind())
		}
	}
	return out
}

func (l *lowerer) lowerGraph(g *ir.GraphDecl) ir.Graph {
	lg := ir.Graph{
		ID:   l.alloc.Graph(),
		Name: g.Name,
	}

	// Allocate slots for fields and funcs in declaration order for determinism.
	// We pre-assign so references inside bodies can resolve to slots.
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
	out := ir.Field{
		Name: f.Name,
		Type: f.TypeID,
		Slot: l.slots[f.Symbol],
	}
	if f.Init != nil {
		v := l.lowerExpr(f.Init)
		out.Init = &v
	}
	return out
}

func (l *lowerer) lowerFunc(fn *ir.FuncDecl) ir.Func {
	out := ir.Func{
		Slot:       l.slots[fn.Symbol],
		Name:       fn.Name,
		ReturnType: 0,
	}
	if fn.Return != nil {
		out.ReturnType = fn.Return.TypeID
	}

	for _, p := range fn.Params {
		slot := l.alloc.Slot()
		if p.Symbol.IsValid() {
			l.slots[p.Symbol] = slot
		}
		out.Params = append(out.Params, ir.ParamSlot{Slot: slot, Name: p.Name, Type: p.TypeID})
	}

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
		// Allocate a slot for the local so later references can point at it.
		slot := l.alloc.Slot()
		if n.Symbol.IsValid() {
			l.slots[n.Symbol] = slot
		}
		if n.Init == nil {
			return nil
		}
		v := l.lowerExpr(n.Init)
		return []ir.Instr{&ir.AssignInstr{
			Target: slot,
			Value:  v,
		}}

	case *ir.ReturnStmt:
		ri := &ir.ReturnInstr{}
		if n.Value != nil {
			v := l.lowerExpr(n.Value)
			ri.Value = &v
		}
		return []ir.Instr{ri}

	case *ir.AssignStmt:
		targetSlot, ok := l.lowerTarget(n.Target)
		if !ok {
			l.errorf(n.Target.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported assignment target %s", n.Target.NodeKind())
			return nil
		}
		v := l.lowerExpr(n.Value)
		return []ir.Instr{&ir.AssignInstr{Target: targetSlot, Value: v}}

	case *ir.ExprStmt:
		v := l.lowerExpr(n.Expr)
		return []ir.Instr{&ir.ExprInstr{Value: v}}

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
		// Parse is trivial for M1 ints (decimal). Errors fall back to 0 with diag.
		var v int64
		_, err := fmt.Sscanf(n.Value, "%d", &v)
		if err != nil {
			l.errorf(n.Span, diag.CodeParseError, "invalid integer literal %q", n.Value)
		}
		return ir.Value{Kind: ir.ValueInt, Int: v}

	case *ir.BoolLit:
		return ir.Value{Kind: ir.ValueBool, Bool: n.Value}

	case *ir.StringLit:
		return ir.Value{Kind: ir.ValueString, String: n.Value}

	case *ir.NameExpr:
		slot := l.slots[n.Symbol]
		return ir.Value{Kind: ir.ValueNameRef, RefSlot: slot, RefName: n.Name}

	case *ir.BinaryExpr:
		// M2 minimal: we don't have a binary instr/value shape; represent as
		// a string-tagged value is wrong. Instead fail closed.
		l.errorf(n.Span, diag.CodeUnsupported, "lowering: binary expression not supported in M2 emitter yet (%s)", n.Op)
		return ir.Value{Kind: ir.ValueNone}

	case *ir.CallExpr:
		l.errorf(n.Span, diag.CodeUnsupported, "lowering: call expression not supported in M2 emitter yet")
		return ir.Value{Kind: ir.ValueNone}

	case *ir.MemberExpr:
		l.errorf(n.Span, diag.CodeUnsupported, "lowering: member expression not supported in M2 emitter yet")
		return ir.Value{Kind: ir.ValueNone}

	default:
		if e != nil {
			l.errorf(e.NodeSpan(), diag.CodeUnsupported, "lowering: unsupported expression %s", e.NodeKind())
		}
		return ir.Value{Kind: ir.ValueNone}
	}
}

func (l *lowerer) errorf(pos diag.Pos, code diag.Code, format string, args ...any) {
	l.diags = append(l.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Code:     code,
		Pos:      pos,
		Message:  fmt.Sprintf(format, args...),
	})
}
