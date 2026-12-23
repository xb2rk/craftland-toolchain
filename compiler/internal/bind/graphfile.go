package bind

// Phase 3 slice 3: graph (.fcg) emitter, canonical-equivalent level.
//
// Shape transcribed from stock dumps (TestPhase3DumpGraph):
//   - Graph{1: registrationID, 2: Rules, 3: Variables, 4: Functions,
//     5: Name, 6: declare}
//   - Variables: fieldDecls of the graph, in source order;
//     VarDef{1: "<display>:<line>:<col>" of the field name,
//     2: name, 3: typeID, 4: VarValue default}
//   - Functions: funcDecls; FuncCaller{1: "<display>:<line>:<col>" of the
//     func name token, 2: name, 3: 1011 (func-def caller type),
//     4: [params VarValue{1:IsList=1, 2: param position strings}],
//     5: subcaller statements, 8: DefParamInfos, 9: returnType|-1}
//   - Rules: eventDecls; Rule{1: eventTypeID, 2: FuncCaller like functions
//     but Type=1011 and no params field unless params exist}
//   - Statements lower to FuncCaller trees:
//     assignment to graph field -> Invoke SetSelfGraphProperty (2013)
//       Params: [fieldPosString, valueCaller, IntValue(0)]  (stock shape
//       for literal RHS the value slot is a raw VarValue, for param RHS a
//       GetLocalVarByIndex caller, for field RHS a GetSelfGraphProperty)
//     local var decl -> Invoke DefLocalVar (2004)
//       Params: [posString, valueCaller, Int64Value index]
//     return -> Invoke ProcessCtlReturn (1006), no params (value form
//       appears as a preceding expression statement in stock dumps and
//       is emitted by the expression statement path)
//     if -> Invoke ProcessCtlIf (1001): params [condFuncValue],
//       subcallers = [CodeBlock(then)]; else branch appends another
//       CodeBlock subcaller. Extra param {4:1} appears when an else
//       exists in some dumps; canonical comparator treats ProcessCtlIf
//       params beyond the condition as noise to be verified per-case.
//     bare call -> Invoke <name> with FuncCaller Type resolved from
//       the builtin/project API tables; local graph funcs use 1014,
//       builtin APIs use their BuiltinSymbol API ID when known.
//     expressions: binary op -> Invoke <OpName> caller wrapping operand
//       callers (Compare=1060, Arithmetic=1061, Not=1065, Minus via Sub
//       wrapping for the unary-minus literal case handled in literals).
//   - syntax.Param/local reads -> Invoke GetLocalVarByIndex (95):
//       params [IntValue(index), StringValue(paramPos)]
//   - Field reads -> Invoke GetSelfGraphProperty (2014):
//       params [fieldPosString] tutor verified from census name;
//       exact param shape confirmed against canon in tests.
//
// Unsupported operations generate diagnostics. The corpus report can
// inspect partial messages. The disk writer rejects incomplete emission.

import (
	"fmt"

	"craftland/compiler/internal/alloc"
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

func (c *GraphCtx) fieldPos(name string) (string, *syntax.Member) {
	fi := c.Idx.Files[c.File]
	if fi == nil {
		return "", nil
	}
	for di := range fi.Decls {
		d := &fi.Decls[di]
		if d.Kind != "graph" {
			continue
		}
		for mi := range d.Members {
			m := &d.Members[mi]
			if m.Kind == "field" && m.Name == name {
				return fmt.Sprintf("%s:%d:%d", c.Display, m.Line, m.Col), m
			}
		}
	}
	return "", nil
}

// typeID mirrors emit.go resolveTypeText but as a method on GraphCtx.
func (c *GraphCtx) typeID(text string) uint64 {
	return c.typeIDAt(c.File, text)
}

func (c *GraphCtx) numberTypeID() uint64 {
	if c.BS != nil {
		if id := c.BS.TypesByName["Number"]; id != 0 {
			return id
		}
	}
	return c.typeID("Number")
}

func (c *GraphCtx) typeIDFor(file string, t syntax.SourceType) uint64 {
	if t.File == "" {
		t.File = file
	}
	return c.typeIDOfSourceAt(file, t)
}

func (c *GraphCtx) typeIDAt(file, text string) uint64 {
	return c.typeIDOfSourceAt(file, syntax.SourceType{Text: text, File: file})
}

// Graph variables, function signatures and local slots erase the collection
// shape on the wire while the source binder retains the key/element types.
// storageTypeIDFor is the syntax.SourceType-carrying storage projection:
// inline function types and collections are recognized from the
// parsed node when present, with text only as fallback.
func (c *GraphCtx) storageTypeIDFor(file string, t syntax.SourceType) uint64 {
	if t.File == "" {
		t.File = file
	}
	file, typ := t.File, t.Text
	if typ == "nil" {
		// An inferred nil local keeps the nil type node's ID (-2) as its
		// storage type in stock (audit E-021).
		return RetSub
	}
	if _, ok := c.visibleDeclAt(file, "alias", typ); ok {
		return carrier.PinObject
	}
	if _, ok := c.functionSignature(t); ok {
		return c.BS.TypesByName["FuncPoint"]
	}
	if propID := c.BS.TypesByName["Property"]; propID != 0 {
		if id, ok := c.namedTypeID(file, typ); ok && id == propID {
			// Storage carrier for Property is int64, derived from
			// the pinned mirror instead of the bare constant.
			if carrier := c.BS.TypesByName["int64"]; carrier != 0 {
				return carrier
			}
			return carrier.PinInt64
		}
	}
	if id, _ := c.projectEnumType(file, typ); id != 0 {
		return id
	}
	if id := c.builtinEnumStorage(file, typ); id != 0 {
		return id
	}
	if id := c.Alloc.ElementStorage(typ); id != 0 {
		return id
	}
	if e := c.Editor; e != nil {
		if base := e.EnumBases[typ]; base != "" {
			if id := c.typeIDOfSourceAt(file, syntax.SourceType{Text: base, File: file}); id != 0 {
				return id
			}
		}
		if id := e.EnumStorage[typ]; id != 0 {
			return id
		}
	}
	family, _, _, collection := t.Collection()
	if !collection {
		if _, tuple := c.tupleDeclarationAt(file, typ); tuple {
			family = "List"
		}
	}
	if abi, ok := CollectionAPIs[family]; ok {
		return c.typeIDOfSourceAt(file, syntax.SourceType{Text: abi.Erased, File: file})
	}
	return c.typeIDFor(file, t)
}

// bindGraphFile resolves names, scopes and declaration facts for one .fcg
// file. It never lowers wire messages and never allocates derived type IDs,
// so the symbol phase can run every binding before IDs are frozen.
func BindGraphFile(fi *syntax.FileIndex, root *syntax.Node, al *alloc.Allocator, editor *loader.EditorSnapshot, bs *loader.BuiltinSymbol, idx *Index) *BoundGraph {
	var gd *syntax.Decl
	for i := range fi.Decls {
		if fi.Decls[i].Kind == "graph" {
			gd = &fi.Decls[i]
			break
		}
	}
	if gd == nil {
		return nil
	}
	platform := gd.Platform
	if platform == "" {
		platform = "server"
	}
	c := &GraphCtx{Alloc: al, Editor: editor, BS: bs, Idx: idx, Opcodes: idx.opcodes(), Carriers: idx.Carriers, Unresolved: map[string]bool{}, Facts: alloc.NewFacts(),
		UsedDerived: map[string]alloc.DerivedType{},
		File:        fi.Path, Display: displayPath(fi.Path), Owner: gd.Name, Platform: platform,
		FieldTypes: make(map[fieldTypeKey]syntax.SourceType)}
	bg := &BoundGraph{File: fi.Path, Decl: gd, Platform: platform, Facts: c.Facts, Unresolved: c.Unresolved,
		Derived: c.UsedDerived}
	GID, err := CandidateGraphID(fi.Path, editor)
	if err != nil {
		c.unres(err.Error())
		bg.Invalid = true
		return bg
	}
	bg.GID = GID
	if gd.IsStatic {
		c.Anonymous = &anonymousTable{graph: GID}
		for _, member := range gd.Members {
			if member.Kind == "func" {
				c.Anonymous.base++
			}
		}
	}
	decl := findChild(findChild(root, syntax.KindGraphFile), syntax.KindGraphDecl)
	bg.Fields = c.bindGraphFields(decl)
	// Functions and rules: walk the tree to find funcDecl/eventDecl nodes
	// in source order (index Members loses body subtrees, so re-walk root).
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.KindFuncDecl:
			if fc := c.bindNamedFunction(n); fc != nil {
				bg.Functions = append(bg.Functions, fc)
			}
			return
		case syntax.KindEventDecl:
			if r := c.bindEventRule(n); r != nil {
				bg.Listeners = append(bg.Listeners, r)
			}
			return
		case syntax.KindCodeBlock:
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	// find graphDecl subtree first
	walk(decl)
	if c.Anonymous != nil {
		bg.Functions = append(bg.Functions, c.Anonymous.funcs...)
	}
	return bg
}

// lowerGraphFile builds the Graph Msg for a previously bound .fcg file.
// The allocator is frozen at this point: lowering only reads type IDs and
// writes facts into the file-local table.
func LowerGraphFile(bg *BoundGraph, al *alloc.Allocator, editor *loader.EditorSnapshot, bs *loader.BuiltinSymbol, idx *Index) *wire.Msg {
	if bg == nil || bg.Invalid {
		return nil
	}
	c := &GraphCtx{Alloc: al, Editor: editor, BS: bs, Idx: idx, Opcodes: idx.opcodes(), Carriers: idx.Carriers, Unresolved: bg.Unresolved, Facts: bg.Facts,
		UsedDerived:  bg.Derived,
		TypeOperands: bg.TypeOperands,
		File:         bg.File, Display: displayPath(bg.File), Owner: bg.Decl.Name, Platform: bg.Platform}
	g := &wire.Msg{V: map[int][]any{
		wire.GraphFieldID:   wire.S1(bg.GID),
		wire.GraphFieldName: wire.S1(bg.Decl.Name),
		6:                   wire.V64(graphDeclareValue(bg.Decl)),
	}}
	vars := c.lowerGraphFields(bg.Fields)
	if len(vars) > 0 {
		g.V[wire.GraphFieldVariables] = wire.MsgsToAny(vars)
	}
	if len(bg.Functions) > 0 {
		funcs := make([]*wire.Msg, 0, len(bg.Functions))
		for _, f := range bg.Functions {
			funcs = append(funcs, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldFunctions] = wire.MsgsToAny(funcs)
	}
	if len(bg.Listeners) > 0 {
		rules := make([]*wire.Msg, 0, len(bg.Listeners))
		for _, f := range bg.Listeners {
			rules = append(rules, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldRules] = wire.MsgsToAny(rules)
	}
	return g
}

func (c *GraphCtx) bindGraphFields(decl *syntax.Node) []BoundGraphField {
	elements := findChild(findChild(decl, syntax.KindGraphBlock), syntax.KindGraphElementList)
	var fields []BoundGraphField
	seenFields := map[string]bool{}
	for _, prop := range findChildren(elements, syntax.KindPropertyDecl) {
		field := findChild(prop, syntax.KindFieldDecl)
		m := syntax.MemberFromField(field)
		init := findChild(field, syntax.KindOperand)
		if init == nil {
			init = findChild(field, syntax.KindIdentLiteralValue)
		}
		f := BoundGraphField{Name: m.Name, Typ: m.TypeText, TypSource: syntax.TypeAt(m.TypeNode, c.File),
			Pos: fmt.Sprintf("%s:%d:%d", c.Display, m.Line, m.Col)}
		if seenFields[m.Name] {
			c.unres("duplicate graph field:" + m.Name + ":" + f.Pos)
		}
		seenFields[m.Name] = true
		if init != nil {
			f.HasInit = true
			op, ok := c.bindExpectedType(init, syntax.TypeAt(m.TypeNode, c.File))
			f.Bound, f.Value = ok, op
			if ok && f.Typ == "" {
				f.Typ = op.Typ
				f.TypSource = op.Source
			}
			f.Compatible = ok && !op.IsNil && c.assignmentCompatible(f.Typ, op)
		}
		fields = append(fields, f)
	}
	return fields
}

func (c *GraphCtx) lowerGraphFields(fields []BoundGraphField) []*wire.Msg {
	var vars []*wire.Msg
	for _, f := range fields {
		var value *wire.Msg
		if !f.HasInit {
			value = c.scalarDefault(f.Typ)
		} else {
			if operand := f.initialOperand(); operand != nil {
				value = c.LowerOperand(*operand)
			}
			if !f.Bound || (value == nil && !f.Value.IsNil) {
				c.unres("graph-default:" + f.Name)
			}
		}
		vd := wire.NewMsg(map[int][]any{
			wire.VarDefFieldID: wire.S1(f.Pos), wire.VarDefFieldName: wire.S1(f.Name),
		})
		if f.StorageID != 0 {
			vd.V[wire.VarDefFieldTypeID] = wire.V64(f.StorageID)
		}
		if value != nil {
			vd.V[wire.VarDefFieldValue] = wire.Sub(value)
		}
		vars = append(vars, vd)
	}
	return vars
}

func (c *GraphCtx) bindNamedFunction(fd *syntax.Node) *irpkg.FunctionIR {
	h := findChild(fd, syntax.KindFuncHeaderDecl)
	if h == nil {
		return nil
	}
	name := identOf(findChild(h, syntax.KindQualifiedIdent))
	nameTok := tokAt(findChild(h, syntax.KindQualifiedIdent))
	return c.bindFunction(h, name, c.pos(nameTok), findChild(fd, syntax.KindCodeBlock), 0)
}

func (c *GraphCtx) bindFunction(h *syntax.Node, name, pos string, body *syntax.Node, firstSlot int) *irpkg.FunctionIR {
	sig := findChild(h, syntax.KindSignature)
	params := syntax.ParamsOf(sig)
	result := syntax.TypeAt(findChild(findChild(sig, syntax.KindResult), syntax.KindDomainType), c.File)
	f := &irpkg.FunctionIR{Name: name, Pos: pos, Result: result, Params: params}
	f.Body = c.bindFunctionBody(f, body, firstSlot, firstTok(h) != nil && firstTok(h).Tok == "async")
	if result.Text != "" && !blockHasReturn(f.Body) {
		c.unres("missing-return:" + pos)
	}
	return f
}

func blockHasReturn(block irpkg.Block) bool {
	for _, stmt := range block {
		if stmt.Result != nil {
			return true
		}
		if stmt.Control != nil {
			if blockHasReturn(stmt.Control.Body) {
				return true
			}
			for _, arm := range stmt.Control.Arms {
				if blockHasReturn(arm.Body) {
					return true
				}
			}
		}
	}
	return false
}

func (c *GraphCtx) bindEventRule(ed *syntax.Node) *irpkg.FunctionIR {
	hdr := findChild(ed, syntax.KindEventListenHeaderDecl)
	if hdr == nil {
		hdr = findChild(ed, syntax.KindEventHeaderDecl)
	}
	if hdr == nil {
		return nil
	}
	qs := findChildren(hdr, syntax.KindQualifiedIdent)
	if len(qs) == 0 {
		return nil
	}
	name := identOf(qs[len(qs)-1])
	nameTok := tokAt(qs[len(qs)-1])
	owner := ""
	if len(qs) > 1 {
		owner = identOf(qs[0])
	}
	params := syntax.MemberFromEvent(ed).Params
	evType, known := c.listenerID(owner, name, params)
	if !known {
		c.unres("event-type:" + name)
		return nil
	}
	f := &irpkg.FunctionIR{Name: name, Pos: c.pos(nameTok), Result: syntax.SourceType{File: c.File}, Params: params, EventID: &evType}
	f.Body = c.bindFunctionBody(f, findChild(ed, syntax.KindCodeBlock), 0, true)
	return f
}

func (c *GraphCtx) bindFunctionBody(f *irpkg.FunctionIR, body *syntax.Node, firstSlot int, async bool) irpkg.Block {
	binder := *c
	binder.Scope, binder.NextSlot = irpkg.NewScope(nil), firstSlot
	// loopDepth is inherited from the definition site: stock accepts
	// break/continue inside an anonymous function defined in a loop.
	binder.AsyncContext, binder.ReturnSource = async, f.Result
	for _, p := range f.Params {
		pos := fmt.Sprintf("%s:%d:%d", binder.Display, p.Line, p.Col)
		binder.declareTypedSlot(p.Name, syntax.SourceType{Text: p.Type, File: binder.File, Node: p.TypeNode}, pos)
	}
	return binder.bindBlockFrom(body, firstSlot)
}

func (c *GraphCtx) bindLocal(lv *syntax.Node) *irpkg.LocalIR {
	name := identOf(findChild(lv, syntax.KindQualifiedIdent))
	nameTok := tokAt(findChild(lv, syntax.KindQualifiedIdent))
	pos := c.pos(nameTok)
	expected := syntax.TypeAt(findChild(lv, syntax.KindDomainType), c.File)
	ir := &irpkg.LocalIR{Pos: pos, Type: expected}
	valid := true
	var anonymousHeader, anonymousBody *syntax.Node
	if ex := findChild(lv, syntax.KindExpression); ex != nil {
		if op, ok := c.bindExpectedType(ex, expected); ok &&
			(expected.Text == "" || c.assignmentCompatibleAt(expected.File, expected.Text, op)) {
			if ir.Type.Text == "" {
				ir.Type = op.Source
				ir.Type.Text = op.Typ
			}
			ir.Value = op
			c.commitOutputs(op)
		} else {
			c.unres("local-value:" + pos)
			valid = false
		}
	} else if anon := findChild(lv, syntax.KindAnonFuncDecl); anon != nil {
		header := findChild(anon, syntax.KindAnonFuncHeaderDecl)
		body := findChild(anon, syntax.KindCodeBlock)
		actual := syntax.TypeAt(header, c.File)
		if ir.Type.Text == "" {
			ir.Type = actual
		}
		if c.Anonymous == nil || header == nil || body == nil || !c.sameFunctionType(ir.Type, actual) {
			c.unres("def-local-anonfunc:" + pos)
			valid = false
		} else {
			anonymousHeader, anonymousBody = header, body
		}
	} else {
		ir.Value = irpkg.TypedOperand{Typ: expected.Text, Source: expected, DefaultValue: true}
	}
	c.declareTypedSlot(name, ir.Type, pos)
	if anonymousHeader != nil {
		fn := c.bindAnonymous(anonymousHeader, anonymousBody)
		ir.Value = irpkg.TypedOperand{Typ: ir.Type.Text, Source: ir.Type, FunctionValue: &fn}
	}
	if ir.Type.Text == "" {
		c.unres("local-type:" + pos)
		valid = false
	}
	if !valid {
		return nil
	}
	return ir
}

func (c *GraphCtx) lowerLocal(ir irpkg.LocalIR) *wire.Msg {
	value := c.LowerOperand(ir.Value)
	if value == nil {
		c.unres("local-encoding:" + ir.Pos)
		return nil
	}
	typeOperand := boxedTypeOrInt64(ir.StorageID)
	declaration := ir.Declaration
	if declaration == "" {
		declaration = ir.Pos
	}
	return statementCaller(ir.Pos, "Invoke DefLocalVar", c.Opcodes.DefLocalVar, []*wire.Msg{wire.VarValueString(declaration), value, typeOperand}, nil)
}

// Scalar defaults use the same carrier in named fields and local slots
// (carrier registry, D-050). Missing reference defaults are represented
// separately by each storage site.
func (c *GraphCtx) localDefault(file, typ string) *wire.Msg {
	if value := c.scalarDefault(typ); value != nil {
		return value
	}
	if !c.isKnownType(file, typ) {
		return nil
	}
	return wire.NewMsg(map[int][]any{})
}

func (c *GraphCtx) bindAssignmentStatement(vm *syntax.Node) *irpkg.AssignmentIR {
	kids := vm.Children
	if len(kids) < 3 {
		c.unres("assignment-syntax")
		return nil
	}
	return c.bindAssignment(kids[0], kids[len(kids)-1], kids[1].Tok, false)
}

func (c *GraphCtx) bindAssignment(lhs, rhs *syntax.Node, assignment string, unitStep bool) *irpkg.AssignmentIR {
	ir := &irpkg.AssignmentIR{Pos: c.pos(tokAt(lhs)), Assignment: assignment}
	typ := syntax.SourceType{File: c.File}
	var address []irpkg.TypedOperand
	var vector *irpkg.VectorAxisIR
	if index, ok := c.bindCollectionRead(lhs); ok {
		typ, ir.Index = index.Source, &index
		typ.Text = index.Typ
		address = []irpkg.TypedOperand{index.Base, index.Key}
	} else if field, ok := c.bindGraphField(lhs); ok {
		typ, ir.Field = field.Source, &field
		if field.Receiver != nil {
			address = []irpkg.TypedOperand{*field.Receiver}
		}
	} else if property, ok := c.bindProperty(lhs); ok {
		if property.ReadOnly {
			c.unres("Error_Readonly:" + property.Component + "." + property.Member + ":" + ir.Pos)
			return nil
		}
		mode, allowed := propertyAssignmentMode(property.Source.Text, assignment, c.Opcodes)
		if property.Source.Text == "string" && assignment == "+=" && !unitStep {
			// Rewritten to an explicit StrConcat below (stock
			// StrConcatHeaderDecl), so no setter mode is needed.
			allowed, mode = true, 0
		}
		if !allowed {
			c.unres("replication-assignment:" + assignment + ":" + property.Component + "." + property.Member)
			return nil
		}
		typ, ir.Property, ir.PropertyMode = property.Source, &property, mode
		address = []irpkg.TypedOperand{property.Receiver}
	} else if axis, ok := c.bindVectorAddress(lhs); ok {
		typ.Text, vector = "float", &axis
		address = []irpkg.TypedOperand{axis.Base}
	} else if target, ok := c.value(bareValueName(lhs)); ok {
		typ, ir.Symbol = target.Source, &target
		typ.Text = target.Typ
	}
	value := irpkg.TypedOperand{Typ: "int", Literal: "1"}
	if !unitStep {
		var ok bool
		value, ok = c.bindAfterType(address, rhs, typ)
		if !ok {
			c.unres("assignment-value:" + ir.Pos)
			return nil
		}
	}
	if ir.Property != nil && !c.assignmentCompatibleAt(typ.File, typ.Text, value) {
		c.unres("replication-value:" + ir.Property.Component + "." + ir.Property.Member)
		return nil
	}
	if vector != nil {
		ir.Call = c.bindVectorWrite(*vector, value, ir.Pos, assignment)
		if ir.Call == nil {
			return nil
		}
	} else if ir.Index == nil && ir.Field == nil && ir.Property == nil && ir.Symbol == nil {
		c.unres("assignment-target:" + ir.Pos)
		return nil
	}
	c.commitOutputs(address...)
	ir.Value = value
	if assignment == "+=" && !unitStep {
		var current *irpkg.TypedOperand
		switch {
		case ir.Symbol != nil:
			current = &irpkg.TypedOperand{Typ: ir.Symbol.Typ, Source: ir.Symbol.Source, Symbol: *ir.Symbol, Position: ir.Pos}
		case ir.Property != nil:
			current = &irpkg.TypedOperand{Typ: ir.Property.Source.Text, Source: ir.Property.Source, Property: ir.Property, Position: ir.Pos}
		case ir.Field != nil:
			current = &irpkg.TypedOperand{Typ: ir.Field.Typ, Source: ir.Field.Source, GraphField: ir.Field, Position: ir.Pos}
		}
		if current != nil && current.Typ == "string" {
			if result, ok := c.bindBinaryOperator("+", ir.Pos, ir.Pos, *current, value); ok {
				ir.Value = result
				ir.Assignment = "="
				ir.PropertyMode = 0
			}
		}
	}
	if ir.Index != nil {
		if assignment != "=" && c.Editor != nil && c.Editor.Contract.IndexedUpdate {
			if !c.bindIndexedUpdate(ir) {
				return nil
			}
		} else if assignment != "=" || !c.assignmentCompatibleAt(typ.File, typ.Text, value) {
			c.unres("collection-write:" + ir.Pos + ":" + ir.Index.Family + ":" + typ.Text + assignment + value.Typ)
			return nil
		}
	}
	c.commitOutputs(value)
	return ir
}

// literalOnly returns the literal text when rhs is exactly a
// primaryExpr/basicLit (possibly parenthesised), else "".
func literalOnly(rhs *syntax.Node) string {
	if rhs == nil {
		return ""
	}
	if rhs.Kind == syntax.KindExpression {
		kids := rhs.Children
		if len(kids) == 1 {
			return literalOnly(kids[0])
		}
		if len(kids) >= 3 && kids[0].Tok == "(" && kids[len(kids)-1].Tok == ")" {
			for _, k := range kids {
				if k.Kind == syntax.KindExpression {
					return literalOnly(k)
				}
			}
		}
		return ""
	}
	if rhs.Kind == syntax.KindPrimaryExpr {
		return literalOnly(findChild(rhs, syntax.KindOperand))
	}
	if rhs.Kind == syntax.KindOperand {
		if bl := findChild(rhs, syntax.KindBasicLit); bl != nil {
			return tokTextJoined(bl)
		}
	}
	return ""
}

func (c *GraphCtx) bindSelfModify(n *syntax.Node) *irpkg.AssignmentIR {
	if len(n.Children) != 2 {
		c.unres("unit-assignment-syntax")
		return nil
	}
	switch n.Children[1].Tok {
	case "++":
		return c.bindAssignment(n.Children[0], nil, "+=", true)
	case "--":
		return c.bindAssignment(n.Children[0], nil, "-=", true)
	}
	c.unres("unit-assignment-syntax")
	return nil
}

func (c *GraphCtx) bindReturn(n *syntax.Node) *irpkg.TypedOperand {
	expr := findChild(n, syntax.KindExpression)
	if (expr != nil) != (c.ReturnSource.Text != "") {
		c.unres("return-value:" + c.pos(tokAt(n)))
		return nil
	}
	if expr != nil {
		if bound, ok := c.bindExpectedType(expr, c.ReturnSource); ok {
			c.commitOutputs(bound)
			return &bound
		}
		c.unres("return-value:" + c.pos(tokAt(expr)))
		return nil
	}
	return &irpkg.TypedOperand{IsNil: true}
}

func lowerRead(pos string, value irpkg.ValueSymbol, opcodes OpcodeTable) *wire.Msg {
	if value.Kind == irpkg.LocalSlot {
		params := []*wire.Msg{wire.VarValueInt(int64(value.Slot)), wire.VarValueString(value.Position)}
		return wire.Caller(pos, "Invoke GetLocalVarByIndex", opcodes.GetLocalVarByIndex, params, nil)
	}
	return wire.Caller(pos, "Invoke GetSelfGraphProperty", opcodes.GetSelfGraphProperty, []*wire.Msg{wire.VarValueString(value.Position)}, nil)
}

func (c *GraphCtx) callTarget(lhs *syntax.Node) (callSyntax, bool) {
	if name := bareValueName(lhs); name != "" {
		if sym, found := c.value(name); found {
			point := irpkg.TypedOperand{Typ: sym.Typ, Source: sym.Source, Symbol: sym, Position: c.pos(tokAt(lhs))}
			return c.indirectCallTarget(point, lhs)
		}
		return callSyntax{name: name, position: c.pos(tokAt(lhs))}, true
	}
	if lhs != nil && lhs.Kind == syntax.KindExpression && len(lhs.Children) == 3 && lhs.Children[1].Tok == "." && lhs.Children[2].Kind == syntax.KindQualifiedIdent {
		if qualifier, receiver, ok := c.projectSelector(lhs.Children[0]); ok {
			return callSyntax{name: identOf(lhs.Children[2]), qualifier: qualifier, position: c.pos(tokAt(lhs.Children[2])), builtinPosition: c.pos(tokAt(lhs.Children[0])), receiver: receiver}, true
		}
	}
	toks := allChan0(lhs)
	if len(toks) == 3 && toks[1].Tok == "." {
		return callSyntax{name: toks[2].Tok, qualifier: toks[0].Tok, position: c.pos(toks[2]), builtinPosition: c.pos(toks[0])}, true
	}
	if point, ok := c.bindOperand(lhs); ok {
		return c.indirectCallTarget(point, lhs)
	}
	return callSyntax{}, false
}

func (c *GraphCtx) indirectCallTarget(point irpkg.TypedOperand, lhs *syntax.Node) (callSyntax, bool) {
	if _, ok := c.functionSignature(point.Source); !ok {
		return callSyntax{}, false
	}
	return callSyntax{position: c.pos(tokAt(lhs)), indirect: &point}, true
}

func bareValueName(n *syntax.Node) string {
	if q := tailIdent(n); q != nil && len(allChan0(n)) == 1 {
		return identOf(q)
	}
	return ""
}

func tailIdent(e *syntax.Node) *syntax.Node {
	if e == nil {
		return nil
	}
	if e.Kind == syntax.KindQualifiedIdent {
		return e
	}
	for i := len(e.Children) - 1; i >= 0; i-- {
		if t := tailIdent(e.Children[i]); t != nil {
			return t
		}
	}
	return nil
}

func collectCallArgs(s *callSyntax, rest []*syntax.Node) {
	for _, n := range rest {
		switch n.Kind {
		case syntax.KindExpression, syntax.KindOutVarArgExpr:
			s.args = append(s.args, n)
		}
	}
}
