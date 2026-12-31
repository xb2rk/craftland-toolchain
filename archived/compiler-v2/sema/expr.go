package sema

import (
	"strconv"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
)

func (b *binder) bindExpr(e ast.Expr) TypeInfo {
	if e == nil {
		return TypeInfo{}
	}
	switch v := e.(type) {
	case *ast.LitExpr:
		return TypeInfo{Name: b.carriers.LiteralKind(v), Storage: b.carriers.LiteralKind(v), Kind: DeclComponent, LiteralInt: v.Kind == ast.LitInt}
	case *ast.IdentExpr:
		if v.Name == "nil" {
			return TypeInfo{}
		}
		if ti, ok := b.lookup(v.Name); ok {
			return ti
		}
		if ti, ok := b.bf.Types[v.Name]; ok {
			return ti
		}
		if b.index.Events[v.Name] {
			return TypeInfo{Name: "EventID", Kind: DeclEvent, Storage: b.index.ScalarCarrier("EventID")}
		}
		if sig, ok := b.calls.SingleSignature(b.path, b.curGraph, v); ok {
			return TypeInfo{Name: v.Name, Kind: DeclFunc, Func: b.sigToFuncSig(sig)}
		}
		b.errorRule(v.Span, contract.RuleIdentifierUndefined, v.Name)
		return TypeInfo{}
	case *ast.BinaryExpr:
		l := b.bindExpr(v.Left)
		r := b.bindExpr(v.Right)
		boolType := b.bf.Types["bool"]
		switch v.Op {
		case ast.BinLogAnd, ast.BinLogOr:
			if l.Name != "bool" || r.Name != "bool" {
				b.errorRule(v.Span, contract.RuleNonBoolForLogic)
			}
			return boolType
		case ast.BinLt, ast.BinLe, ast.BinGt, ast.BinGe:
			if !b.canOrder(l) || !b.canOrder(r) {
				b.errorRule(v.Span, contract.RuleNonNumericForComparison, l.Name, r.Name)
			}
			return boolType
		case ast.BinEq, ast.BinNeq:
			return boolType
		}
		ln, rn := l.Name, r.Name
		if ln == "" {
			ln = l.Storage
		}
		if rn == "" {
			rn = r.Storage
		}
		if res, ok := b.carriers.OperatorABI(v.Op, ln, rn); ok {
			if ti, exists := b.bf.Types[res.Carrier]; exists && !res.Indirect {
				return ti
			}
			return TypeInfo{Name: res.Carrier, Storage: res.Carrier, Kind: DeclComponent}
		}
		if isBitwiseOp(v.Op) {
			b.errorRule(v.Span, contract.RuleUnknownArithmeticType, binaryOpSpelling(v.Op))
		} else {
			b.errorRule(v.Span, contract.RuleNonNumericForArithmetic)
		}
		return TypeInfo{}
	case *ast.UnaryExpr:
		operand := b.bindExpr(v.Operand)
		switch v.Op {
		case ast.UnNot:
			// Prefix ! is unchecked in stock (V1 operators.go binds it to
			// bool for any operand); &&/|| operands are checked in BinaryExpr.
			_ = operand
			return b.bf.Types["bool"]
		case ast.UnBitNot:
			if operand.Name != "int" {
				b.errorRule(v.Span, contract.RuleUnknownArithmeticType, "~")
			}
			return b.bf.Types["int"]
		default:
			if !isNumericTypeName(operand.Name) {
				b.errorRule(v.Span, contract.RuleNonNumericForArithmetic)
			}
			return operand
		}
	case *ast.CastExpr:
		target := b.resolveType(v.Type, v.Span)
		src := b.bindExpr(v.Value)
		b.checkCast(v, src, target)
		return target
	case *ast.MemberExpr:
		owner := b.bindExpr(v.Target)
		ownerName := declOwnerName(v.Target, owner)
		// Enum members resolve through bare and qualified targets alike
		// (Mode.Off and TypeDefs.Mode.Off, GRAMMAR §9.1 domainType).
		{
			enumName := ""
			switch t := v.Target.(type) {
			case *ast.IdentExpr:
				enumName = t.Name
			case *ast.MemberExpr:
				enumName = t.Name
			}
			if enumName != "" {
				if ev, found := b.index.EnumValue(enumName, v.Name); found {
					_ = b.bf.Facts.AddElement(enumName, ev)
					base := b.index.EnumBases[enumName]
					if base == "" {
						base = b.index.ScalarCarrier(enumName)
					}
					return TypeInfo{Name: enumName, Kind: DeclEnum, Storage: base}
				}
			}
		}
		// Graph function accessed as a value (thisEntity<G>.Twice): func type.
		if sig, ok := b.index.Calls[ownerName][v.Name]; ok {
			return TypeInfo{Name: v.Name, Kind: DeclFunc, Func: b.sigToFuncSig(sig)}
		}
		// Vector axis read: X/Y/Z on a vector carrier yields float (V1 vector_expr.go:81).
		ownerType := owner.Name
		if ownerType == "" {
			ownerType = owner.Storage
		}
		if isAxis(v.Name) && (b.carriers.IsVectorCarrier(ownerType) || b.carriers.IsVectorCarrier(ownerName)) {
			return b.bf.Types["float"]
		}
		if propOwner := b.propertyOwner(ownerName); propOwner != "" {
			b.bf.Facts.Properties[propOwner+"."+v.Name] = true
			if pr, ok := b.index.PropertyType(propOwner, v.Name); ok {
				// Readonly builtin/editor properties read as Property-carrier
				// values only through static type access (Global.X, stock
				// S011); entity-view reads (globalEntity<Global>.X) stay typed.
				_, isStatic := v.Target.(*ast.IdentExpr)
				if isStatic && pr.ReadOnly && (pr.Origin == OriginMirror || pr.Origin == OriginEditorGen) {
					return TypeInfo{Name: "Property", Storage: "Property", Kind: DeclDerived}
				}
				name := typeSpelling(pr.Type)
				if ti, exists := b.bf.Types[name]; exists {
					return ti
				}
				return TypeInfo{Name: name, Storage: ScalarStorage(name)}
			}
		}
		return TypeInfo{}
	case *ast.CompositeExpr:
		ref := b.index.ParseTypeRef(v.Type, b.carriers)
		var firstItem, firstKey, firstVal TypeInfo
		for i, it := range v.Items {
			ti := b.bindExpr(it)
			if i == 0 {
				firstItem = ti
			}
			if ref.Family == "List" && len(ref.Args) == 1 {
				b.checkElement(ref.Args[0], ti, it.NodeSpan())
			}
		}
		for _, en := range v.Entries {
			ti := b.bindExpr(en.Value)
			b.checkNamedField(ref, en.Name, ti, en.Span)
		}
		for i, me := range v.MapEntries {
			kt := b.bindExpr(me.Key)
			vt := b.bindExpr(me.Value)
			if i == 0 {
				firstKey, firstVal = kt, vt
			}
			if ref.Family == "Map" && len(ref.Args) == 2 {
				b.checkElement(ref.Args[0], kt, me.Key.NodeSpan())
				b.checkElement(ref.Args[1], vt, me.Value.NodeSpan())
			}
		}
		if v.Type.Name == "" && len(v.Type.Args) == 0 && ref.Func == nil {
			// Bare composites infer List/Map from their first element in
			// value position (GRAMMAR §10.1/§11.3).
			if len(v.MapEntries) > 0 && firstKey.Name != "" {
				mref := TypeRef{Family: "Map", Args: []TypeRef{b.ts.refOf(firstKey), b.ts.refOf(firstVal)}}
				mref.Name = "Map<" + typeDisplayName(firstKey) + "," + typeDisplayName(firstVal) + ">"
				return TypeInfo{Name: mref.Name, Kind: DeclDerived, Ref: &mref}
			}
			if len(v.Items) > 0 && firstItem.Name != "" {
				lref := TypeRef{Family: "List", Args: []TypeRef{b.ts.refOf(firstItem)}}
				lref.Name = "List<" + typeDisplayName(firstItem) + ">"
				return TypeInfo{Name: lref.Name, Kind: DeclDerived, Ref: &lref}
			}
		}
		return b.resolveType(v.Type, v.Span)
	case *ast.CallExpr:
		// Bind value arguments first; out arguments are positional markers
		// resolved against the matched signature (GRAMMAR §6.5/§11.8).
		argTypes := make([]CallArg, len(v.Args))
		type pendingOut struct {
			argIndex int
			out      *ast.OutArgExpr
		}
		var pending []pendingOut
		for i, a := range v.Args {
			if out, ok := a.(*ast.OutArgExpr); ok {
				argTypes[i] = CallArg{IsOut: true, OutName: out.Name, Span: out.Span}
				pending = append(pending, pendingOut{argIndex: i, out: out})
				continue
			}
			ti := b.bindExpr(a)
			ca := CallArg{Type: b.ts.refOf(ti), Span: a.NodeSpan()}
			if mem, ok := a.(*ast.MemberExpr); ok {
				if _, isProp := b.index.PropertyType(ownerNameOf(mem.Target), mem.Name); isProp {
					ca.PropertyRef = true
				}
			}
			if comp, ok := a.(*ast.CompositeExpr); ok && len(comp.Items) == 0 && len(comp.Entries) == 0 && len(comp.MapEntries) == 0 && comp.Type.Name == "" && len(comp.Type.Args) == 0 {
				ca.EmptyComposite = true
			}
			argTypes[i] = ca
		}
		// Funcpoint-valued callees (parameters/fields/index results) have no
		// registry signature; match them directly against their FuncSig.
		// Graph-registered functions (DeclFunc) go through BindCall instead.
		var calleeTI TypeInfo
		hasFuncVal := false
		switch cal := v.Callee.(type) {
		case *ast.IndexExpr:
			calleeTI = b.bindExpr(cal)
			hasFuncVal = calleeTI.Func != nil
		case *ast.IdentExpr:
			// Local/parameter funcpoints live in inner scopes; graph-level
			// functions (base scope, DeclFunc) go through BindCall instead.
			for i := len(b.scopes) - 1; i >= 1 && !hasFuncVal; i-- {
				if ti, ok := b.scopes[i][cal.Name]; ok && ti.Func != nil {
					calleeTI = ti
					hasFuncVal = true
				}
			}
		}
		if hasFuncVal {
			ti := calleeTI
			{
				sig := CallSignature{Name: "funcvalue", Async: ti.Func.Async}
				for _, p := range ti.Func.Params {
					sig.Params = append(sig.Params, ParamRef{Name: p.Name, Type: typeRefToAST(p.Type), IsOut: p.IsOut, Default: p.Default})
				}
				if ti.Func.Result.Name != "" || ti.Func.Result.Func != nil {
					res := typeRefToAST(ti.Func.Result)
					sig.Result = &res
				}
				if okMatch, wantName, gotName := b.calls.MatchDetail(sig, argTypes, b.ts); !okMatch {
					b.errorRule(v.Span, contract.RuleAssignmentTypeNotMatch, wantName, gotName)
					b.callFailed = true
					return TypeInfo{}
				}
				for _, p := range pending {
					if p.argIndex < len(sig.Params) {
						b.scopes[len(b.scopes)-1][p.out.Name] = b.resolveType(sig.Params[p.argIndex].Type, p.out.Span)
					}
				}
				if ti.Func.Result.Func != nil {
					return TypeInfo{Name: "func", Kind: DeclDerived, Func: ti.Func.Result.Func}
				}
				if sig.Result != nil {
					ref := b.index.ParseTypeRef(*sig.Result, b.carriers)
					return TypeInfo{Name: ref.Name, Kind: DeclDerived, Func: ref.Func, Storage: ref.Carrier}
				}
				return TypeInfo{}
			}
		}
		sig, rule, ruleArgs, found := b.calls.BindCall(b.path, b.curGraph, v.Callee, argTypes, b.callMode, b.ts, b.curPlatform)
		if !found {
			// Unknown callee: preserve the historic undefined-identifier
			// diagnostic for plain identifiers; member calls on values stay
			// silent (method sets are G6 territory).
			if id, ok := v.Callee.(*ast.IdentExpr); ok {
				b.errorRule(id.Span, contract.RuleIdentifierUndefined, id.Name)
			}
			return TypeInfo{}
		}
		if rule != contract.RuleUnknown {
			b.errorRule(v.Span, rule, ruleArgs...)
			b.callFailed = true
			return TypeInfo{}
		}
		for _, p := range pending {
			if p.argIndex < len(sig.Params) {
				b.scopes[len(b.scopes)-1][p.out.Name] = b.resolveType(sig.Params[p.argIndex].Type, p.out.Span)
			}
		}
		return b.callResultType(sig, v.Span)
	case *ast.IndexExpr:
		coll := b.bindExpr(v.Target)
		b.bindExpr(v.Index)
		ref := b.ts.refOf(coll)
		if elem, ok := ref.ElementType(); ok {
			ti := elem.TypeInfoFromRef()
			if ti.Storage == "" {
				ti.Storage = b.index.ScalarCarrier(elem.Name)
			}
			if ti.Name != "" {
				if reg, exists := b.bf.Types[ti.Name]; exists && reg.Storage != "" {
					ti.Storage = reg.Storage
					ti.Kind = reg.Kind
				}
			}
			return ti
		}
		return TypeInfo{}
	case *ast.GenericExpr:
		return b.bindExpr(v.Base)
	case *ast.FuncLitExpr:
		sig := b.funcSigOf(v.Func)
		prevFunc, prevAsync := b.curFunc, b.curAsync
		b.curFunc, b.curAsync = "anonymous", v.Func.Async
		b.pushScope()
		for _, p := range v.Func.Params {
			b.scopes[len(b.scopes)-1][p.Name] = b.resolveType(p.Type, p.Span)
		}
		if v.Func.Body != nil {
			ret := TypeInfo{Name: sig.Result.Name, Func: sig.Result.Func}
			b.bindStmts(v.Func.Body.Stmts, ret)
		}
		b.popScope()
		b.curFunc, b.curAsync = prevFunc, prevAsync
		b.request("FuncSig", strconv.Itoa(len(v.Func.Params)))
		return TypeInfo{Name: "func", Kind: DeclDerived, Func: sig}
	case *ast.TypeofExpr:
		_ = b.resolveType(v.Type, v.Span)
		return TypeInfo{Name: "Type", Storage: "Type", Kind: DeclDerived}
	case *ast.SelfEntityExpr, *ast.GlobalEntityExpr:
		return TypeInfo{Name: "object", Kind: DeclComponent}
	case *ast.VectorLitExpr:
		for _, it := range v.Items {
			b.bindExpr(it)
		}
		return b.resolveType(ast.TypeRef{Name: v.Kind}, v.Span)
	case *ast.LocStringLitExpr:
		b.bindExpr(v.Key)
		b.bindExpr(v.Args)
		return TypeInfo{Name: "LocString", Kind: DeclComponent}
	case *ast.OutArgExpr:
		return TypeInfo{}
	case *ast.NamedFieldExpr:
		return b.bindExpr(v.Value)
	case *ast.MapEntryExpr:
		b.bindExpr(v.Key)
		return b.bindExpr(v.Value)
	case *ast.TupleExpr:
		for _, it := range v.Items {
			b.bindExpr(it)
		}
		return TypeInfo{}
	case *ast.IdentLiteralValueExpr:
		return b.resolveType(v.Type, v.Span)
	}
	return TypeInfo{}
}

// typeRefToAST converts a resolved TypeRef back to a structured AST type
// reference (for funcpoint-valued callees matched through CallTable).
func typeRefToAST(r TypeRef) ast.TypeRef {
	out := ast.TypeRef{Name: r.Name, AliasOp: r.AliasOp}
	if r.AliasOp != ast.AliasNone && len(r.Args) > 0 {
		out.Name = ""
		for _, a := range r.Args {
			out.Alternatives = append(out.Alternatives, typeRefToAST(a))
		}
		return out
	}
	for _, a := range r.Args {
		out.Args = append(out.Args, typeRefToAST(a))
	}
	if r.Func != nil {
		ft := &ast.FuncTypeRef{Async: r.Func.Async}
		for _, p := range r.Func.Params {
			ft.Params = append(ft.Params, ast.Param{Name: p.Name, Type: typeRefToAST(p.Type), IsOut: p.IsOut})
		}
		if r.Func.Result.Name != "" || r.Func.Result.Func != nil {
			res := typeRefToAST(r.Func.Result)
			ft.Result = &res
		}
		out.Func = ft
	}
	return out
}

// sigToFuncSig converts a resolved call signature to a function-point type.
func (b *binder) sigToFuncSig(sig CallSignature) *FuncSig {
	out := &FuncSig{Async: sig.Async}
	for _, p := range sig.Params {
		out.Params = append(out.Params, FuncParam{Name: p.Name, Type: b.index.ParseTypeRef(p.Type, b.carriers), IsOut: p.IsOut, Default: p.Default})
	}
	if sig.Result != nil {
		out.Result = b.index.ParseTypeRef(*sig.Result, b.carriers)
	}
	return out
}

// callResultType resolves the TypeInfo a successful call returns, preserving
// function-point results (Restore(...) -> func(x int) bool).
func (b *binder) callResultType(sig CallSignature, span contract.Span) TypeInfo {
	if sig.Result != nil && sig.Result.Func != nil {
		ref := b.index.ParseTypeRef(*sig.Result, b.carriers)
		return TypeInfo{Name: "func", Kind: DeclDerived, Func: ref.Func}
	}
	if sig.Result != nil {
		return b.resolveType(*sig.Result, span)
	}
	return TypeInfo{}
}

func isNumericTypeName(name string) bool {
	return numericCarrierNames[name]
}

func isBitwiseOp(op ast.BinaryOp) bool {
	switch op {
	case ast.BinAnd, ast.BinOr, ast.BinXor, ast.BinShl, ast.BinShr:
		return true
	}
	return false
}

func binaryOpSpelling(op ast.BinaryOp) string {
	switch op {
	case ast.BinAdd:
		return "+"
	case ast.BinSub:
		return "-"
	case ast.BinMul:
		return "*"
	case ast.BinDiv:
		return "/"
	case ast.BinMod:
		return "%"
	case ast.BinAnd:
		return "&"
	case ast.BinOr:
		return "|"
	case ast.BinXor:
		return "^"
	case ast.BinShl:
		return "<<"
	case ast.BinShr:
		return ">>"
	case ast.BinEq:
		return "=="
	case ast.BinNeq:
		return "!="
	case ast.BinLt:
		return "<"
	case ast.BinLe:
		return "<="
	case ast.BinGt:
		return ">"
	case ast.BinGe:
		return ">="
	case ast.BinLogAnd:
		return "&&"
	case ast.BinLogOr:
		return "||"
	}
	return "?"
}

// canOrder reports whether an operand may be ordered-compared (V1
// operators.go canOrder): numeric identity or numeric scalar carrier.
func (b *binder) canOrder(ti TypeInfo) bool {
	if ti.Name == "" {
		return true
	}
	if isNumericTypeName(ti.Name) {
		return true
	}
	return isNumericTypeName(b.index.ScalarCarrier(ti.Name))
}

func isBasicScalar(name string) bool {
	switch name {
	case "int", "int64", "float", "string", "bool", "Number", "BigFloat":
		return true
	}
	return false
}

func castOperandSpelling(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.MemberExpr:
		if id, ok := v.Target.(*ast.IdentExpr); ok {
			return id.Name + "." + v.Name
		}
		return v.Name
	case *ast.IdentExpr:
		return v.Name
	case *ast.LitExpr:
		return v.Text
	}
	return ""
}

// checkCast applies cast-specific rejects (GRAMMAR §8.6; OB56 V-02/V-03):
// enum-to-different-basic casts and tuple casts from non-object sources.
func (b *binder) checkCast(v *ast.CastExpr, src, target TypeInfo) {
	if b.index.HasEnum(src.Name) && isBasicScalar(target.Name) && target.Name != "string" {
		carrier := b.index.EnumBases[src.Name]
		if carrier == "" {
			carrier = b.index.ScalarCarrier(src.Name)
		}
		if carrier != "" && target.Name != carrier {
			b.errorRule(v.Span, contract.RuleAsTypeToDiffEnum, castOperandSpelling(v.Value)+"as"+target.Name)
			return
		}
	}
	isTuple := false
	for _, d := range b.index.Decls[target.Name] {
		if d.Kind == DeclTuple {
			isTuple = true
		}
	}
	if !isTuple {
		return
	}
	srcRef := b.ts.refOf(src)
	if src.Name == target.Name || src.Name == "object" {
		return
	}
	if srcRef.Family == "List" && len(srcRef.Args) == 1 && srcRef.Args[0].Name == "object" {
		return
	}
	b.errorRule(v.Span, contract.RuleTupleCastSourceInvalid, target.Name, src.Name)
}

// checkElement verifies one collection element against its declared element
// type; mismatches are generic-constraint failures (stock GenericMissmatch).
func (b *binder) checkElement(dst TypeRef, src TypeInfo, span contract.Span) {
	if src.Name == "" && src.Func == nil {
		return
	}
	srcRef := b.ts.refOf(src)
	if !b.ts.assignableRefs(dst, srcRef, AssignElement, map[string]bool{}) {
		b.errorRule(span, contract.RuleGenericMissmatch, dst.Name, src.Name)
	}
}

// checkNamedField verifies one named tuple/component field assignment.
func (b *binder) checkNamedField(ref TypeRef, field string, src TypeInfo, span contract.Span) {
	if ref.Name == "" {
		return
	}
	pr, ok := b.index.PropertyType(ref.Name, field)
	if !ok {
		b.errorRule(span, contract.RuleTupleFieldUndefined, field, ref.Name)
		return
	}
	if src.Name == "" && src.Func == nil {
		return
	}
	dstRef := b.index.ParseTypeRef(pr.Type, b.carriers)
	if !b.ts.assignableRefs(dstRef, b.ts.refOf(src), AssignField, map[string]bool{}) {
		b.errorRule(span, contract.RuleTupleFieldTypeMismatch, ref.Name, field, typeSpelling(pr.Type), src.Name)
	}
}

func isAxis(name string) bool { return name == "X" || name == "Y" || name == "Z" }

// declOwnerName resolves the owner/component/type name of a member target from
// the target's AST shape and its resolved carrier.
func declOwnerName(target ast.Expr, resolved TypeInfo) string {
	switch t := target.(type) {
	case *ast.IdentExpr:
		return t.Name
	case *ast.GenericExpr:
		if len(t.Args) > 0 {
			return t.Args[0].Name
		}
	case *ast.MemberExpr:
		return resolved.Name
	}
	return resolved.Name
}

func (b *binder) propertyOwner(name string) string {
	if name == "" {
		return ""
	}
	if _, ok := b.index.PropertyType(name, ""); !ok {
		for k := range b.index.Properties {
			if strings.HasPrefix(k, name+".") {
				return name
			}
		}
	}
	for i := len(b.scopes) - 1; i >= 0; i-- {
		if ti, ok := b.scopes[i][name]; ok && ti.Name != "" {
			return ti.Name
		}
	}
	if ti, ok := b.bf.Types[name]; ok && ti.Name != "" {
		return ti.Name
	}
	return name
}

func assignBinaryOp(op ast.AssignOp) ast.BinaryOp {
	switch op {
	case ast.AssignAdd:
		return ast.BinAdd
	case ast.AssignSub:
		return ast.BinSub
	case ast.AssignMul:
		return ast.BinMul
	case ast.AssignDiv:
		return ast.BinDiv
	case ast.AssignMod:
		return ast.BinMod
	case ast.AssignAnd:
		return ast.BinAnd
	case ast.AssignXor:
		return ast.BinXor
	case ast.AssignOr:
		return ast.BinOr
	case ast.AssignRShift:
		return ast.BinShr
	case ast.AssignLShift:
		return ast.BinShl
	}
	return 0
}
