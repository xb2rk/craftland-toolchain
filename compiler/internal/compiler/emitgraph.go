package compiler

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
	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

type graphCtx struct {
	alloc         *alloc.Allocator
	editor        *editorSnapshot
	bs            *loader.BuiltinSymbol
	idx           *ProjectIndex
	unresolved    map[string]bool
	facts         *alloc.Facts
	file          string // slash rel path
	display       string // "./Assets/..."
	owner         string // enclosing graph name
	platform      string // effective execution target of the graph
	scope         *irpkg.ValueScope
	nextSlot      int
	loopDepth     int
	asyncContext  bool
	returnSource  syntax.SourceType
	anonymous     *anonymousTable
	tupleDefaults map[*syntax.Decl]bool
	fieldTypes    map[fieldTypeKey]syntax.SourceType
	usedDerived   map[string]alloc.DerivedType
	typeOperands  map[*wire.Msg]uint64
}

func (c *graphCtx) unres(what string) {
	if c.unresolved == nil {
		c.unresolved = map[string]bool{}
	}
	c.unresolved[c.file+":"+what] = true
}

// graphFacts returns the per-file fact table. A lowering worker owns its
// own table; contexts built only for assembly probing fall back to the
// allocator's table so legacy behavior is unchanged.
func (c *graphCtx) graphFacts() *alloc.Facts {
	if c.facts != nil {
		return c.facts
	}
	if c.alloc == nil {
		return nil
	}
	return c.alloc.GraphFacts(c.file)
}

func (c *graphCtx) recordEnum(op irpkg.TypedOperand, unqualified bool) {
	if f := c.graphFacts(); f != nil {
		recordGraphEnum(f, op, unqualified)
	}
}

func (c *graphCtx) pos(t *syntax.Node) string {
	if t == nil {
		return c.display + ":1:1"
	}
	return fmt.Sprintf("%s:%d:%d", c.display, t.Line, t.Col)
}

func tokAt(n *syntax.Node) *syntax.Node {
	if n == nil {
		return nil
	}
	if n.Kind == syntax.KindNone {
		return n
	}
	for _, ch := range n.Children {
		if t := tokAt(ch); t != nil {
			return t
		}
	}
	return nil
}

func msg(fields map[int][]any) *wire.Msg { return &wire.Msg{V: fields} }
func v64(v uint64) []any                 { return []any{v} }
func s1(s string) []any                  { return []any{s} }
func sub(m *wire.Msg) []any {
	if m == nil {
		return nil
	}
	return []any{m}
}

func strVal(s string) *wire.Msg { return msg(map[int][]any{wire.VarValueFieldStringValue: s1(s)}) }
func intVal(n int64) *wire.Msg  { return msg(map[int][]any{wire.VarValueFieldIntValue: v64(uint64(n))}) }
func boolVal(b bool) *wire.Msg {
	v := uint64(0)
	if b {
		v = 1
	}
	return msg(map[int][]any{4: v64(v)})
}
func funcVal(caller *wire.Msg) *wire.Msg {
	return msg(map[int][]any{wire.VarValueFieldFuncValue: sub(caller)})
}
func listVal(items []*wire.Msg) *wire.Msg {
	m := msg(map[int][]any{1: v64(1)})
	if len(items) > 0 {
		m.V[wire.VarValueFieldListValue] = msgsToAny(items)
	}
	return m
}

// caller builds a FuncCaller Msg. params are VarValue messages; subs are
// nested FuncCallers (field 5).
func caller(idPos string, name string, typ uint64, params []*wire.Msg, subs []*wire.Msg) *wire.Msg {
	m := &wire.Msg{V: map[int][]any{
		wire.FuncCallerFieldID:   s1(idPos),
		wire.FuncCallerFieldName: s1(name),
		wire.FuncCallerFieldType: v64(typ),
	}}
	if len(params) > 0 {
		m.V[wire.FuncCallerFieldParams] = msgsToAny(params)
	}
	if len(subs) > 0 {
		m.V[wire.FuncCallerFieldSubCallerData] = msgsToAny(subs)
	}
	return m
}

// Opcode and sentinel constants live in opcodes.go.

// fieldByName returns the graph field syntax.Member with that name (for position).
func (c *graphCtx) fieldPos(name string) (string, *syntax.Member) {
	fi := c.idx.Files[c.file]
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
				return fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col), m
			}
		}
	}
	return "", nil
}

// typeID mirrors emit.go resolveTypeText but as a method on graphCtx.
func (c *graphCtx) typeID(text string) uint64 {
	return c.typeIDAt(c.file, text)
}

func (c *graphCtx) numberTypeID() uint64 {
	if c.bs != nil {
		if id := c.bs.TypesByName["Number"]; id != 0 {
			return id
		}
	}
	return c.typeID("Number")
}

func (c *graphCtx) typeIDFor(file string, t syntax.SourceType) uint64 {
	e := &emitCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file, usedDerived: c.usedDerived}
	if t.File == "" {
		t.File = file
	}
	id := e.typeIDOfSource(t)
	c.unresolved = e.unresolved
	return id
}

func (c *graphCtx) typeIDAt(file, text string) uint64 {
	e := &emitCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file, usedDerived: c.usedDerived}
	id := e.typeIDOf(text)
	c.unresolved = e.unresolved
	return id
}

// Graph variables, function signatures and local slots erase the collection
// shape on the wire while the source binder retains the key/element types.
// storageTypeIDFor is the syntax.SourceType-carrying storage projection:
// inline function types and collections are recognized from the
// parsed node when present, with text only as fallback.
func (c *graphCtx) storageTypeIDFor(file string, t syntax.SourceType) uint64 {
	if t.File == "" {
		t.File = file
	}
	file, typ := t.File, t.Text
	if typ == "nil" {
		// An inferred nil local keeps the nil type node's ID (-2) as its
		// storage type in stock (audit E-021).
		return retSub
	}
	if _, ok := c.visibleDeclAt(file, "alias", typ); ok {
		return scalarObject
	}
	if _, ok := c.functionSignature(t); ok {
		return c.bs.TypesByName["FuncPoint"]
	}
	if propID := c.bs.TypesByName["Property"]; propID != 0 {
		if id, ok := c.namedTypeID(file, typ); ok && id == propID {
			// Storage carrier for Property is int64, derived from
			// the pinned mirror instead of the bare constant.
			if carrier := c.bs.TypesByName["int64"]; carrier != 0 {
				return carrier
			}
			return scalarInt64
		}
	}
	if id, _ := c.projectEnumType(file, typ); id != 0 {
		return id
	}
	if id := c.builtinEnumStorage(file, typ); id != 0 {
		return id
	}
	if id := c.alloc.ElementStorage(typ); id != 0 {
		return id
	}
	if e := c.editor; e != nil {
		if base := e.enumBases[typ]; base != "" {
			resolver := emitCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file}
			if id := resolver.typeIDOfSource(syntax.SourceType{Text: base, File: file}); id != 0 {
				return id
			}
		}
		if id := e.enumStorage[typ]; id != 0 {
			return id
		}
	}
	family, _, _, collection := t.Collection()
	if !collection {
		if _, tuple := c.tupleDeclarationAt(file, typ); tuple {
			family = "List"
		}
	}
	if abi, ok := collectionAPIs[family]; ok {
		resolver := emitCtx{editor: c.editor, alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file}
		return resolver.typeIDOfSource(syntax.SourceType{Text: abi.erased, File: file})
	}
	return c.typeIDFor(file, t)
}

// bindGraphFile resolves names, scopes and declaration facts for one .fcg
// file. It never lowers wire messages and never allocates derived type IDs,
// so the symbol phase can run every binding before IDs are frozen.
func bindGraphFile(fi *syntax.FileIndex, root *syntax.Node, al *alloc.Allocator, editor *editorSnapshot, bs *loader.BuiltinSymbol, idx *ProjectIndex) *boundGraph {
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
	c := &graphCtx{alloc: al, editor: editor, bs: bs, idx: idx, unresolved: map[string]bool{}, facts: alloc.NewFacts(),
		usedDerived: map[string]alloc.DerivedType{},
		file:        fi.Path, display: displayPath(fi.Path), owner: gd.Name, platform: platform,
		fieldTypes: make(map[fieldTypeKey]syntax.SourceType)}
	bg := &boundGraph{file: fi.Path, decl: gd, platform: platform, facts: c.facts, unresolved: c.unresolved,
		derived: c.usedDerived}
	gid, err := candidateGraphID(fi.Path, editor)
	if err != nil {
		c.unres(err.Error())
		bg.invalid = true
		return bg
	}
	bg.gid = gid
	if gd.IsStatic {
		c.anonymous = &anonymousTable{graph: gid}
		for _, member := range gd.Members {
			if member.Kind == "func" {
				c.anonymous.base++
			}
		}
	}
	decl := findChild(findChild(root, syntax.KindGraphFile), syntax.KindGraphDecl)
	bg.fields = c.bindGraphFields(decl)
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
				bg.functions = append(bg.functions, fc)
			}
			return
		case syntax.KindEventDecl:
			if r := c.bindEventRule(n); r != nil {
				bg.listeners = append(bg.listeners, r)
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
	if c.anonymous != nil {
		bg.functions = append(bg.functions, c.anonymous.funcs...)
	}
	return bg
}

// lowerGraphFile builds the Graph Msg for a previously bound .fcg file.
// The allocator is frozen at this point: lowering only reads type IDs and
// writes facts into the file-local table.
func lowerGraphFile(bg *boundGraph, al *alloc.Allocator, editor *editorSnapshot, bs *loader.BuiltinSymbol, idx *ProjectIndex) *wire.Msg {
	if bg == nil || bg.invalid {
		return nil
	}
	c := &graphCtx{alloc: al, editor: editor, bs: bs, idx: idx, unresolved: bg.unresolved, facts: bg.facts,
		usedDerived:  bg.derived,
		typeOperands: bg.typeOperands,
		file:         bg.file, display: displayPath(bg.file), owner: bg.decl.Name, platform: bg.platform}
	g := &wire.Msg{V: map[int][]any{
		wire.GraphFieldID:   s1(bg.gid),
		wire.GraphFieldName: s1(bg.decl.Name),
		6:                   v64(graphDeclareValue(bg.decl)),
	}}
	vars := c.lowerGraphFields(bg.fields)
	if len(vars) > 0 {
		g.V[wire.GraphFieldVariables] = msgsToAny(vars)
	}
	if len(bg.functions) > 0 {
		funcs := make([]*wire.Msg, 0, len(bg.functions))
		for _, f := range bg.functions {
			funcs = append(funcs, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldFunctions] = msgsToAny(funcs)
	}
	if len(bg.listeners) > 0 {
		rules := make([]*wire.Msg, 0, len(bg.listeners))
		for _, f := range bg.listeners {
			rules = append(rules, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldRules] = msgsToAny(rules)
	}
	return g
}

func (c *graphCtx) bindGraphFields(decl *syntax.Node) []boundGraphField {
	elements := findChild(findChild(decl, syntax.KindGraphBlock), syntax.KindGraphElementList)
	var fields []boundGraphField
	seenFields := map[string]bool{}
	for _, prop := range findChildren(elements, syntax.KindPropertyDecl) {
		field := findChild(prop, syntax.KindFieldDecl)
		m := syntax.MemberFromField(field)
		init := findChild(field, syntax.KindOperand)
		if init == nil {
			init = findChild(field, syntax.KindIdentLiteralValue)
		}
		f := boundGraphField{name: m.Name, typ: m.TypeText, typSource: syntax.TypeAt(m.TypeNode, c.file),
			pos: fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col)}
		if seenFields[m.Name] {
			c.unres("duplicate graph field:" + m.Name + ":" + f.pos)
		}
		seenFields[m.Name] = true
		if init != nil {
			f.hasInit = true
			op, ok := c.bindExpectedType(init, syntax.TypeAt(m.TypeNode, c.file))
			f.bound, f.value = ok, op
			if ok && f.typ == "" {
				f.typ = op.Typ
				f.typSource = op.Source
			}
			f.compatible = ok && !op.IsNil && c.assignmentCompatible(f.typ, op)
		}
		fields = append(fields, f)
	}
	return fields
}

func (c *graphCtx) lowerGraphFields(fields []boundGraphField) []*wire.Msg {
	var vars []*wire.Msg
	for _, f := range fields {
		var value *wire.Msg
		if !f.hasInit {
			value = c.scalarDefault(f.typ)
		} else {
			if operand := f.initialOperand(); operand != nil {
				value = c.lowerOperand(*operand)
			}
			if !f.bound || (value == nil && !f.value.IsNil) {
				c.unres("graph-default:" + f.name)
			}
		}
		vd := msg(map[int][]any{
			wire.VarDefFieldID: s1(f.pos), wire.VarDefFieldName: s1(f.name),
		})
		if f.storageID != 0 {
			vd.V[wire.VarDefFieldTypeID] = v64(f.storageID)
		}
		if value != nil {
			vd.V[wire.VarDefFieldValue] = sub(value)
		}
		vars = append(vars, vd)
	}
	return vars
}

func graphRegistrationID(file string) string {
	// Stock GraphID is base64 of "./Assets/..." style path with the
	// namespace prefix. Canonical comparison keys graphs by path, so a
	// stable synthetic ID derived from the display path is sufficient
	// for this slice; manifest generation will adopt the stock formula.
	return "own://" + displayPath(file)
}

func candidateGraphID(file string, editor *editorSnapshot) (string, error) {
	if editor != nil {
		return editor.blobID(file)
	}
	return graphRegistrationID(file), nil
}

func graphDeclareValue(gd *syntax.Decl) uint64 {
	// Stock uses the server flags when the platform decorator is omitted.
	v := uint64(12)
	if gd.IsStatic {
		v += 1
	}
	if gd.Platform != "client" {
		v += 8
	}
	return v
}

func (c *graphCtx) bindNamedFunction(fd *syntax.Node) *irpkg.FunctionIR {
	h := findChild(fd, syntax.KindFuncHeaderDecl)
	if h == nil {
		return nil
	}
	name := identOf(findChild(h, syntax.KindQualifiedIdent))
	nameTok := tokAt(findChild(h, syntax.KindQualifiedIdent))
	return c.bindFunction(h, name, c.pos(nameTok), findChild(fd, syntax.KindCodeBlock), 0)
}

func (c *graphCtx) bindFunction(h *syntax.Node, name, pos string, body *syntax.Node, firstSlot int) *irpkg.FunctionIR {
	sig := findChild(h, syntax.KindSignature)
	params := syntax.ParamsOf(sig)
	result := syntax.TypeAt(findChild(findChild(sig, syntax.KindResult), syntax.KindDomainType), c.file)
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

func (c *graphCtx) bindEventRule(ed *syntax.Node) *irpkg.FunctionIR {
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
	f := &irpkg.FunctionIR{Name: name, Pos: c.pos(nameTok), Result: syntax.SourceType{File: c.file}, Params: params, EventID: &evType}
	f.Body = c.bindFunctionBody(f, findChild(ed, syntax.KindCodeBlock), 0, true)
	return f
}

func (c *graphCtx) bindFunctionBody(f *irpkg.FunctionIR, body *syntax.Node, firstSlot int, async bool) irpkg.Block {
	binder := *c
	binder.scope, binder.nextSlot = irpkg.NewScope(nil), firstSlot
	// loopDepth is inherited from the definition site: stock accepts
	// break/continue inside an anonymous function defined in a loop.
	binder.asyncContext, binder.returnSource = async, f.Result
	for _, p := range f.Params {
		pos := fmt.Sprintf("%s:%d:%d", binder.display, p.Line, p.Col)
		binder.declareTypedSlot(p.Name, syntax.SourceType{Text: p.Type, File: binder.file, Node: p.TypeNode}, pos)
	}
	return binder.bindBlockFrom(body, firstSlot)
}

func (c *graphCtx) bindLocal(lv *syntax.Node) *irpkg.LocalIR {
	name := identOf(findChild(lv, syntax.KindQualifiedIdent))
	nameTok := tokAt(findChild(lv, syntax.KindQualifiedIdent))
	pos := c.pos(nameTok)
	expected := syntax.TypeAt(findChild(lv, syntax.KindDomainType), c.file)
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
		actual := syntax.TypeAt(header, c.file)
		if ir.Type.Text == "" {
			ir.Type = actual
		}
		if c.anonymous == nil || header == nil || body == nil || !c.sameFunctionType(ir.Type, actual) {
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

func (c *graphCtx) lowerLocal(ir irpkg.LocalIR) *wire.Msg {
	value := c.lowerOperand(ir.Value)
	if value == nil {
		c.unres("local-encoding:" + ir.Pos)
		return nil
	}
	typeOperand := boxedTypeOrInt64(ir.StorageID)
	declaration := ir.Declaration
	if declaration == "" {
		declaration = ir.Pos
	}
	return statementCaller(ir.Pos, "Invoke DefLocalVar", opDefLocalVar, []*wire.Msg{strVal(declaration), value, typeOperand}, nil)
}

// Scalar defaults use the same carrier in named fields and local slots
// (carrier registry, D-050). Missing reference defaults are represented
// separately by each storage site.
func (c *graphCtx) localDefault(file, typ string) *wire.Msg {
	if value := c.scalarDefault(typ); value != nil {
		return value
	}
	if !c.isKnownType(file, typ) {
		return nil
	}
	return msg(map[int][]any{})
}

func (c *graphCtx) bindAssignmentStatement(vm *syntax.Node) *irpkg.AssignmentIR {
	kids := vm.Children
	if len(kids) < 3 {
		c.unres("assignment-syntax")
		return nil
	}
	return c.bindAssignment(kids[0], kids[len(kids)-1], kids[1].Tok, false)
}

func (c *graphCtx) bindAssignment(lhs, rhs *syntax.Node, assignment string, unitStep bool) *irpkg.AssignmentIR {
	ir := &irpkg.AssignmentIR{Pos: c.pos(tokAt(lhs)), Assignment: assignment}
	typ := syntax.SourceType{File: c.file}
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
		mode, allowed := propertyAssignmentMode(property.Source.Text, assignment)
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
		if assignment != "=" && c.editor != nil && c.editor.contract.IndexedUpdate {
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

func (c *graphCtx) bindSelfModify(n *syntax.Node) *irpkg.AssignmentIR {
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

func (c *graphCtx) bindReturn(n *syntax.Node) *irpkg.TypedOperand {
	expr := findChild(n, syntax.KindExpression)
	if (expr != nil) != (c.returnSource.Text != "") {
		c.unres("return-value:" + c.pos(tokAt(n)))
		return nil
	}
	if expr != nil {
		if bound, ok := c.bindExpectedType(expr, c.returnSource); ok {
			c.commitOutputs(bound)
			return &bound
		}
		c.unres("return-value:" + c.pos(tokAt(expr)))
		return nil
	}
	return &irpkg.TypedOperand{IsNil: true}
}

func lowerRead(pos string, value irpkg.ValueSymbol) *wire.Msg {
	if value.Kind == irpkg.LocalSlot {
		params := []*wire.Msg{intVal(int64(value.Slot)), strVal(value.Position)}
		return caller(pos, "Invoke GetLocalVarByIndex", opGetLocalVarByIndex, params, nil)
	}
	return caller(pos, "Invoke GetSelfGraphProperty", opGetSelfGraphProperty, []*wire.Msg{strVal(value.Position)}, nil)
}

func (c *graphCtx) callTarget(lhs *syntax.Node) (callSyntax, bool) {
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

func (c *graphCtx) indirectCallTarget(point irpkg.TypedOperand, lhs *syntax.Node) (callSyntax, bool) {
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
