package ast

// Visitor holds optional callbacks for WalkFile. Nil callbacks are
// skipped. Visit order is source order, depth-first, parent before
// children — the order later stages (resolve inventories, bind
// lowering) expect.
type Visitor struct {
	Decl   func(*Decl)
	Member func(*Member)
	Stmt   func(*Stmt)
	Expr   func(*Expr)
	Type   func(*TypeExpr)
}

// WalkFile walks every declaration, member, statement, expression
// and type in source order.
func WalkFile(f *File, v Visitor) {
	if f == nil {
		return
	}
	for _, d := range f.Decls {
		WalkDecl(d, v)
	}
}

func WalkDecl(d *Decl, v Visitor) {
	if d == nil {
		return
	}
	if v.Decl != nil {
		v.Decl(d)
	}
	for _, dec := range d.Decorators {
		for _, t := range dec.Types {
			WalkType(t, v)
		}
	}
	WalkType(d.Target, v)
	for _, m := range d.Members {
		WalkMember(m, v)
	}
	for _, p := range d.Params {
		WalkType(p.Type, v)
		WalkExpr(p.Default, v)
	}
	WalkType(d.Result, v)
	for i := range d.Body {
		WalkStmt(&d.Body[i], v)
	}
}

func WalkMember(m *Member, v Visitor) {
	if m == nil {
		return
	}
	if v.Member != nil {
		v.Member(m)
	}
	for _, dec := range m.Decorators {
		for _, t := range dec.Types {
			WalkType(t, v)
		}
	}
	WalkType(m.Type, v)
	WalkExpr(m.Init, v)
	for _, p := range m.Params {
		WalkType(p.Type, v)
		WalkExpr(p.Default, v)
	}
	WalkType(m.Result, v)
	for i := range m.Body {
		WalkStmt(&m.Body[i], v)
	}
}

func WalkStmt(s *Stmt, v Visitor) {
	if s == nil {
		return
	}
	if v.Stmt != nil {
		v.Stmt(s)
	}
	WalkType(s.Type, v)
	WalkExpr(s.Target, v)
	WalkExpr(s.Expr, v)
	WalkExpr(s.Init, v)
	WalkExpr(s.Coll, v)
	WalkExpr(s.Start, v)
	WalkExpr(s.End, v)
	WalkExpr(s.Step, v)
	for i := range s.Body {
		WalkStmt(&s.Body[i], v)
	}
	for i := range s.ElseBody {
		WalkStmt(&s.ElseBody[i], v)
	}
}

func WalkExpr(e *Expr, v Visitor) {
	if e == nil {
		return
	}
	if v.Expr != nil {
		v.Expr(e)
	}
	WalkExpr(e.Target, v)
	WalkExpr(e.Left, v)
	WalkExpr(e.Right, v)
	WalkExpr(e.Operand, v)
	WalkExpr(e.Func, v)
	WalkExpr(e.Index, v)
	WalkType(e.Type, v)
	WalkType(e.Result, v)
	for _, a := range e.GenArgs {
		WalkType(a, v)
	}
	for _, a := range e.Args {
		WalkExpr(a, v)
	}
	for _, el := range e.Elems {
		WalkExpr(el.Key, v)
		WalkExpr(el.Value, v)
	}
	for _, p := range e.Params {
		WalkType(p.Type, v)
		WalkExpr(p.Default, v)
	}
	for i := range e.Body {
		WalkStmt(&e.Body[i], v)
	}
}

func WalkType(t *TypeExpr, v Visitor) {
	if t == nil {
		return
	}
	if v.Type != nil {
		v.Type(t)
	}
	for _, a := range t.Args {
		WalkType(a, v)
	}
	for _, p := range t.Parts {
		WalkType(p, v)
	}
	for _, p := range t.Params {
		WalkType(p.Type, v)
		WalkExpr(p.Default, v)
	}
	WalkType(t.Result, v)
}
