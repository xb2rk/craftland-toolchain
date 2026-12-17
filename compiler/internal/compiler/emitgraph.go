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
//       params: [fieldPosString, valueCaller, IntValue(0)]  (stock shape
//       for literal RHS the value slot is a raw VarValue, for param RHS a
//       GetLocalVarByIndex caller, for field RHS a GetSelfGraphProperty)
//     local var decl -> Invoke DefLocalVar (2004)
//       params: [posString, valueCaller, Int64Value index]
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
//   - Param/local reads -> Invoke GetLocalVarByIndex (95):
//       params [IntValue(index), StringValue(paramPos)]
//   - Field reads -> Invoke GetSelfGraphProperty (2014):
//       params [fieldPosString] tutor verified from census name;
//       exact param shape confirmed against canon in tests.
//
// Unsupported operations generate diagnostics. The corpus report can
// inspect partial messages. The disk writer rejects incomplete emission.

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	wire "craftland/compiler/internal/compwire"
)

type graphCtx struct {
	alloc         *allocResult
	bs            *builtinSymbol
	idx           *ProjectIndex
	unresolved    map[string]bool
	file          string // slash rel path
	display       string // "./Assets/..."
	owner         string // enclosing graph name
	platform      string // effective execution target of the graph
	scope         *valueScope
	nextSlot      int
	loopDepth     int
	asyncContext  bool
	returnSource  sourceType
	anonymous     *anonymousTable
	tupleDefaults map[*Decl]bool
	fieldTypes    map[fieldTypeKey]sourceType
}

func (c *graphCtx) unres(what string) {
	if c.unresolved == nil {
		c.unresolved = map[string]bool{}
	}
	c.unresolved[c.file+":"+what] = true
}

func (c *graphCtx) pos(t *gnode) string {
	if t == nil {
		return c.display + ":1:1"
	}
	return fmt.Sprintf("%s:%d:%d", c.display, t.Line, t.Col)
}

func tokAt(n *gnode) *gnode {
	if n == nil {
		return nil
	}
	if n.Rule == "" {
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

const (
	opGetLocalVarByIndex   = 95
	opProcessCtlIf         = 1001
	opProcessCtlReturn     = 1006
	opCodeBlock            = 1011
	opInvokeLocalFunc      = 1014
	opDefLocalVar          = 2004
	opSetSelfGraphProperty = 2013
	opGetSelfGraphProperty = 2014
	opCompare              = 1060
	opArithmetic           = 1061
	opNot                  = 1065
	opBitwiseCommon        = 117
	retVoid                = uint64(18446744073709551615) // -1
	retSub                 = uint64(18446744073709551614) // -2 marker in dumps
)

// fieldByName returns the graph field Member with that name (for position).
func (c *graphCtx) fieldPos(name string) (string, *Member) {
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
	e := &emitCtx{alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: c.file}
	id := e.typeIDOf(text)
	c.unresolved = e.unresolved
	return id
}

// Graph variables, function signatures and local slots erase the collection
// shape on the wire while the source binder retains the key/element types.
func (c *graphCtx) storageTypeID(typ string) uint64 {
	return c.storageTypeIDAt(c.file, typ)
}

func (c *graphCtx) storageTypeIDAt(file, typ string) uint64 {
	if strings.HasPrefix(typ, "func(") || strings.HasPrefix(typ, "asyncfunc(") {
		return c.bs.TypesByName["FuncPoint"]
	}
	if typ == "Property" {
		return scalarInt64
	}
	if id, _ := c.projectEnumType(file, typ); id != 0 {
		return id
	}
	if id := c.builtinEnumStorage(file, typ); id != 0 {
		return id
	}
	if id := c.alloc.elementStorage[typ]; id != 0 {
		return id
	}
	if e := c.alloc.editor; e != nil {
		if base := e.enumBases[typ]; base != "" {
			resolver := emitCtx{alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file}
			if id := resolver.baseTypeIDOf(base); id != 0 {
				return id
			}
		}
		if id := e.enumStorage[typ]; id != 0 {
			return id
		}
	}
	family, _, _, collection := collectionTypes(typ)
	if !collection {
		if _, tuple := c.tupleDeclarationAt(file, typ); tuple {
			family = "List"
		}
	}
	if abi, ok := collectionAPIs[family]; ok {
		resolver := emitCtx{alloc: c.alloc, idx: c.idx, bs: c.bs, unresolved: c.unresolved, file: file}
		return resolver.baseTypeIDOf(abi.erased)
	}
	return c.typeID(typ)
}

// emitGraphFile builds the Graph Msg for one .fcg file.
// Returns nil when the file declares no graph.
func emitGraphFile(fi *FileIndex, root *gnode, alloc *allocResult, bs *builtinSymbol, idx *ProjectIndex, unresolved map[string]bool) *wire.Msg {
	var gd *Decl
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
	c := &graphCtx{alloc: alloc, bs: bs, idx: idx, unresolved: unresolved, file: fi.Path, display: displayPath(fi.Path), owner: gd.Name, platform: platform,
		fieldTypes: make(map[fieldTypeKey]sourceType)}
	gid, err := candidateGraphID(fi.Path, alloc.editor)
	if err != nil {
		c.unres(err.Error())
		return nil
	}
	if gd.IsStatic {
		c.anonymous = &anonymousTable{graph: gid}
		for _, member := range gd.Members {
			if member.Kind == "func" {
				c.anonymous.base++
			}
		}
	}
	g := &wire.Msg{V: map[int][]any{
		wire.GraphFieldID:   s1(gid),
		wire.GraphFieldName: s1(gd.Name),
		6:                   v64(graphDeclareValue(gd)),
	}}
	decl := findChild(findChild(root, "graphFile"), "graphDecl")
	vars := c.emitGraphFields(decl)
	if len(vars) > 0 {
		g.V[wire.GraphFieldVariables] = msgsToAny(vars)
	}
	// Functions and rules: walk the tree to find funcDecl/eventDecl nodes
	// in source order (index Members loses body subtrees, so re-walk root).
	var functions, listeners []*functionIR
	var walk func(n *gnode)
	walk = func(n *gnode) {
		if n == nil {
			return
		}
		switch n.Rule {
		case "funcDecl":
			if fc := c.bindNamedFunction(n); fc != nil {
				functions = append(functions, fc)
			}
			return
		case "eventDecl":
			if r := c.bindEventRule(n); r != nil {
				listeners = append(listeners, r)
			}
			return
		case "codeBlock":
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	// find graphDecl subtree first
	walk(decl)
	if c.anonymous != nil {
		functions = append(functions, c.anonymous.funcs...)
	}
	if len(functions) > 0 {
		funcs := make([]*wire.Msg, 0, len(functions))
		for _, f := range functions {
			funcs = append(funcs, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldFunctions] = msgsToAny(funcs)
	}
	if len(listeners) > 0 {
		rules := make([]*wire.Msg, 0, len(listeners))
		for _, f := range listeners {
			rules = append(rules, c.lowerFunction(f))
		}
		g.V[wire.GraphFieldRules] = msgsToAny(rules)
	}
	return g
}

func (c *graphCtx) emitGraphFields(decl *gnode) []*wire.Msg {
	elements := findChild(findChild(decl, "graphBlock"), "graphElementList")
	var vars []*wire.Msg
	for _, prop := range findChildren(elements, "propertyDecl") {
		field := findChild(prop, "fieldDecl")
		m := memberFromField(field)
		init := findChild(field, "operand")
		if init == nil {
			init = findChild(field, "identLiteralValue")
		}
		var value *wire.Msg
		typ := m.TypeText
		if init == nil {
			value = c.scalarDefault(typ)
		} else {
			op, ok := c.bindExpectedType(init, typeAt(m.typeNode, c.file))
			if ok && typ == "" {
				typ = op.typ
			}
			if ok && !op.isNil && c.assignmentCompatible(typ, op) {
				value = c.lowerOperand(op)
			}
			if !ok || (value == nil && !op.isNil) {
				c.unres("graph-default:" + m.Name)
			}
		}
		pos := fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col)
		vd := msg(map[int][]any{
			wire.VarDefFieldID: s1(pos), wire.VarDefFieldName: s1(m.Name),
		})
		if id := c.storageTypeID(typ); id != 0 {
			vd.V[wire.VarDefFieldTypeID] = v64(id)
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

func graphDeclareValue(gd *Decl) uint64 {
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

func (c *graphCtx) bindNamedFunction(fd *gnode) *functionIR {
	h := findChild(fd, "funcHeaderDecl")
	if h == nil {
		return nil
	}
	name := identOf(findChild(h, "qualifiedIdent"))
	nameTok := tokAt(findChild(h, "qualifiedIdent"))
	return c.bindFunction(h, name, c.pos(nameTok), findChild(fd, "codeBlock"), 0)
}

func (c *graphCtx) bindFunction(h *gnode, name, pos string, body *gnode, firstSlot int) *functionIR {
	sig := findChild(h, "signature")
	params := paramsOf(sig)
	result := typeAt(findChild(findChild(sig, "result"), "domainType"), c.file)
	f := &functionIR{name: name, pos: pos, result: result, params: params}
	f.body = c.bindFunctionBody(f, body, firstSlot, firstTok(h) != nil && firstTok(h).Tok == "async")
	return f
}

func (c *graphCtx) bindEventRule(ed *gnode) *functionIR {
	hdr := findChild(ed, "eventListenHeaderDecl")
	if hdr == nil {
		hdr = findChild(ed, "eventHeaderDecl")
	}
	if hdr == nil {
		return nil
	}
	qs := findChildren(hdr, "qualifiedIdent")
	if len(qs) == 0 {
		return nil
	}
	name := identOf(qs[len(qs)-1])
	nameTok := tokAt(qs[len(qs)-1])
	owner := ""
	if len(qs) > 1 {
		owner = identOf(qs[0])
	}
	params := memberFromEvent(ed).Params
	evType, known := c.listenerID(owner, name, params)
	if !known {
		c.unres("event-type:" + name)
		return nil
	}
	f := &functionIR{name: name, pos: c.pos(nameTok), result: sourceType{file: c.file}, params: params, eventID: &evType}
	f.body = c.bindFunctionBody(f, findChild(ed, "codeBlock"), 0, true)
	return f
}

func (c *graphCtx) bindFunctionBody(f *functionIR, body *gnode, firstSlot int, async bool) blockIR {
	binder := *c
	binder.scope, binder.nextSlot = newValueScope(nil), firstSlot
	binder.loopDepth, binder.asyncContext, binder.returnSource = 0, async, f.result
	for _, p := range f.params {
		pos := fmt.Sprintf("%s:%d:%d", binder.display, p.Line, p.Col)
		binder.declareTypedSlot(p.Name, sourceType{p.Type, binder.file, p.typeNode}, pos)
	}
	return binder.bindBlockFrom(body, firstSlot)
}

func (c *graphCtx) lowerFunction(f *functionIR) *wire.Msg {
	fc := caller(f.pos, f.name, opCodeBlock, nil, c.lowerBlock(f.body))
	c.lowerParams(fc, f.params)
	if f.eventID != nil {
		return msg(map[int][]any{1: v64(*f.eventID), 2: sub(fc)})
	}
	if f.result.text == "" {
		fc.V[wire.FuncCallerFieldReturnType] = v64(retVoid)
	} else if id := c.returnTypeID(f.result); id != 0 {
		fc.V[wire.FuncCallerFieldReturnType] = v64(id)
	}
	return fc
}

func (c *graphCtx) lowerParams(fc *wire.Msg, params []Param) {
	var keys, defs []*wire.Msg
	for _, p := range params {
		pos := fmt.Sprintf("%s:%d:%d", c.display, p.Line, p.Col)
		keys = append(keys, strVal(pos))
		tid := c.storageTypeID(p.Type)
		def := msg(map[int][]any{})
		if tid != 0 {
			def.V[wire.FuncDefParamFieldType] = v64(tid)
			def.V[wire.FuncDefParamFieldOutType] = v64(tid)
		}
		if p.IsOut {
			def.V[wire.FuncDefParamFieldIsUpvalue] = v64(1)
			def.V[wire.FuncDefParamFieldType] = v64(scalarString)
			fc.V[wire.FuncCallerFieldUseUpvalue] = v64(1)
		}
		defs = append(defs, def)
	}
	fc.V[wire.FuncCallerFieldParams] = sub(listVal(keys))
	if len(defs) != 0 {
		fc.V[wire.FuncCallerFieldDefParamInfos] = msgsToAny(defs)
	}
}

func sameParams(a, b []Param) bool {
	if len(a) != len(b) {
		return false
	}
	for i, p := range a {
		if p.Type != b[i].Type || p.IsOut != b[i].IsOut {
			return false
		}
	}
	return true
}

func (c *graphCtx) bindLocal(lv *gnode) *localIR {
	name := identOf(findChild(lv, "qualifiedIdent"))
	nameTok := tokAt(findChild(lv, "qualifiedIdent"))
	pos := c.pos(nameTok)
	expected := typeAt(findChild(lv, "domainType"), c.file)
	ir := &localIR{pos: pos, typ: expected}
	valid := true
	var anonymousHeader, anonymousBody *gnode
	if ex := findChild(lv, "expression"); ex != nil {
		if op, ok := c.bindExpectedType(ex, expected); ok {
			if ir.typ.text == "" {
				ir.typ = op.source
				ir.typ.text = op.typ
			}
			ir.value = op
			c.commitOutputs(op)
		} else {
			c.unres("local-value:" + pos)
			valid = false
		}
	} else if anon := findChild(lv, "anonFuncDecl"); anon != nil {
		header := findChild(anon, "anonFuncHeaderDecl")
		body := findChild(anon, "codeBlock")
		actual := typeAt(header, c.file)
		if ir.typ.text == "" {
			ir.typ = actual
		}
		if c.anonymous == nil || header == nil || body == nil || !c.sameFunctionType(ir.typ, actual) {
			c.unres("def-local-anonfunc:" + pos)
			valid = false
		} else {
			anonymousHeader, anonymousBody = header, body
		}
	} else {
		ir.value = typedOperand{typ: expected.text, defaultValue: true}
	}
	c.declareTypedSlot(name, ir.typ, pos)
	if anonymousHeader != nil {
		fn := c.bindAnonymous(anonymousHeader, anonymousBody)
		ir.value = typedOperand{typ: ir.typ.text, source: ir.typ, functionValue: &fn}
	}
	if ir.typ.text == "" {
		c.unres("local-type:" + pos)
		valid = false
	}
	if !valid {
		return nil
	}
	return ir
}

func (c *graphCtx) lowerLocal(ir localIR) *wire.Msg {
	value := c.lowerOperand(ir.value)
	if value == nil {
		c.unres("local-encoding:" + ir.pos)
		return nil
	}
	file := ir.typ.file
	if file == "" {
		file = c.file
	}
	tid := c.storageTypeIDAt(file, ir.typ.text)
	// Stock's DefLocalVar type operand is zero for alias-typed locals;
	// the alias declaration itself still carries its own type ID.
	if _, alias := c.visibleDeclAt(file, "alias", ir.typ.text); alias {
		tid = 0
	}
	typeOperand := int64Val(tid)
	if tid == 0 {
		delete(typeOperand.V, wire.VarValueFieldInt64Value)
	}
	declaration := ir.declaration
	if declaration == "" {
		declaration = ir.pos
	}
	return statementCaller(ir.pos, "Invoke DefLocalVar", opDefLocalVar, []*wire.Msg{strVal(declaration), value, typeOperand}, nil)
}

// Scalar defaults use the same carrier in named fields and local slots.
// Missing reference defaults are represented separately by each storage site.
func (c *graphCtx) scalarDefault(typ string) *wire.Msg {
	switch typ {
	case "int", "Color":
		return intVal(0)
	case "int64":
		return boxedTypeOrInt64(0)
	case "float":
		return literalVarValue("0", typ, c)
	case "bool":
		return boolVal(false)
	case "string":
		return strVal("")
	case "Vector2":
		return vector2Value(0, 0)
	case "Vector3":
		return vector3Value(0, 0, 0)
	case "Quaternion":
		return quaternionValue([]float64{0, 0, 0, 0})
	}
	return nil
}

func (c *graphCtx) localDefault(typ string) *wire.Msg {
	if value := c.scalarDefault(typ); value != nil {
		return value
	}
	if _, _, _, collection := collectionTypes(typ); collection || isEntity(typ) || typ == "object" {
		return msg(map[int][]any{})
	}
	if _, tuple := c.tupleDeclaration(typ); tuple {
		return msg(map[int][]any{})
	}
	if len(c.visibleAliasTypes(c.file, typ)) != 0 || c.nominalAssignable(c.file, "object", typ) {
		return msg(map[int][]any{})
	}
	return nil
}

func (c *graphCtx) bindAssignmentStatement(vm *gnode) *assignmentIR {
	kids := vm.Children
	if len(kids) < 3 {
		c.unres("assignment-syntax")
		return nil
	}
	return c.bindAssignment(kids[0], kids[len(kids)-1], kids[1].Tok, false)
}

func (c *graphCtx) bindAssignment(lhs, rhs *gnode, assignment string, unitStep bool) *assignmentIR {
	ir := &assignmentIR{pos: c.pos(tokAt(lhs)), assignment: assignment}
	typ := sourceType{file: c.file}
	var address []typedOperand
	var vector *vectorAxisIR
	if index, ok := c.bindCollectionRead(lhs); ok {
		typ, ir.index = index.source, &index
		typ.text = index.typ
		address = []typedOperand{index.base, index.key}
	} else if field, ok := c.bindGraphField(lhs); ok {
		typ, ir.field = field.source, &field
		if field.receiver != nil {
			address = []typedOperand{*field.receiver}
		}
	} else if property, ok := c.bindProperty(lhs); ok {
		typ.text, ir.property = property.typ, &property
		address = []typedOperand{property.receiver}
	} else if axis, ok := c.bindVectorAddress(lhs); ok {
		typ.text, vector = "float", &axis
		address = []typedOperand{axis.base}
	} else if target, ok := c.value(bareValueName(lhs)); ok {
		typ, ir.symbol = target.source, &target
		typ.text = target.typ
	}
	value := typedOperand{typ: "int", literal: "1"}
	if !unitStep {
		var ok bool
		value, ok = c.bindAfterType(address, rhs, typ)
		if !ok {
			c.unres("assignment-value:" + ir.pos)
			return nil
		}
	}
	if vector != nil {
		ir.call = c.bindVectorWrite(*vector, value, ir.pos, assignment)
		if ir.call == nil {
			return nil
		}
	} else if ir.index == nil && ir.field == nil && ir.property == nil && ir.symbol == nil {
		c.unres("assignment-target:" + ir.pos)
		return nil
	}
	c.commitOutputs(address...)
	ir.value = value
	if ir.index != nil && assignment != "=" && c.alloc.editor != nil && c.alloc.editor.contract.IndexedUpdate {
		if !c.bindIndexedUpdate(ir) {
			return nil
		}
	}
	c.commitOutputs(value)
	return ir
}

// literalOnly returns the literal text when rhs is exactly a
// primaryExpr/basicLit (possibly parenthesised), else "".
func literalOnly(rhs *gnode) string {
	if rhs == nil {
		return ""
	}
	if rhs.Rule == "expression" {
		kids := rhs.Children
		if len(kids) == 1 {
			return literalOnly(kids[0])
		}
		if len(kids) >= 3 && kids[0].Tok == "(" && kids[len(kids)-1].Tok == ")" {
			for _, k := range kids {
				if k.Rule == "expression" {
					return literalOnly(k)
				}
			}
		}
		return ""
	}
	if rhs.Rule == "primaryExpr" {
		return literalOnly(findChild(rhs, "operand"))
	}
	if rhs.Rule == "operand" {
		if bl := findChild(rhs, "basicLit"); bl != nil {
			return tokTextJoined(bl)
		}
	}
	return ""
}

func (c *graphCtx) bindSelfModify(n *gnode) *assignmentIR {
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

func (c *graphCtx) bindReturn(n *gnode) *typedOperand {
	if expr := findChild(n, "expression"); expr != nil {
		if bound, ok := c.bindExpectedType(expr, c.returnSource); ok {
			c.commitOutputs(bound)
			return &bound
		}
		c.unres("return-value:" + c.pos(tokAt(expr)))
		return nil
	}
	return &typedOperand{isNil: true}
}

func lowerRead(pos string, value valueSymbol) *wire.Msg {
	if value.kind == localSlot {
		params := []*wire.Msg{intVal(int64(value.slot)), strVal(value.position)}
		return caller(pos, "Invoke GetLocalVarByIndex", opGetLocalVarByIndex, params, nil)
	}
	return caller(pos, "Invoke GetSelfGraphProperty", opGetSelfGraphProperty, []*wire.Msg{strVal(value.position)}, nil)
}

func (c *graphCtx) callTarget(lhs *gnode) (callSyntax, bool) {
	if name := bareValueName(lhs); name != "" {
		if sym, found := c.value(name); found {
			point := typedOperand{typ: sym.typ, source: sym.source, symbol: sym, position: c.pos(tokAt(lhs))}
			return c.indirectCallTarget(point, lhs)
		}
		return callSyntax{name: name, position: c.pos(tokAt(lhs))}, true
	}
	if lhs != nil && lhs.Rule == "expression" && len(lhs.Children) == 3 && lhs.Children[1].Tok == "." && lhs.Children[2].Rule == "qualifiedIdent" {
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

func (c *graphCtx) indirectCallTarget(point typedOperand, lhs *gnode) (callSyntax, bool) {
	if _, ok := c.functionSignature(point.source); !ok {
		return callSyntax{}, false
	}
	return callSyntax{position: c.pos(tokAt(lhs)), indirect: &point}, true
}

func bareValueName(n *gnode) string {
	if q := tailIdent(n); q != nil && len(allChan0(n)) == 1 {
		return identOf(q)
	}
	return ""
}

func tailIdent(e *gnode) *gnode {
	if e == nil {
		return nil
	}
	if e.Rule == "qualifiedIdent" {
		return e
	}
	for i := len(e.Children) - 1; i >= 0; i-- {
		if t := tailIdent(e.Children[i]); t != nil {
			return t
		}
	}
	return nil
}

func collectCallArgs(s *callSyntax, rest []*gnode) {
	for _, n := range rest {
		switch n.Rule {
		case "expression", "outVarArgExpr":
			s.args = append(s.args, n)
		}
	}
}

func (c *graphCtx) lowerOperand(op typedOperand) *wire.Msg {
	if op.componentView != 0 {
		if f := c.alloc.graphFacts(c.file); f != nil {
			f.components[op.componentView] = true
		}
	}
	switch {
	case op.defaultValue:
		return c.localDefault(op.typ)
	case op.outName != "":
		return strVal(op.position)
	case op.symbol.kind != 0:
		return funcVal(lowerRead(op.position, op.symbol))
	case op.property != nil:
		if lowered := c.lowerPropertyRead(*op.property); lowered != nil {
			return funcVal(lowered)
		}
	case op.graphField != nil:
		if lowered := c.lowerGraphField(*op.graphField); lowered != nil {
			return funcVal(lowered)
		}
	case op.collectionRead != nil:
		if lowered := c.lowerCollectionRead(*op.collectionRead); lowered != nil {
			return funcVal(lowered)
		}
	case op.isNil:
		return msg(map[int][]any{})
	case op.call != nil:
		if lowered := c.lowerCall(*op.call); lowered != nil {
			return funcVal(lowered)
		}
	case op.list != nil:
		items := make([]*wire.Msg, 0, len(op.list))
		for _, item := range op.list {
			v := c.lowerOperand(item)
			if v == nil {
				return nil
			}
			items = append(items, v)
		}
		return listVal(items)
	case op.entries != nil:
		return c.lowerMap(op.entries)
	case op.locString != nil:
		text, args := c.lowerOperand(op.locString.text), c.lowerOperand(op.locString.arguments)
		if text != nil && args != nil {
			return msg(map[int][]any{
				wire.VarValueFieldListValue:      {text, args},
				wire.VarValueFieldLocStringValue: s1("@LOC_STRING_V2"),
			})
		}
	case op.event != 0:
		return int64Val(op.event)
	case op.typeValue != nil:
		return boxedTypeOrInt64(*op.typeValue)
	case op.propertyValue != 0:
		return int64Val(op.propertyValue)
	case op.functionValue != nil:
		return c.lowerFunctionValue(*op.functionValue)
	case op.graphRef != "":
		return strVal(op.graphRef)
	case op.enum != nil:
		if op.enum.isString {
			if isEntity(op.enumBase) {
				return msg(map[int][]any{wire.VarValueFieldEntityRefValue: s1(op.enum.str)})
			}
			return strVal(op.enum.str)
		}
		return intVal(op.enum.integer)
	case op.entity != "":
		return funcVal(c.runtimeEntity(op.entity, op.position))
	case op.operator != nil:
		if lowered := c.lowerOperator(*op.operator); lowered != nil {
			return funcVal(lowered)
		}
	default:
		return literalVarValue(op.literal, op.typ, c)
	}
	return nil
}

func (c *graphCtx) lowerFunctionValue(value functionValue) *wire.Msg {
	receiver := msg(map[int][]any{})
	if value.receiver != nil {
		receiver = c.lowerOperand(*value.receiver)
		if receiver == nil {
			return nil
		}
	}
	return msg(map[int][]any{
		wire.VarValueFieldListValue: msgsToAny([]*wire.Msg{
			receiver, strVal(value.graph), intVal(int64(value.slot)),
		}),
		wire.VarValueFieldIsFuncPoint: v64(1),
	})
}

func (c *graphCtx) lowerCall(ir callIR) *wire.Msg {
	f := ir.target
	var receiver *wire.Msg
	if ir.indirect != nil {
		receiver = c.lowerOperand(*ir.indirect)
		if receiver == nil {
			return nil
		}
	} else if f.graphID != "" {
		receiver = c.graphReceiver(ir.receiver, ir.position)
		if receiver == nil {
			return nil
		}
	}
	var args []*wire.Msg
	for _, op := range ir.operands {
		v := c.lowerOperand(op)
		if v == nil {
			c.unres("call-operand:" + ir.target.name)
			return nil
		}
		args = append(args, v)
	}
	op, operands := f.apiID, args
	switch {
	case f.builtin:
	case ir.indirect != nil:
		op = opInvokeFunctionValue
		if ir.mode == callStart {
			op = opStartFunctionValue
		}
		operands = []*wire.Msg{receiver, listVal(args)}
	case f.graphID != "":
		op = opInvokeGraphFunc
		if ir.mode == callStart {
			op = opStartGraphFunc
		}
		operands = []*wire.Msg{receiver, strVal(f.graphID), strVal(f.position), listVal(args)}
	default:
		op = opInvokeLocalFunc
		if ir.mode == callStart {
			op = opInvokeLocalFuncAsync
		}
		operands = []*wire.Msg{strVal(f.position), listVal(args)}
	}
	call := caller(ir.position, "Invoke "+f.name, op, operands, nil)
	// Graph calls carry the declared result even when the caller discards it.
	// A builtin invoked as a statement uses the subcaller marker.
	if f.result == "" || (f.builtin && ir.mode != callExpression) {
		call.V[wire.FuncCallerFieldReturnType] = v64(retSub)
	} else if id := c.returnTypeID(sourceType{f.result, f.file, f.resultType}); id != 0 {
		call.V[wire.FuncCallerFieldReturnType] = v64(id)
	}
	return call
}

const (
	opInvokeFunctionValue  uint64 = 55
	opStartFunctionValue   uint64 = 56
	opInvokeLocalFuncAsync uint64 = 1015
)

func (c *graphCtx) bindStatementCall(cs *gnode) *callIR {
	mode := callStatement
	var prefix *gnode
	for i, ch := range cs.Children {
		switch ch.Tok {
		case "start":
			// Local starts use the callee position.
			mode, prefix = callStart, ch
		case "wait":
			mode, prefix = callWait, ch
		}
		if ch.Rule == "expression" && i+1 < len(cs.Children) && cs.Children[i+1].Tok == "(" {
			s, ok := c.callTarget(ch)
			if !ok {
				break
			}
			s.mode = mode
			collectCallArgs(&s, cs.Children[i+1:])
			if ir, ok := c.bindCall(s); ok {
				if prefix != nil && (ir.indirect != nil || ir.target.builtin) {
					ir.position = c.pos(prefix)
				}
				return &ir
			}
			c.unres("unbound-call-statement:" + s.qualifier + "." + s.name + ":" + s.position)
			return nil
		}
	}
	c.unres("call-statement")
	return nil
}

// literalVarValue converts literal text to a VarValue for field defaults
// (shared with emit.go defaults where shapes overlap).
func literalVarValue(text, typeText string, c *graphCtx) *wire.Msg {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil
	}
	switch {
	case typeText == "Color" || strings.HasPrefix(t, "#"):
		if color, ok := parseColorLiteral(t); ok {
			return intVal(color)
		}
	case typeText == "Vector3" || strings.HasPrefix(t, "Vector3{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 3 {
			return vector3Value(vals[0], vals[1], vals[2])
		}
		c.unres("literal:" + t)
		return nil
	case typeText == "Vector2" || strings.HasPrefix(t, "Vector2{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 2 {
			return vector2Value(vals[0], vals[1])
		}
		c.unres("literal:" + t)
		return nil
	case typeText == "Quaternion" || strings.HasPrefix(t, "Quaternion{"):
		if vals, ok := parseFloatList(t); ok && len(vals) == 4 {
			return quaternionValue(vals)
		}
		c.unres("literal:" + t)
		return nil
	case typeText == "bool" || t == "true" || t == "false":
		return boolVal(t == "true")
	case typeText == "float":
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			bits := float32bits(float32(f))
			b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
			return &wire.Msg{V: map[int][]any{6: {b}}}
		}
	case typeText == "string" || t[0] == '"' || t[0] == '\x60':
		if value, ok := stringLiteralValue(t); ok {
			return strValue(value)
		}
	default:
		if n, ok := parseIntegerLiteral(t); ok {
			return intValue(n)
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			bits := float32bits(float32(f))
			b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
			return &wire.Msg{V: map[int][]any{6: {b}}}
		}
	}
	c.unres("literal:" + t)
	return nil
}

func quaternionValue(values []float64) *wire.Msg {
	return msg(map[int][]any{10: {vectorPayload(values)}})
}

func float32bits(f float32) uint32 { return math.Float32bits(f) }

// parseFloatList extracts comma-separated floats inside {...}.
func parseFloatList(t string) ([]float64, bool) {
	i := strings.Index(t, "{")
	j := strings.LastIndex(t, "}")
	if i < 0 || j <= i {
		return nil, false
	}
	parts := strings.Split(t[i+1:j], ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		f, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, false
		}
		out = append(out, f)
	}
	return out, true
}

// Vector and quaternion payloads are opaque nested messages
// whose wire form is: for each nonzero float32 component, tag
// (field<<3|5) + 4-byte little-endian float. Zero components are
// omitted entirely — verified against stock dumps of {0,0,0} (empty),
// {1,1} Vector2, and nonzero Vector3 defaults.
func vectorPayload(vals []float64) []byte {
	b := make([]byte, 0, 5*len(vals))
	for i, f := range vals {
		if f == 0 {
			continue
		}
		bits := math.Float32bits(float32(f))
		b = append(b, byte((i+1)<<3|5), byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
	}
	return b
}

func vector3Value(x, y, z float64) *wire.Msg {
	return &wire.Msg{V: map[int][]any{8: {vectorPayload([]float64{x, y, z})}}}
}
func vector2Value(x, y float64) *wire.Msg {
	return &wire.Msg{V: map[int][]any{11: {vectorPayload([]float64{x, y})}}}
}

// emitGraphAssemblies is the driver used by the emit-graph command.
func runEmitGraph(projectRoot, builtinPath, outDir string, seed uint64) {
	idx, err := indexProject(projectRoot)
	if err != nil {
		panic(err)
	}
	bs, err := loadBuiltinSymbol(builtinPath)
	if err != nil {
		panic(err)
	}
	if err := loadCallables(filepath.Dir(builtinPath), bs); err != nil {
		panic(err)
	}
	alloc := allocate(idx, seed)
	unresolved := map[string]bool{}
	graphs := map[string][]byte{}
	names := map[string]bool{}
	for _, file := range idx.Order {
		if !strings.HasSuffix(file, ".fcg") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(projectRoot, filepath.FromSlash(file)))
		if err != nil {
			panic(err)
		}
		root, _, errors := parsePositioned(string(data))
		if errors != 0 {
			unresolved[file+":parse errors"] = true
			continue
		}
		gf := idx.Files[file]
		g := emitGraphFile(gf, root, alloc, bs, idx, unresolved)
		if g == nil {
			unresolved[file+":missing graph"] = true
			continue
		}
		name := strings.ReplaceAll(filepath.Base(file), ".fcg", "") + ".graph"
		key := strings.ToLower(name)
		if names[key] {
			unresolved[file+":output name collision:"+name] = true
			continue
		}
		data, err = encodeCandidate(g, "Graph")
		if err != nil {
			unresolved[file+":"+err.Error()] = true
			continue
		}
		names[key] = true
		graphs[name] = wire.WrapBlob(data)
	}
	var unres []string
	for u := range unresolved {
		unres = append(unres, u)
	}
	sort.Strings(unres)
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	if len(unres) != 0 {
		_ = enc.Encode(map[string]any{"files": 0, "unresolved": unres})
		os.Exit(1)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		panic(err)
	}
	for name, data := range graphs {
		if err := os.WriteFile(filepath.Join(outDir, name), data, 0o644); err != nil {
			panic(err)
		}
	}
	_ = enc.Encode(map[string]any{"files": len(graphs)})
}
