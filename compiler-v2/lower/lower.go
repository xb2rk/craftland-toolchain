package lower

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"craftland/compiler-v2/ast"
	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/diag"
	"craftland/compiler-v2/dialect"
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
	// localRefs/fieldRefs retain full structured declared types
	// (generic args included) so collection element types survive
	// lowering; localTypes alone only keeps the bare family name.
	localRefs  map[string]sema.TypeRef
	fieldRefs  map[string]sema.TypeRef
	nextSlot   ir.SlotID
	fields     map[string]ir.SlotID
	funcs      map[string]ir.SlotID
	imports    CallIndex
	carriers   *sema.CarrierRegistry
	scopeStack []map[string]ir.SlotID
	scopeBases []ir.SlotID
	scopeRec   []ir.Scope
	callMode   ir.CallMode
	callPrefix string
	// funcSpans/funcReturns resolve local call targets within the
	// current graph file (declaration span + result type ID).
	funcSpans   map[string]string
	funcReturns map[string]ir.TypeID
	curGraph    string
	curResult   string
	debug       bool
}

// pushScope opens a lexical block scope and begins recording its locals.
func (l *lowerer) pushScope() {
	l.scopeStack = append(l.scopeStack, map[string]ir.SlotID{})
	l.scopeBases = append(l.scopeBases, l.nextSlot)
	l.scopeRec = append(l.scopeRec, ir.Scope{BaseSlot: l.nextSlot})
}

// popScope closes the current block scope and restores the slot
// counter to the scope base, so sibling scopes reuse slot numbers.
// The recorded scope list (scopeRec) is append-only for IR output.
func (l *lowerer) popScope() {
	if len(l.scopeStack) > 0 {
		l.nextSlot = l.scopeBases[len(l.scopeBases)-1]
		l.scopeBases = l.scopeBases[:len(l.scopeBases)-1]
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
	case ir.ValueCollectionRead:
		if v.CollectionRead != nil {
			return v.CollectionRead.ElemType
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
		} else if sel, ok := sema.ArithmeticSelector(op); ok &&
			(l.valueTypeName(left) == "int64" || l.valueTypeName(right) == "int64") {
			// Compound assignments admit int64 arithmetic through
			// the setter path (V1 allowInt64); synthesize the same
			// arithmetic wire shape here.
			bv.Opcode = "OpArithmetic"
			bv.Selector = sel
			bv.Type = l.typeID("int64")
		} else {
			// Unresolvable operator: fail closed here instead of
			// letting emit fall back to a legacy table silently.
			// Hand-built IR in emit tests (carriers == nil) is the
			// only remaining legacy-table consumer.
			_ = l.diags.AddRulePhase(contract.RuleUncompilableValue, contract.PhaseEmit, contract.Span{}, "unresolved binary operator")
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
	return LowerWithIndex(f, bf, sourceName, src, nil, nil, false)
}

// LowerWithIndex additionally resolves cross-graph calls via the project's
// CallIndex (import alias -> graph ID / target func span / return type).
// In debug mode release log calls are retained; otherwise statement-
// position LogInfo/LogWarning/LogError/Assert calls are omitted
// (V1 omitReleaseCall).
func LowerWithIndex(f *ast.File, bf *sema.BoundFile, sourceName string, src []byte, imports CallIndex, lookup *dialect.Lookup, debug bool) (*ir.Program, []contract.Diagnostic) {
	c := &diag.Collector{}
	prog := &ir.Program{}
	if f == nil || bf == nil {
		_ = c.AddRulePhase(contract.RuleNotSupportFeature, contract.PhaseEmit, contract.Span{}, " lower: nil file or bound file")
		return prog, c.Sorted()
	}
	var carriers *sema.CarrierRegistry
	if bf.Witness.Registry != nil {
		carriers = sema.NewCarrierRegistry(lookup, bf.Witness.Registry.Mirror)
	}
	l := &lowerer{
		bf: bf, spanFn: SpanFunc(sourceName, src), diags: c,
		local: map[string]ir.SlotID{}, localTypes: map[string]string{},
		localRefs: map[string]sema.TypeRef{}, fieldRefs: map[string]sema.TypeRef{},
		fields: map[string]ir.SlotID{}, funcs: map[string]ir.SlotID{}, imports: imports,
		funcSpans: map[string]string{}, funcReturns: map[string]ir.TypeID{},
		carriers: carriers, debug: debug,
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
	if name == "" {
		return 0
	}
	return ir.TypeID(l.bf.TypeIDFor(name))
}

var releaseLogNames = map[string]bool{
	"LogInfo": true, "LogWarning": true, "LogError": true, "Assert": true,
}

// isReleaseLogCall reports whether a statement-position call is a
// release-stripped StdLibrary log/assert call (V1 omitReleaseCall).
func (l *lowerer) isReleaseLogCall(e ast.Expr) bool {
	if l.debug {
		return false
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	name, qualifier := "", ""
	switch c := call.Callee.(type) {
	case *ast.IdentExpr:
		name = c.Name
	case *ast.MemberExpr:
		name = c.Name
		qualifier = exprName(c.Target)
	default:
		return false
	}
	if !releaseLogNames[name] {
		return false
	}
	if qualifier == "" {
		if _, isLocal := l.funcs[name]; isLocal {
			return false
		}
	} else if qualifier != "StdLibrary" {
		return false
	}
	reg := l.registry()
	if reg == nil || reg.Mirror == nil {
		return false
	}
	_, ok = reg.Mirror.APIsByFile["StdLibrary.fcc"][name]
	return ok
}

// signatureOf finds a registry call signature by owner (preferred)
// or by unique name across owners (deterministic owner order).
func (l *lowerer) signatureOf(owner, name string) *sema.CallSignature {
	reg := l.registry()
	if reg == nil {
		return nil
	}
	if owner != "" {
		if byName, ok := reg.Calls[owner]; ok {
			if sig, ok := byName[name]; ok {
				s := sig
				return &s
			}
		}
	}
	owners := make([]string, 0, len(reg.Calls))
	for o := range reg.Calls {
		owners = append(owners, o)
	}
	sort.Strings(owners)
	for _, o := range owners {
		if sig, ok := reg.Calls[o][name]; ok {
			s := sig
			return &s
		}
	}
	return nil
}

// builtinCall resolves a mirror API ID and signature for a builtin
// call, qualified (`Math.Log`) or bare (`Log`). The mirror is the
// authority for IDs; the registry signature supplies the result type.
func (l *lowerer) builtinCall(name, qualifier string) (uint64, *sema.CallSignature) {
	reg := l.registry()
	if reg == nil || reg.Mirror == nil {
		return 0, nil
	}
	var files []string
	if qualifier != "" {
		files = append(files, qualifier+".fcc")
	}
	for f := range reg.Mirror.APIsByFile {
		if f != qualifier+".fcc" {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	for _, f := range files {
		if id := reg.Mirror.APIsByFile[f][name]; id != 0 {
			return id, l.signatureOf(strings.TrimSuffix(f, ".fcc"), name)
		}
	}
	return 0, nil
}

func (l *lowerer) signatureReturnType(sig *sema.CallSignature) ir.TypeID {
	if sig == nil || sig.Result == nil {
		return 0
	}
	key := sig.Result.Name
	if len(sig.Result.Args) > 0 {
		key = sema.TypeSpellingOf(*sig.Result)
	}
	if ti, ok := l.bf.Types[key]; ok {
		return ir.TypeID(ti.ID)
	}
	return l.typeID(sig.Result.Name)
}

func (l *lowerer) lowerGraph(g *ast.GraphDecl, sourceName string) ir.Graph {
	base := strings.TrimSuffix(filepath.Base(sourceName), filepath.Ext(sourceName))
	out := ir.Graph{
		ID: ir.GraphID(l.typeID(g.Name)), Name: g.Name, SourceName: filepath.Base(sourceName),
		Span: l.spanFn(g.Span),
	}
	_ = base
	l.fieldRefs = map[string]sema.TypeRef{}
	// Field and function slots are assigned in declaration order (G-024, G-036).
	var fieldSlot, funcSlot ir.SlotID
	for _, m := range g.Decls {
		switch m.(type) {
		case *ast.FieldDecl:
			fd := m.(*ast.FieldDecl)
			l.fields[fd.Name] = fieldSlot
			l.fieldRefs[fd.Name] = l.resolveASTType(fd.Type)
			fieldSlot++
		case *ast.FuncDecl:
			fd := m.(*ast.FuncDecl)
			l.funcs[fd.Name] = funcSlot
			l.funcSpans[fd.Name] = l.spanFn(firstSpan(fd.NameSpan, fd.Span))
			if fd.Result != nil {
				key := fd.Result.Name
				if len(fd.Result.Args) > 0 {
					key = sema.TypeSpellingOf(*fd.Result)
				}
				l.funcReturns[fd.Name] = l.typeID(key)
			}
			funcSlot++
		case *ast.EventDecl:
			l.funcs[m.(*ast.EventDecl).Name] = funcSlot
			funcSlot++
		}
	}
	l.curGraph = g.Name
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
		// Field defaults are unboxed even for int64 (stock VarDef
		// evidence S012; V1 assembly defaultValueMsg note). Boxing
		// applies to local operands only.
		v := l.lowerExpr(f.Init)
		out.Init = &v
	}
	return out
}

// boxInt64 marks an integer literal value for boxed int64 encoding
// when the declared target type is int64 (stock literal operands
// carry the expected carrier; V1 bindAfterType).
func boxInt64(val ir.Value, typeName string) ir.Value {
	if typeName == "int64" && val.Kind == ir.ValueInt {
		val.Boxed = true
	}
	return val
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
	prevResult := l.curResult
	l.curResult = ""
	defer func() { l.curResult = prevResult }()
	if fn.Result != nil {
		l.curResult = typeNameOf(*fn.Result)
		out.ReturnType = l.typeID(fn.Result.Name)
	}
	// 0-based local index space: parameters first, then locals (G-024..G-038).
	l.local = map[string]ir.SlotID{}
	l.localTypes = map[string]string{}
	l.localRefs = map[string]sema.TypeRef{}
	l.scopeStack = nil
	l.scopeBases = nil
	l.scopeRec = nil
	l.nextSlot = 0
	l.pushScope()
	for _, p := range fn.Params {
		slot := l.nextSlot
		l.nextSlot++
		l.declareLocal(p.Name, slot)
		l.localTypes[p.Name] = typeNameOf(p.Type)
		l.localRefs[p.Name] = l.resolveASTType(p.Type)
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
	l.scopeBases = nil
	l.scopeRec = nil
	return out
}

func (l *lowerer) lowerEvent(e *ast.EventDecl) ir.Func {
	fn := ast.FuncDecl{Name: e.Name, Params: e.Params, Body: e.Body, Span: e.Span}
	out := l.lowerFunc(&fn)
	out.IsEvent = true
	out.EventID = l.bf.Symbols["event\x00"+e.Name]
	if out.EventID == 0 && e.QualifiedOwner != "" {
		out.EventID = l.bf.Symbols["event\x00"+e.QualifiedOwner+"\x00"+e.Name]
	}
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
		// Alias-typed locals box their own allocated alias ID in
		// stock type-info operands (Uses.fcg MyInt evidence), not
		// the folded target ID.
		return l.bf.TypeIDFor(name)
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
				l.localRefs[v.Name] = l.resolveASTType(*v.Type)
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
				if v.Type != nil {
					val = boxInt64(val, typeNameOf(*v.Type))
				}
				li.Init = &val
				if v.Type == nil {
					l.localTypes[v.Name] = l.valueTypeName(val)
					if ref, ok := l.declaredTypeRefOf(v.Init); ok {
						l.localRefs[v.Name] = ref
					}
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
				// Indexed assignments lower target/index once, then
				// either write directly (plain/capture-free compound)
				// or capture the current element into a temp slot,
				// fold the compound op over the temp, and write the
				// temp back (V1 bindIndexedUpdate).
				isMap, elemType, elemRef, hasElem, readName, readID, writeName, writeID := l.collectionMeta(idx)
				tv := l.lowerExpr(idx.Target)
				iv := l.lowerExpr(idx.Index)
				cr := ir.CollectionReadValue{
					Target: tv, Index: iv, IsMap: isMap, ElemType: elemType,
					ReadName: readName, ReadID: readID, WriteName: writeName, WriteID: writeID,
				}
				val := l.lowerExpr(v.Value)
				op := assignBinaryOp(v.Op)
				astOp, astOpOK := assignASTBinaryOp(v.Op)
				if v.Op != ast.AssignSet && astOpOK && !(l.isCheapAddressExpr(idx.Target) && l.isCheapAddressExpr(idx.Index)) {
					base := ir.SlotID(0)
					if len(l.scopeBases) > 0 {
						base = l.scopeBases[len(l.scopeBases)-1]
					}
					tempSlot := l.nextSlot
					l.nextSlot++
					declSpan := l.spanFn(v.Span) + fmt.Sprintf(":$modify:%d", int(tempSlot-base))
					tempName := fmt.Sprintf("$modify:%d", int(tempSlot-base))
					l.declareLocal(tempName, tempSlot)
					if elemType != "" {
						l.localTypes[tempName] = elemType
					}
					if hasElem {
						l.localRefs[tempName] = elemRef
					}
					init := ir.Value{Kind: ir.ValueCollectionRead, CollectionRead: &cr, Span: l.spanFn(v.Span)}
					storageID := uint64(0)
					if elemType != "" {
						storageID = l.storageTypeIDOf(&ast.TypeRef{Name: elemType}, nil)
					}
					out = append(out, &ir.LocalDeclInstr{
						InstrBase: ir.NewInstr(ir.InstrLocalDecl),
						Slot:      tempSlot, Name: tempName,
						Type: l.typeID(elemType), TypeName: elemType,
						StorageID: storageID, Init: &init, Span: declSpan,
					})
					readBack := ir.Value{Kind: ir.ValueNameRef, RefSlot: tempSlot, RefName: tempName, Span: l.spanFn(v.Span)}
					val = l.binaryValue(astOp, readBack, val, l.spanFn(v.Span))
					out = append(out, &ir.IndexedAssignInstr{
						InstrBase: ir.NewInstr(ir.InstrIndexedAssign),
						Target:    cr,
						Value:     val, Op: 0, Span: l.spanFn(v.Span),
					})
					continue
				}
				out = append(out, &ir.IndexedAssignInstr{
					InstrBase: ir.NewInstr(ir.InstrIndexedAssign),
					Target:    cr,
					Value:     val, Op: op, Span: l.spanFn(v.Span),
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
			} else {
				targetType := l.localTypes[exprName(v.Target)]
				if ref, ok := l.fieldRefs[exprName(v.Target)]; ok {
					targetType = resolvedRefName(ref)
				} else if ref, ok := l.localRefs[exprName(v.Target)]; ok {
					targetType = resolvedRefName(ref)
				}
				val = boxInt64(val, targetType)
			}
			out = append(out, &ir.AssignInstr{
				InstrBase: ir.NewInstr(ir.InstrAssign), Target: slot, Value: val, Span: l.spanFn(v.Span),
			})
		case *ast.ReturnStmt:
			ri := &ir.ReturnInstr{InstrBase: ir.NewInstr(ir.InstrReturn), Span: l.spanFn(v.Span)}
			if v.Value != nil {
				val := l.lowerExpr(*v.Value)
				val = boxInt64(val, l.curResult)
				ri.Value = &val
				ri.Source = ir.ReturnValue
			}
			out = append(out, ri)
		case *ast.CallModeStmt:
			if v.Call != nil && l.isReleaseLogCall(v.Call) {
				continue
			}
			if v.Call != nil {
				prev := l.callMode
				prevPrefix := l.callPrefix
				switch v.Mode {
				case ast.CallStart:
					l.callMode = ir.CallStart
				case ast.CallWait:
					l.callMode = ir.CallWait
				default:
					l.callMode = ir.CallNormal
				}
				l.callPrefix = l.spanFn(v.Span)
				val := l.lowerExpr(v.Call)
				l.callMode = prev
				l.callPrefix = prevPrefix
				out = append(out, &ir.ExprInstr{InstrBase: ir.NewInstr(ir.InstrExpr), Value: val, Span: l.spanFn(v.Span)})
			}
		case *ast.ExprStmt:
			if l.isReleaseLogCall(v.Expr) {
				continue
			}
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
			var iterRef sema.TypeRef
			var iterOK bool
			if v.Iter != nil {
				iterRef, iterOK = l.declaredTypeRefOf(v.Iter)
			}
			keyRef, elemRef, collOK := sema.TypeRef{Name: "int"}, sema.TypeRef{Name: "object"}, false
			if iterOK {
				keyRef, elemRef, collOK = l.collectionParts(iterRef)
			}
			prevKeyType, hadKeyType := l.localTypes[v.Key]
			prevKeyRef, hadKeyRef := l.localRefs[v.Key]
			prevValType, hadValType := l.localTypes[v.Value]
			prevValRef, hadValRef := l.localRefs[v.Value]
			l.pushScope()
			if v.Key != "" && v.Key != "_" {
				fi.KeySlot = l.nextSlot
				l.declareLocal(v.Key, l.nextSlot)
				l.nextSlot++
				if collOK {
					l.localTypes[v.Key] = resolvedRefName(keyRef)
					l.localRefs[v.Key] = keyRef
				} else {
					l.localTypes[v.Key] = "int"
					l.localRefs[v.Key] = sema.TypeRef{Name: "int"}
				}
			}
			if v.Value != "" && v.Value != "_" {
				fi.ValueSlot = l.nextSlot
				l.declareLocal(v.Value, l.nextSlot)
				l.nextSlot++
				if collOK {
					l.localTypes[v.Value] = resolvedRefName(elemRef)
					l.localRefs[v.Value] = elemRef
				} else {
					l.localTypes[v.Value] = "object"
				}
			}
			if v.Iter != nil {
				fi.Iter = l.lowerExpr(v.Iter)
			}
			if v.Body != nil {
				fi.Body = l.lowerStmts(v.Body.Stmts)
			}
			l.popScope()
			restoreType := func(m map[string]string, name, value string, had bool) {
				if name == "" || name == "_" {
					return
				}
				if had {
					m[name] = value
				} else {
					delete(m, name)
				}
			}
			restoreType(l.localTypes, v.Key, prevKeyType, hadKeyType)
			restoreType(l.localTypes, v.Value, prevValType, hadValType)
			restoreRef := func(name string, value sema.TypeRef, had bool) {
				if name == "" || name == "_" {
					return
				}
				if had {
					l.localRefs[name] = value
				} else {
					delete(l.localRefs, name)
				}
			}
			restoreRef(v.Key, prevKeyRef, hadKeyRef)
			restoreRef(v.Value, prevValRef, hadValRef)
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

// resolveASTType converts a declared AST type to the structured
// resolved form via the project registry when available.
func (l *lowerer) resolveASTType(t ast.TypeRef) sema.TypeRef {
	if reg := l.registry(); reg != nil {
		return reg.ParseTypeRef(t, l.carriers)
	}
	if t.Func != nil {
		return sema.TypeRef{Name: "func"}
	}
	out := sema.TypeRef{Name: t.Name}
	if len(t.Args) > 0 {
		out.Family = t.Name
		for _, a := range t.Args {
			out.Args = append(out.Args, l.resolveASTType(a))
		}
	}
	return out
}

// resolvedRefName is the carrier-facing name of a resolved type:
// collections collapse to their bare family (matching typeNameOf's
// contract for localTypes), scalars keep their declared name.
func resolvedRefName(t sema.TypeRef) string {
	if t.Func != nil {
		return "func"
	}
	if t.Family != "" {
		return t.Family
	}
	if t.Name != "" {
		if i := strings.Index(t.Name, "<"); i >= 0 {
			return t.Name[:i]
		}
		return t.Name
	}
	return t.Carrier
}

func memberOwnerName(t sema.TypeRef) string {
	if t.EntityComponent != "" {
		return t.EntityComponent
	}
	if t.Family == "entity" && len(t.Args) > 0 {
		return resolvedRefName(t.Args[0])
	}
	return resolvedRefName(t)
}

// collectionParts splits a resolved List/Map type into key/element
// refs, following alias chains through the bound type table and
// registry declarations.
func (l *lowerer) collectionParts(t sema.TypeRef) (key, elem sema.TypeRef, ok bool) {
	for depth := 0; depth < 8; depth++ {
		fam := t.Family
		if fam == "" {
			if t.Name == "List" || strings.HasPrefix(t.Name, "List<") {
				fam = "List"
			} else if t.Name == "Map" || strings.HasPrefix(t.Name, "Map<") {
				fam = "Map"
			}
		}
		switch fam {
		case "List":
			if len(t.Args) > 0 {
				return sema.TypeRef{Name: "int"}, t.Args[0], true
			}
		case "Map":
			if len(t.Args) > 1 {
				return t.Args[0], t.Args[1], true
			}
		}
		nextName := t.AliasOf
		if nextName == "" {
			nextName = t.Name
		}
		if nextName == "" {
			return sema.TypeRef{}, sema.TypeRef{}, false
		}
		var next *sema.TypeRef
		if ti, exists := l.bf.Types[nextName]; exists {
			if ti.Kind == sema.DeclAlias || ti.Kind == sema.DeclDefine {
				if reg := l.registry(); reg != nil {
					for _, ref := range reg.Decls[nextName] {
						if ref.Type.Name != "" || len(ref.Type.Args) > 0 {
							r := l.resolveASTType(ref.Type)
							next = &r
							break
						}
					}
				}
			}
			if next == nil && ti.Ref != nil && ti.Ref.Name != nextName {
				next = ti.Ref
			}
		}
		if next == nil {
			return sema.TypeRef{}, sema.TypeRef{}, false
		}
		t = *next
	}
	return sema.TypeRef{}, sema.TypeRef{}, false
}

func (l *lowerer) collectionElementTypeName(t sema.TypeRef) string {
	_, elem, ok := l.collectionParts(t)
	if !ok {
		return ""
	}
	return l.collectionFamilyName(elem)
}

// collectionFamilyName names a resolved type for carrier lookups,
// collapsing generic spellings to their family wrapper when the
// carrier registry only knows bare names.
func (l *lowerer) collectionFamilyName(t sema.TypeRef) string {
	name := resolvedRefName(t)
	if _, ok := l.bf.Types[name]; ok {
		return name
	}
	if name == "List" || name == "Map" {
		return name
	}
	return name
}

// declaredTypeRefOf resolves the structured declared type of an
// expression from lexical bindings (params/locals/fields) and
// registry property types. It never lowers the expression.
func (l *lowerer) declaredTypeRefOf(e ast.Expr) (sema.TypeRef, bool) {
	switch t := e.(type) {
	case *ast.IdentExpr:
		if ref, ok := l.localRefs[t.Name]; ok {
			return ref, true
		}
		if ref, ok := l.fieldRefs[t.Name]; ok {
			return ref, true
		}
		if ti, ok := l.bf.Types[t.Name]; ok {
			if ti.Ref != nil {
				return *ti.Ref, true
			}
			return sema.TypeRef{Name: ti.Name, Carrier: ti.Storage}, true
		}
	case *ast.MemberExpr:
		ownerRef, ok := l.declaredTypeRefOf(t.Target)
		if !ok {
			return sema.TypeRef{}, false
		}
		owner := memberOwnerName(ownerRef)
		if reg := l.registry(); reg != nil {
			if pr, found := reg.PropertyType(owner, t.Name); found {
				return l.resolveASTType(pr.Type), true
			}
		}
	case *ast.IndexExpr:
		baseRef, ok := l.declaredTypeRefOf(t.Target)
		if !ok {
			return sema.TypeRef{}, false
		}
		_, elem, isColl := l.collectionParts(baseRef)
		return elem, isColl
	case *ast.CompositeExpr:
		return l.resolveASTType(t.Type), true
	case *ast.GenericExpr:
		baseName := ""
		if id, ok := t.Base.(*ast.IdentExpr); ok {
			baseName = id.Name
		}
		return l.resolveASTType(ast.TypeRef{Name: baseName, Args: t.Args}), true
	case *ast.CastExpr:
		return l.resolveASTType(t.Type), true
	case *ast.VectorLitExpr:
		return sema.TypeRef{Name: t.Kind}, true
	case *ast.SelfEntityExpr:
		if t.Type.Name != "" || len(t.Type.Args) > 0 {
			return l.resolveASTType(t.Type), true
		}
		return sema.TypeRef{Name: "entity", Family: "entity"}, true
	case *ast.GlobalEntityExpr:
		if t.Type.Name != "" || len(t.Type.Args) > 0 {
			return l.resolveASTType(t.Type), true
		}
		return sema.TypeRef{Name: "entity", Family: "entity"}, true
	}
	return sema.TypeRef{}, false
}

// collectionMeta resolves collection ABI facts (family, element
// type, mirror read/write APIs) from the structured declared type
// of the index target, without lowering any expression.
func (l *lowerer) collectionMeta(idx *ast.IndexExpr) (isMap bool, elemType string, elemRef sema.TypeRef, hasElem bool, readName string, readID uint64, writeName string, writeID uint64) {
	staticName := l.staticTypeName(idx.Target)
	if ti, ok := l.bf.Types[staticName]; ok && ti.Ref != nil && ti.Ref.Family == "Map" {
		isMap = true
	}
	// typeNameOf drops generic args, so a Map param surfaces as the
	// bare family name "Map" (likewise "List" on the default path).
	if staticName == "Map" || strings.HasPrefix(staticName, "Map<") {
		isMap = true
	}
	if declaredRef, hasDeclared := l.declaredTypeRefOf(idx.Target); hasDeclared {
		if fam := resolvedRefName(declaredRef); fam == "Map" {
			isMap = true
		}
		if name := l.collectionElementTypeName(declaredRef); name != "" {
			elemType = name
			_, elem, ok := l.collectionParts(declaredRef)
			elemRef, hasElem = elem, ok
		}
	}
	if reg := l.registry(); reg != nil && reg.Mirror != nil {
		file := "List.fcc"
		readName, writeName = "ListGetElement", "ListSetElement"
		if isMap {
			file = "Map.fcc"
			readName, writeName = "MapGetValue", "MapSetElement"
		}
		if apis := reg.Mirror.APIsByFile[file]; apis != nil {
			readID = apis[readName]
			writeID = apis[writeName]
		}
	}
	return isMap, elemType, elemRef, hasElem, readName, readID, writeName, writeID
}

func (l *lowerer) collectionReadOf(idx *ast.IndexExpr) ir.CollectionReadValue {
	isMap, elemType, _, _, readName, readID, writeName, writeID := l.collectionMeta(idx)
	cr := ir.CollectionReadValue{
		Target: l.lowerExpr(idx.Target), Index: l.lowerExpr(idx.Index), IsMap: isMap,
		ElemType: elemType, ReadName: readName, ReadID: readID, WriteName: writeName, WriteID: writeID,
	}
	return cr
}

// isCheapAddressExpr reports whether an index address expression is
// a literal/enum/nil form that needs no temp capture for indexed
// compound updates (V1 bindIndexedUpdate condition).
func (l *lowerer) isCheapAddressExpr(e ast.Expr) bool {
	switch t := e.(type) {
	case *ast.LitExpr:
		return true
	case *ast.IdentLiteralValueExpr:
		return true
	case *ast.MemberExpr:
		owner := l.staticTypeName(t.Target)
		if ti, ok := l.bf.Types[owner]; ok && ti.Kind == sema.DeclEnum {
			return true
		}
		if reg := l.registry(); reg != nil {
			if _, found := reg.EnumValue(owner, t.Name); found {
				return true
			}
		}
	case *ast.UnaryExpr:
		return l.isCheapAddressExpr(t.Operand)
	}
	return false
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
		if v.Op == ast.UnPos {
			return l.lowerExpr(v.Operand)
		}
		op := ir.UnNeg
		if v.Op == ast.UnNot {
			op = ir.UnNot
		} else if v.Op == ast.UnBitNot {
			op = ir.UnBitNot
		}
		// Stock folds unary minus on numeric literals; non-literals
		// desugar to (-1) * x at bind (V1 bindOperator), so the wire
		// never carries a unary-minus caller.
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
			return l.binaryValue(ast.BinMul, ir.Value{Kind: ir.ValueInt, Int: -1, Span: span}, x, span)
		}
		return ir.Value{Kind: ir.ValueUnary, Unary: &ir.UnaryValue{Op: op, X: l.lowerExpr(v.Operand)}, Span: span}
	case *ast.CallExpr:
		target := ir.CallTarget{Name: exprName(v.Callee), Span: span}
		var receiver *ir.Value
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
		var sig *sema.CallSignature
		if target.Kind == 0 && target.Name != "" {
			if slot, ok := l.funcs[target.Name]; ok {
				target.Kind, target.FuncSlot = ir.CallLocal, slot
				target.Span = l.funcSpans[target.Name]
				target.ReturnType = l.funcReturns[target.Name]
				sig = l.signatureOf(l.curGraph, target.Name)
			} else if id, sig2 := l.builtinCall(target.Name, ""); id != 0 {
				target.Kind, target.BuiltinID, sig = ir.CallBuiltin, id, sig2
				target.ReturnType = l.signatureReturnType(sig)
			}
		}
		if target.Kind == 0 {
			if mem, ok := v.Callee.(*ast.MemberExpr); ok {
				qualifier := exprName(mem.Target)
				if id, sig2 := l.builtinCall(mem.Name, qualifier); id != 0 {
					target = ir.CallTarget{
						Kind: ir.CallBuiltin, Name: mem.Name, BuiltinID: id,
						ReturnType: l.signatureReturnType(sig2),
					}
					sig = sig2
				}
			}
		}
		if target.Kind == 0 {
			// Indirect call through a function-typed value.
			rv := l.lowerExpr(v.Callee)
			receiver = &rv
			target.Kind = ir.CallIndirect
			target.Name = "Func"
			if tn := l.valueTypeName(rv); tn != "" {
				if ti, ok := l.bf.Types[tn]; ok && ti.Func != nil {
					target.Name = tn
					if ti.Func.Result.Name != "" {
						target.ReturnType = l.typeID(ti.Func.Result.Name)
					}
				}
			}
		}
		args := make([]ir.Value, 0, len(v.Args))
		var outs []ir.OutArg
		for i, a := range v.Args {
			if out, ok := a.(*ast.OutArgExpr); ok {
				slot := l.nextSlot
				l.nextSlot++
				l.declareLocal(out.Name, slot)
				if sig != nil && i < len(sig.Params) {
					pt := sig.Params[i].Type
					l.localTypes[out.Name] = typeNameOf(pt)
					l.localRefs[out.Name] = l.resolveASTType(pt)
				}
				outSpan := out.NameSpan
				if outSpan.Start == 0 && outSpan.End == 0 {
					outSpan = out.Span
				}
				outs = append(outs, ir.OutArg{Name: out.Name, Slot: slot, Index: i, Span: l.spanFn(outSpan)})
				continue
			}
			args = append(args, l.lowerExpr(a))
		}
		return ir.Value{Kind: ir.ValueCall, Call: &ir.CallValue{
			Target: target, Args: args, Outs: outs, Mode: l.callMode,
			Receiver: receiver, PrefixSpan: l.callPrefix,
		}, Span: span}
	case *ast.MemberExpr:
		return l.lowerMember(v, span)
	case *ast.IdentLiteralValueExpr:
		return l.lowerIdentLiteral(v, span)
	case *ast.CompositeExpr:
		if v.Kind == ast.CompositeMap || len(v.MapEntries) > 0 {
			ml := &ir.MapLitValue{}
			for _, me := range v.MapEntries {
				ml.Keys = append(ml.Keys, l.lowerExpr(me.Key))
				ml.Values = append(ml.Values, l.lowerExpr(me.Value))
			}
			return ir.Value{Kind: ir.ValueMapLit, MapLit: ml, Span: span}
		}
		val := ir.Value{Kind: ir.ValueComposite, Span: span}
		for _, it := range v.Items {
			val.Children = append(val.Children, l.lowerExpr(it))
		}
		for _, e := range v.Entries {
			val.Children = append(val.Children, l.lowerExpr(e.Value))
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
