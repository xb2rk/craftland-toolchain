package ir_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

func scalarRef(b dialect.BuiltinType) ir.TypeRef {
	c, ok := dialect.CarrierOf(b)
	if !ok {
		panic("test setup: no carrier row")
	}
	return ir.TypeRef{Class: ir.TypeScalar, Carrier: b, Scalar: c.Scalar}
}

func TestTypeRefCarrierRowFromFixture(t *testing.T) {
	// package dir: internal/ir -> module root is ../..
	path := filepath.Join("..", "..", "testdata", "core", "ir-model", "cases.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		Carriers []struct {
			Name   string `json:"name"`
			Pin    uint64 `json:"pin"`
			Scalar string `json:"scalar"`
		} `json:"carriers"`
	}
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatal(err)
	}
	if len(fx.Carriers) == 0 {
		t.Fatalf("empty fixture")
	}
	for _, want := range fx.Carriers {
		c, ok := dialect.CarrierByName(want.Name)
		if !ok {
			t.Fatalf("dialect has no carrier %q", want.Name)
		}
		ref := scalarRef(c.Type)
		row, ok := ref.CarrierRow()
		if !ok {
			t.Fatalf("%s: CarrierRow missing", want.Name)
		}
		if row.Pin != want.Pin || row.Name != want.Name || row.Scalar.String() != want.Scalar {
			t.Fatalf("%s: row pin=%d name=%q scalar=%q want pin=%d scalar=%q",
				want.Name, row.Pin, row.Name, row.Scalar.String(), want.Pin, want.Scalar)
		}
		if ref.Carrier != c.Type {
			t.Fatalf("%s: TypeRef carrier handle drifted: %v", want.Name, ref.Carrier)
		}
	}
}

func TestTypeRefIsString(t *testing.T) {
	if !scalarRef(dialect.BuiltinString).IsString() {
		t.Fatalf("BuiltinString must be string domain")
	}
	named := ir.TypeRef{Class: ir.TypeNamed, Scalar: dialect.ScalarString, Payload: &ir.NamedTypePayload{Name: "Label"}}
	if !named.IsString() {
		t.Fatalf("named scalar-string type must be string domain")
	}
	if scalarRef(dialect.BuiltinInt).IsString() {
		t.Fatalf("int must not be string domain")
	}
	if _, ok := (ir.TypeRef{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Name: "Point"}}).CarrierRow(); ok {
		t.Fatalf("user named type must have no carrier row")
	}
}

func TestTypeRefPayloadsByClass(t *testing.T) {
	int64Ref := scalarRef(dialect.BuiltinInt64)

	gen := ir.TypeRef{
		Class:   ir.TypeGeneric,
		Payload: &ir.GenericPayload{Family: ir.FamilyList, Args: []ir.TypeRef{int64Ref}},
	}
	gp, ok := gen.Payload.(*ir.GenericPayload)
	if !ok || gp.Family != ir.FamilyList || len(gp.Args) != 1 || gp.Args[0].Carrier != dialect.BuiltinInt64 {
		t.Fatalf("generic payload=%+v", gen.Payload)
	}

	alias := ir.TypeRef{
		Class: ir.TypeAlias, IDs: ir.TypeIDs{Declared: 424242, HasDeclared: true},
		Payload: &ir.AliasPayload{Op: ir.AliasOr, Alternatives: []ir.TypeRef{
			scalarRef(dialect.BuiltinInt), scalarRef(dialect.BuiltinFloat),
		}},
	}
	ap, ok := alias.Payload.(*ir.AliasPayload)
	if !ok || ap.Op != ir.AliasOr || len(ap.Alternatives) != 2 ||
		ap.Alternatives[0].Carrier != dialect.BuiltinInt || ap.Alternatives[1].Carrier != dialect.BuiltinFloat {
		t.Fatalf("alias payload=%+v (alternatives must stay verbatim, in order)", alias.Payload)
	}
	if !alias.IDs.HasDeclared || alias.IDs.Declared != 424242 {
		t.Fatalf("alias declared identity lost: %+v", alias.IDs)
	}

	fn := ir.TypeRef{
		Class:   ir.TypeFunc,
		Payload: &ir.FuncPayload{Func: &ir.FuncTypeRef{Async: true, Sig: ir.FuncSig{Result: &int64Ref}}},
	}
	fp, ok := fn.Payload.(*ir.FuncPayload)
	if !ok || fp.Func == nil || !fp.Func.Async || fp.Func.Sig.Result == nil || fp.Func.Sig.Result.Carrier != dialect.BuiltinInt64 {
		t.Fatalf("func payload=%+v", fn.Payload)
	}
}

// stmtKindForPayload is the test-side exhaustiveness net: every
// payload type must map to exactly its envelope Kind.
func stmtKindForPayload(pl ir.StmtPayload) ir.StmtKind {
	switch pl.(type) {
	case *ir.BlockPayload:
		return ir.StmtBlock
	case *ir.ExprStmtPayload:
		return ir.StmtExpr
	case *ir.CallStmtPayload:
		return ir.StmtCall
	case *ir.VarDeclPayload:
		return ir.StmtVarDecl
	case *ir.AssignPayload:
		return ir.StmtAssign
	case *ir.FuncPointAssignPayload:
		return ir.StmtFuncPointAssign
	case *ir.SelfModifyPayload:
		return ir.StmtSelfModify
	case *ir.ReturnPayload:
		return ir.StmtReturn
	case *ir.IfPayload:
		return ir.StmtIf
	case *ir.WhilePayload:
		return ir.StmtWhile
	case *ir.ForPayload:
		return ir.StmtFor
	case *ir.SwitchPayload:
		return ir.StmtSwitch
	}
	return 0
}

func exprKindForPayload(pl ir.ExprPayload) ir.ExprKind {
	switch pl.(type) {
	case *ir.LiteralPayload:
		return ir.ExprLiteral
	case *ir.IdentPayload:
		return ir.ExprIdent
	case *ir.MemberPayload:
		return ir.ExprMember
	case *ir.CallPayload:
		return ir.ExprCall
	case *ir.UnaryPayload:
		return ir.ExprUnary
	case *ir.BinaryPayload:
		return ir.ExprBinary
	case *ir.CastPayload:
		return ir.ExprCast
	case *ir.TypeofPayload:
		return ir.ExprTypeof
	case *ir.IdentLiteralPayload:
		return ir.ExprIdentLiteral
	case *ir.GenericPostfixPayload:
		return ir.ExprGenericPostfix
	case *ir.IndexPayload:
		return ir.ExprIndex
	case *ir.ListPayload:
		return ir.ExprListLit
	case *ir.MapPayload:
		return ir.ExprMapLit
	case *ir.TuplePayload:
		return ir.ExprTupleLit
	case *ir.VectorPayload:
		return ir.ExprVectorLit
	case *ir.LocStringPayload:
		return ir.ExprLocString
	case *ir.AnonFuncPayload:
		return ir.ExprAnonFunc
	case *ir.OutVarPayload:
		return ir.ExprOutVar
	}
	return 0
}

// TestSampleTreeKindPayloadAgreement builds a small lowered tree the
// way lower will and asserts every envelope Kind agrees with its
// sealed payload, spans survive verbatim, and types carry carrier
// handles (never re-spelled names).
func TestSampleTreeKindPayloadAgreement(t *testing.T) {
	span := contract.Span{File: 7, Path: "Main.fcg", StartByte: 10, EndByte: 14, StartLine: 3, StartCol: 5}
	intRef := scalarRef(dialect.BuiltinInt)

	lit := &ir.Expr{Kind: ir.ExprLiteral, Span: span, Type: intRef, HasType: true,
		Payload: &ir.LiteralPayload{Text: "41", Value: dialect.IntLiteralOf(41)}}
	bin := &ir.Expr{Kind: ir.ExprBinary, Span: span, Type: intRef, HasType: true,
		Payload: &ir.BinaryPayload{Op: ir.OpAdd, Left: lit, Right: lit, OpSpan: span}}
	ret := &ir.Stmt{Kind: ir.StmtReturn, Span: span, Payload: &ir.ReturnPayload{Value: bin}}
	varDecl := &ir.Stmt{Kind: ir.StmtVarDecl, Span: span, Payload: &ir.VarDeclPayload{
		Name: "total", NameSpan: span, Declared: &intRef, Init: lit, Slot: 0}}
	fn := ir.Func{
		Name: "F", NameSpan: span, Params: []ir.Param{
			{Name: "xs", NameSpan: span, Type: ir.TypeRef{Class: ir.TypeGeneric,
				Payload: &ir.GenericPayload{Family: ir.FamilyList, Args: []ir.TypeRef{intRef}}}, Slot: 0, Span: span},
		},
		Result: &intRef,
		Body:   &ir.Block{Span: span, Stmts: []*ir.Stmt{varDecl, ret}},
	}
	g := ir.Graph{Name: "Main", Module: "Main.fcg", Static: true, SymbolID: 100001, HasSymbol: true,
		Funcs: []ir.Func{fn}, Span: span}

	for _, st := range g.Funcs[0].Body.Stmts {
		if got := stmtKindForPayload(st.Payload); got != st.Kind {
			t.Fatalf("stmt kind=%v payload=%T want kind %v", st.Kind, st.Payload, got)
		}
		if st.Span != span {
			t.Fatalf("stmt span lost in lowering shape: %+v", st.Span)
		}
	}
	for _, e := range []*ir.Expr{lit, bin} {
		if got := exprKindForPayload(e.Payload); got != e.Kind {
			t.Fatalf("expr kind=%v payload=%T want kind %v", e.Kind, e.Payload, got)
		}
		if !e.HasType || e.Type.Carrier != dialect.BuiltinInt {
			t.Fatalf("expr type carrier handle lost: %+v", e.Type)
		}
	}
	bp := bin.Payload.(*ir.BinaryPayload)
	if bp.Op != ir.OpAdd || bp.Left != lit || bp.Right != lit {
		t.Fatalf("binary payload=%+v", bp)
	}
	if !g.HasSymbol || g.SymbolID != 100001 || !g.Static || g.Funcs[0].Body.Stmts[0].Payload.(*ir.VarDeclPayload).Slot != 0 {
		t.Fatalf("graph/func shape lost: %+v", g)
	}
}

func TestHeaderDeclPayloadKinds(t *testing.T) {
	intRef := scalarRef(dialect.BuiltinInt)
	cases := []ir.HeaderDecl{
		{Kind: ir.HeaderTuple, Name: "T", Payload: &ir.TupleHeaderPayload{Fields: []ir.Field{{Name: "x", Type: &intRef}}}},
		{Kind: ir.HeaderComponent, Name: "C", Payload: &ir.ComponentHeaderPayload{Modifier: "bridging", Fields: []ir.Field{{Name: "x", Type: &intRef}}}},
		{Kind: ir.HeaderEnum, Name: "E", Payload: &ir.EnumHeaderPayload{Members: []ir.EnumMemberIR{{Name: "A"}}}},
		{Kind: ir.HeaderDefine, Name: "D", Payload: &ir.DefineHeaderPayload{Domain: &intRef}},
		{Kind: ir.HeaderFuncPoint, Name: "Callback", Payload: &ir.FuncPointHeaderPayload{Func: &ir.FuncTypeRef{Sig: ir.FuncSig{}}}},
		{Kind: ir.HeaderFunc, Name: "Clamp", Payload: &ir.FuncHeaderPayload{Func: &ir.Func{Name: "Clamp"}}},
		{Kind: ir.HeaderEvent, Name: "Ready", Payload: &ir.EventHeaderPayload{Params: []ir.Param{{Name: "n", Type: intRef}}}},
		{Kind: ir.HeaderDeclareGraph, Name: "G", Payload: &ir.DeclareGraphHeaderPayload{Graph: &ir.Graph{Name: "G"}}},
		{Kind: ir.HeaderAlias, Name: "NumberLike", Payload: &ir.AliasHeaderPayload{Type: ir.TypeRef{Class: ir.TypeAlias,
			Payload: &ir.AliasPayload{Op: ir.AliasOr, Alternatives: []ir.TypeRef{intRef}}}}},
	}
	wantPayload := map[ir.HeaderKind]func(ir.HeaderPayload) bool{
		ir.HeaderTuple:        func(p ir.HeaderPayload) bool { _, ok := p.(*ir.TupleHeaderPayload); return ok },
		ir.HeaderComponent:    func(p ir.HeaderPayload) bool { _, ok := p.(*ir.ComponentHeaderPayload); return ok },
		ir.HeaderEnum:         func(p ir.HeaderPayload) bool { _, ok := p.(*ir.EnumHeaderPayload); return ok },
		ir.HeaderDefine:       func(p ir.HeaderPayload) bool { _, ok := p.(*ir.DefineHeaderPayload); return ok },
		ir.HeaderFuncPoint:    func(p ir.HeaderPayload) bool { _, ok := p.(*ir.FuncPointHeaderPayload); return ok },
		ir.HeaderFunc:         func(p ir.HeaderPayload) bool { _, ok := p.(*ir.FuncHeaderPayload); return ok },
		ir.HeaderEvent:        func(p ir.HeaderPayload) bool { _, ok := p.(*ir.EventHeaderPayload); return ok },
		ir.HeaderDeclareGraph: func(p ir.HeaderPayload) bool { _, ok := p.(*ir.DeclareGraphHeaderPayload); return ok },
		ir.HeaderAlias:        func(p ir.HeaderPayload) bool { _, ok := p.(*ir.AliasHeaderPayload); return ok },
	}
	for _, h := range cases {
		check, ok := wantPayload[h.Kind]
		if !ok {
			t.Fatalf("test missing payload expectation for kind %v", h.Kind)
		}
		if !check(h.Payload) {
			t.Fatalf("header %s kind=%v payload=%T mismatch", h.Name, h.Kind, h.Payload)
		}
	}
}

// T5: Expr carries the sealed sema Ref verbatim (lower copies,
// never re-resolves). The zero Ref is the "not yet resolved"
// state, never a valid outcome.
func TestExprRefSlotCarriesSemaRef(t *testing.T) {
	if (ir.Expr{}).Ref.Validate() {
		t.Fatalf("zero Expr.Ref must not Validate")
	}
	target := sema.SymbolID{
		Module: sema.Module{Origin: sema.OriginProject, Path: "project/Types.fcc"},
		Kind:   sema.KindEnum, Name: "ScoreRank",
	}
	e := ir.Expr{
		Kind: ir.ExprIdent,
		Ref:  sema.NewTypeNameRef(target, contract.Span{StartLine: 1}),
	}
	if e.Ref.Kind != sema.RefTypeName || !e.Ref.Validate() {
		t.Fatalf("Expr.Ref = %+v", e.Ref)
	}
}
