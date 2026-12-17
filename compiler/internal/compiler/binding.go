package compiler

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type storableKind uint8

const (
	localSlot storableKind = iota + 1
	graphField
)

// A resolved value has declaration identity, not just a spelling.
type valueSymbol struct {
	kind                       storableKind
	owner, name, typ, position string
	slot                       int
	source                     sourceType
}

type valueScope struct {
	parent   *valueScope
	values   map[string]valueSymbol
	baseSlot int
}

func newValueScope(parent *valueScope) *valueScope {
	return &valueScope{parent: parent, values: map[string]valueSymbol{}}
}

func (s *valueScope) find(name string) (valueSymbol, bool) {
	for at := s; at != nil; at = at.parent {
		if v, ok := at.values[name]; ok {
			return v, true
		}
	}
	return valueSymbol{}, false
}

func (c *graphCtx) declareSlot(name, typ, pos string) {
	c.declareTypedSlot(name, sourceType{text: typ, file: c.file}, pos)
}

func (c *graphCtx) declareTypedSlot(name string, typ sourceType, pos string) {
	if _, exists := c.scope.values[name]; exists || name == "" {
		c.unres("duplicate local:" + name)
		return
	}
	c.scope.values[name] = valueSymbol{kind: localSlot, owner: c.owner, name: name, typ: typ.text, position: pos, slot: c.nextSlot, source: typ}
	c.nextSlot++
}

func (c *graphCtx) value(name string) (valueSymbol, bool) {
	if s, ok := c.scope.find(name); ok {
		return s, true
	}
	if pos, m := c.fieldPos(name); m != nil {
		typ := c.graphMemberType(c.file, c.owner, m)
		return valueSymbol{kind: graphField, owner: c.owner, name: m.Name, typ: typ.text, position: pos, source: typ}, true
	}
	return valueSymbol{}, false
}

type fieldTypeKey struct{ file, name string }

func (c *graphCtx) graphMemberType(file, owner string, m *Member) sourceType {
	if m.typeNode != nil {
		return typeAt(m.typeNode, file)
	}
	// Implicitly typed fields can contain any of the explicitly typed
	// initializer forms. Use declaration syntax, including nested type arguments.
	for _, shape := range []struct{ value, typ string }{{"listV", "listT"}, {"mapV", "mapT"}, {"tupleV", "domainType"}} {
		if typ := findChild(unwrapTo(m.initNode, shape.value), shape.typ); typ != nil {
			return typeAt(typ, file)
		}
	}
	typ := sourceType{text: primitiveLiteralType(m.InitText), file: file}
	if typ.text != "" || m.initNode == nil || c.fieldTypes == nil {
		return typ
	}
	key := fieldTypeKey{file, m.Name}
	if cached, ok := c.fieldTypes[key]; ok {
		return cached
	}
	// Cache the declaration's type, including the unresolved sentinel used
	// while resolving it, so inference cannot recurse through field cycles.
	c.fieldTypes[key] = typ
	binder := *c
	binder.file, binder.display, binder.owner, binder.scope = file, displayPath(file), owner, nil
	if op, ok := binder.bindExpectedType(m.initNode, typ); ok {
		typ = op.source
		typ.text = op.typ
		if typ.file == "" {
			typ.file = file
		}
		c.fieldTypes[key] = typ
	}
	return typ
}

// The call AST retains source syntax. Resolved targets and operand types
// travel through a separate IR record consumed by wire lowering.
type callSyntax struct {
	name, qualifier, position string
	builtinPosition           string
	args                      []*gnode
	mode                      callMode
	receiver                  *typedOperand
	indirect                  *typedOperand
}

type callMode uint8

const (
	callExpression callMode = iota
	callStatement
	callStart
	callWait
)

type callable struct {
	file, owner, name, position, result string
	graphID                             string
	params                              []Param
	apiID                               uint64
	builtin                             bool
	async                               bool
	resultType                          *gnode
	platform                            string
}

type callIR struct {
	target   callable
	position string
	operands []typedOperand
	mode     callMode
	receiver *typedOperand
	indirect *typedOperand
}

type typedOperand struct {
	typ, position  string
	source         sourceType
	symbol         valueSymbol
	literal        string
	list           []typedOperand
	entries        []mapEntry
	event          uint64
	outName        string
	enum           *enumValue
	enumBase       string
	typeValue      *uint64
	propertyValue  uint64
	functionValue  *functionValue
	graphRef       string
	enumLocal      uint64
	elementEnum    uint64
	property       *propertyIR
	graphField     *graphFieldIR
	collectionRead *collectionReadIR
	isNil          bool
	componentView  uint64
	call           *callIR
	operator       *operatorIR
	locString      *locStringIR
	defaultValue   bool
	entity         string
}

// Read signatures from the same library files that contributed the API
// mirror. The mirror alone establishes an ID, never an overload signature.
func loadCallables(dir string, bs *builtinSymbol) error {
	bs.callables = map[string][]callable{}
	bs.properties = map[string][]builtinProperty{}
	bs.enumDecls = map[string][]builtinEnum{}
	bs.aliases = map[string][][]string{}
	bs.nominalBases = map[string]string{}
	bs.libraries = map[string]bool{}
	bs.components = map[string]bool{}
	bs.componentBases = map[string][]string{}
	bs.listeners = map[string][]listenerSignature{}
	var parser sourceParser
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		file := filepath.Base(path)
		if strings.EqualFold(filepath.Ext(file), ".fcc") {
			bs.libraries[file] = true
		}
		apis := bs.APIsByFile[file]
		events := bs.EventsByFile[file]
		if (len(apis) == 0 && len(events) == 0 && len(bs.componentMirror[file]) == 0) || !strings.EqualFold(filepath.Ext(file), ".fcc") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		root, errs := parser.parse(string(data))
		if errs != 0 {
			return nil
		} // no signature witness from recovered trees
		h := findChild(findChild(root, "headerFile"), "headerDecl")
		for _, n := range findChildren(h, "defineType") {
			if d := nominalTypeDecl(n); d.Name != "" && d.nominalBase != "" && bs.TypesByName[d.Name] != 0 {
				bs.nominalBases[d.Name] = d.nominalBase
			}
		}
		for _, decl := range findChildren(h, "defineComponent") {
			header := findChild(decl, "defineComponentHeader")
			name := domainTypeName(findChild(findChild(header, "componentDecl"), "domainType"))
			if name != "" {
				bs.components[name] = true
				bs.componentBases[name] = append(bs.componentBases[name], componentBases(decl)...)
				bs.readBuiltinProperties(file, name, findChild(findChild(header, "componentDecl"), "componentBlockDecl"))
			}
		}
		for _, decl := range findChildren(h, "defineEnum") {
			d := enumDecl(decl)
			bs.enumDecls[d.Name] = append(bs.enumDecls[d.Name], builtinEnum{file, d})
		}
		for _, decl := range findChildren(h, "defineAlias") {
			header := findChild(decl, "defineAliasHeader")
			name := identOf(findChild(header, "qualifiedIdent"))
			if name != "" {
				bs.aliases[name] = append(bs.aliases[name], aliasAlternatives(findChild(header, "aliasStmt")))
			}
		}
		for _, decl := range findChildren(h, "defineEvent") {
			m := memberFromEvent(decl)
			if id := events[m.Name]; id != 0 {
				bs.listeners[m.Name] = append(bs.listeners[m.Name], listenerSignature{
					module: file, id: id, params: m.Params, platform: declarationPlatform(decl),
				})
			}
		}
		for _, decl := range findChildren(h, "defineFunc") {
			m := memberFromFunc(decl)
			id, ok := apis[m.Name]
			if !ok {
				continue
			}
			bs.callables[m.Name] = append(bs.callables[m.Name], callable{
				file: file, owner: file, name: m.Name, params: m.Params, result: m.Result, apiID: id, builtin: true, async: m.IsAsync, resultType: m.resultNode,
				platform: declarationPlatform(decl),
			})
		}
		return nil
	})
	bs.indexBuiltinPropertyNames()
	return err
}

func (c *graphCtx) callCandidates(s callSyntax) []callable {
	if s.indirect != nil {
		if f, ok := c.functionSignature(s.indirect.source); ok {
			return []callable{f}
		}
		return nil
	}
	fi := c.idx.Files[c.file]
	if fi == nil {
		return nil
	}
	if s.qualifier != "" {
		// A local or field shadows an import in value position. Receiver-style
		// dispatch needs instance type and method evidence, so leave it open.
		if _, shadow := c.value(s.qualifier); shadow && s.receiver == nil {
			return nil
		}
		if target, decl, gid, ok := c.graphProjection(s.qualifier, s.receiver); ok {
			var found []callable
			for _, m := range decl.Members {
				if m.Kind == "func" && m.Name == s.name {
					found = append(found, callable{file: target.Path, owner: decl.Name, name: m.Name, position: fmt.Sprintf("%s:%d:%d", displayPath(target.Path), m.Line, m.Col),
						params: m.Params, result: m.Result, async: m.IsAsync, graphID: gid, resultType: m.resultNode})
				}
			}
			return found
		}
		if s.receiver != nil {
			return nil
		}
		var candidates []callable
		count := 0
		for _, im := range fi.Imports {
			if im.Alias != s.qualifier {
				continue
			}
			count++
			// Reuse the project index's import resolver. A project import
			// must not silently bind to a builtin with the same basename.
			if im.Target != pathBase(im.Target) || resolveImportTarget(c.file, im.Target, c.idx) != "" {
				continue
			}
			for _, b := range c.bs.callables[s.name] {
				if b.file == pathBase(im.Target) {
					candidates = append(candidates, b)
				}
			}
		}
		if count != 1 {
			return nil
		}
		return candidates
	}
	if _, shadowed := c.scope.find(s.name); shadowed {
		return nil
	}
	var local []callable
	for _, d := range fi.Decls {
		if d.Kind != "graph" {
			continue
		}
		for _, m := range d.Members {
			if m.Kind == "func" && m.Name == s.name {
				local = append(local, callable{file: c.file, owner: d.Name, name: m.Name,
					position: fmt.Sprintf("%s:%d:%d", c.display, m.Line, m.Col), params: m.Params, result: m.Result, async: m.IsAsync, resultType: m.resultNode})
			}
		}
	}
	if len(local) != 0 {
		return local
	}
	return c.visibleBuiltinCalls(fi, s.name)
}

// Resolve the package before considering argument conversions. In stock,
// two imported modules exporting Length are ambiguous even when the
// argument is valid for only one of their declarations.
func (c *graphCtx) visibleBuiltinCalls(fi *FileIndex, name string) []callable {
	candidates := c.bs.callables[name]
	if len(candidates) < 2 {
		return candidates
	}
	packages := map[string]bool{}
	for _, im := range fi.Imports {
		if im.Ident == "" || im.Ident == name {
			packages[im.Target] = true
		}
	}
	var visible []callable
	module := ""
	for _, candidate := range candidates {
		if !packages[candidate.file] {
			continue
		}
		if module != "" && module != candidate.file {
			return nil
		}
		module = candidate.file
		visible = append(visible, candidate)
	}
	if len(visible) != 0 {
		return visible
	}
	// Some compiler prelude entries are available without a local import.
	// Keep that path only where all surviving declarations share a module.
	for _, candidate := range candidates[1:] {
		if candidate.file != candidates[0].file {
			return nil
		}
	}
	return candidates
}

func (c *graphCtx) operandType(expr *gnode) string {
	op, _ := c.bindOperand(expr)
	return op.typ
}

func (c *graphCtx) bindOperand(expr *gnode) (typedOperand, bool) {
	return c.bindExpectedOperand(expr, "")
}

// Bind a later expression against the declarations produced by earlier
// operands. The overlay is private to this binding attempt. The enclosing
// statement commits effects only after binding has selected the call.
func (c *graphCtx) bindAfter(prefix []typedOperand, expr *gnode, expected string) (typedOperand, bool) {
	return c.bindAfterType(prefix, expr, sourceType{text: expected, file: c.file})
}

func (c *graphCtx) bindAfterType(prefix []typedOperand, expr *gnode, expected sourceType) (typedOperand, bool) {
	scope, next := c.scope, c.nextSlot
	for _, op := range prefix {
		for out := range op.outputDeclarations() {
			if out.typ == "" {
				continue
			}
			if c.scope == scope {
				if scope == nil {
					return typedOperand{}, false
				}
				c.scope = &valueScope{parent: scope.parent, values: maps.Clone(scope.values)}
				defer func() { c.scope, c.nextSlot = scope, next }()
			}
			if _, duplicate := c.scope.values[out.outName]; duplicate {
				return typedOperand{}, false
			}
			c.declareTypedSlot(out.outName, out.source, out.position)
		}
	}
	return c.bindExpectedType(expr, expected)
}

// Outputs become visible after evaluating the call's input operands.
func (op typedOperand) outputDeclarations() func(func(typedOperand) bool) {
	return func(yield func(typedOperand) bool) { op.walkOutputDeclarations(yield) }
}

func (op typedOperand) walkOutputDeclarations(yield func(typedOperand) bool) bool {
	visit := func(children ...typedOperand) bool {
		for _, child := range children {
			if !child.walkOutputDeclarations(yield) {
				return false
			}
		}
		return true
	}
	switch {
	case op.call != nil:
		ir := op.call
		receiver := ir.inputReceiver()
		if receiver != nil && !visit(*receiver) || !visit(ir.operands...) {
			return false
		}
		for _, arg := range ir.operands {
			if arg.outName != "" && !yield(arg) {
				return false
			}
		}
	case op.operator != nil:
		return visit(op.operator.left, op.operator.right)
	case op.property != nil:
		return visit(op.property.receiver)
	case op.graphField != nil && op.graphField.receiver != nil:
		return visit(*op.graphField.receiver)
	case op.collectionRead != nil:
		return visit(op.collectionRead.base, op.collectionRead.key)
	case op.functionValue != nil && op.functionValue.receiver != nil:
		return visit(*op.functionValue.receiver)
	case op.locString != nil:
		return visit(op.locString.text, op.locString.arguments)
	case op.list != nil:
		return visit(op.list...)
	case op.entries != nil:
		for _, entry := range op.entries {
			if !visit(entry.key, entry.value) {
				return false
			}
		}
	}
	return true
}

func (c *graphCtx) bindExpectedOperand(expr *gnode, expected string) (typedOperand, bool) {
	return c.bindExpectedType(expr, sourceType{text: expected, file: c.file})
}

func (c *graphCtx) bindExpectedType(expr *gnode, expected sourceType) (typedOperand, bool) {
	if expr == nil {
		return typedOperand{}, false
	}
	if expr.Rule == "expression" && len(expr.Children) == 3 &&
		expr.Children[0].Tok == "(" && expr.Children[2].Tok == ")" {
		return c.bindExpectedType(expr.Children[1], expected)
	}
	if loc := unwrapTo(expr, "locStrV"); loc != nil {
		text, ok := c.bindOperand(findChild(loc, "expression"))
		args, valid := c.bindExpectedOperand(findChild(loc, "listV"), "List<object>")
		if ok && text.typ == "string" && valid && args.list != nil {
			return typedOperand{typ: "LocString", locString: &locStringIR{text, args}}, true
		}
		return typedOperand{}, false
	}
	if v := unwrapTo(expr, "vectorV"); v != nil {
		return c.bindVectorLiteral(v)
	}
	if literal := unwrapTo(expr, "basicLit"); literal != nil {
		raw := tokTextJoined(literal)
		if typ := primitiveLiteralType(raw); typ != "" {
			return typedOperand{typ: typ, position: c.pos(tokAt(literal)), literal: raw}, true
		}
	}
	tokens := allChan0(expr)
	if len(tokens) == 1 {
		raw := tokens[0].Tok
		pos := c.pos(tokens[0])
		if sym, ok := c.value(raw); ok {
			return typedOperand{typ: sym.typ, source: sym.source, position: pos, symbol: sym}, sym.typ != ""
		}
		if raw == "thisEntity" {
			return typedOperand{typ: "entity<Entity>", position: pos, entity: raw}, true
		}
		if raw == "globalEntity" {
			return typedOperand{typ: "entity<Global>", position: pos, entity: raw}, true
		}
		if raw == "nil" {
			return typedOperand{typ: "nil", isNil: true, position: pos}, true
		}
		if typ := primitiveLiteralType(raw); typ != "" {
			return typedOperand{typ: typ, position: pos, literal: raw}, true
		}
		if id, _, ok := c.bindEvent("", raw); ok {
			return c.eventOperand(id), true
		}
		if operand, ok := c.bindGraphRef(raw); ok {
			return operand, true
		}
		return c.bindFunctionValue("", raw, nil, expected)
	}
	if p, ok := c.bindProperty(expr); ok {
		return typedOperand{typ: p.typ, property: &p}, true
	}
	if p, ok := c.bindGraphField(expr); ok {
		return typedOperand{typ: p.typ, source: p.source, graphField: &p}, true
	}
	if ir, ok := c.bindCollectionRead(expr); ok {
		return typedOperand{typ: ir.typ, source: ir.source, collectionRead: &ir}, true
	}
	if expr.Rule == "expression" && len(expr.Children) == 3 && expr.Children[1].Tok == "." &&
		expr.Children[2].Rule == "qualifiedIdent" {
		if qualifier, receiver, ok := c.projectSelector(expr.Children[0]); ok {
			if value, ok := c.bindFunctionValue(qualifier, identOf(expr.Children[2]), receiver, expected); ok {
				return value, true
			}
		}
	}
	if v, ok := c.bindVectorAxis(expr); ok {
		return v, true
	}
	if v, ok := c.bindComponentView(expr); ok {
		return v, true
	}
	if v, ok := c.bindEditorEnum(expr); ok {
		return v, true
	}
	if v, ok := c.bindTypeValue(expr); ok {
		return v, true
	}
	if expr.Rule == "expression" && len(expr.Children) == 3 && expr.Children[1].Tok == "as" {
		value, ok := c.bindOperand(expr.Children[0])
		if !ok {
			return typedOperand{}, false
		}
		return c.bindCast(value, typeAt(expr.Children[2], c.file))
	}
	if len(tokens) == 3 && tokens[1].Tok == "." {
		if id, _, ok := c.bindEvent(tokens[0].Tok, tokens[2].Tok); ok {
			return c.eventOperand(id), true
		}
		if v, ok := c.bindEnum(expr, "", tokens[0].Tok, tokens[2].Tok); ok {
			return v, true
		}
		if v, ok := c.bindPropertyValue("", tokens[0].Tok, tokens[2].Tok); ok {
			return v, true
		}
	}
	if len(tokens) == 5 && tokens[1].Tok == "." && tokens[3].Tok == "." {
		if v, ok := c.bindEnum(expr, tokens[0].Tok, tokens[2].Tok, tokens[4].Tok); ok {
			return v, true
		}
		if v, ok := c.bindPropertyValue(tokens[0].Tok, tokens[2].Tok, tokens[4].Tok); ok {
			return v, true
		}
	}
	if op, ok := c.bindCollectionLiteral(expr, expected); ok {
		return op, true
	}
	if op, ok := c.bindTupleLiteral(expr, expected.text); ok {
		return op, true
	}
	if op, ok := c.bindOperator(expr); ok {
		return op, true
	}
	if expr.Rule == "expression" && len(expr.Children) >= 3 && expr.Children[1].Tok == "(" {
		if s, ok := c.callTarget(expr.Children[0]); ok {
			collectCallArgs(&s, expr.Children[1:])
			if ir, ok := c.bindCall(s); ok {
				return typedOperand{typ: ir.target.result, source: typeAt(ir.target.resultType, ir.target.file), call: &ir}, true
			}
		}
	}
	if expr.Rule == "expression" && len(expr.Children) >= 4 &&
		expr.Children[1].Tok == "." && expr.Children[2].Rule == "qualifiedIdent" && expr.Children[3].Tok == "(" {
		left, name := expr.Children[0], expr.Children[2]
		if qualifier, receiver, ok := c.projectSelector(left); ok {
			s := callSyntax{name: identOf(name), qualifier: qualifier, receiver: receiver,
				position: c.pos(tokAt(name)), builtinPosition: c.pos(tokAt(left))}
			collectCallArgs(&s, expr.Children[3:])
			if ir, ok := c.bindCall(s); ok {
				return typedOperand{typ: ir.target.result, source: typeAt(ir.target.resultType, ir.target.file), call: &ir}, true
			}
		}
	}
	return typedOperand{}, false
}

func (c *graphCtx) eventOperand(id uint64) typedOperand {
	if facts := c.alloc.graphFacts(c.file); facts != nil {
		facts.events[id] = true
	}
	return typedOperand{typ: "EventID", event: id}
}

// Assertions keep the representation of an evaluated operand. The binder
// must still replace its full type, including collection and callable shape.
func (c *graphCtx) bindCast(value typedOperand, target sourceType) (typedOperand, bool) {
	enumCast := c.enumScalar(c.file, value.typ) == target.text || c.enumScalar(target.file, target.text) == value.typ
	if target.text == "" || value.typ == "" {
		return typedOperand{}, false
	}
	if base := c.enumElement(value.source.file, value.typ); base == target.text {
		enumCast = true
	}
	if value.typ == target.text || enumAssignableTo(value, target.text) || enumCast || c.entityCast(value, target.text) ||
		c.enumAcceptsValue(target.file, target.text, value) ||
		(value.hasRuntimeValue() && c.runtimeCastTarget(target)) {
		value.typ, value.source = target.text, target
		return value, true
	}
	if typ, ok := c.editorEnumCast(value, target.text); ok {
		target.text = typ
		value.typ, value.source = typ, target
		return value, true
	}
	if value.literal != "" {
		return c.bindLiteralCast(value, target)
	}
	return typedOperand{}, false
}

func (c *graphCtx) bindLiteralCast(value typedOperand, target sourceType) (typedOperand, bool) {
	switch {
	case value.typ == "int" && target.text == "int64":
		n, ok := parseIntegerLiteral(value.literal)
		if !ok {
			return typedOperand{}, false
		}
		id := uint64(n)
		return typedOperand{typ: target.text, source: target, typeValue: &id}, true
	case (value.typ == "int" || value.typ == "float") && (target.text == "int" || target.text == "float"):
		// Explicit scalar casts of constants read the target carrier slot.
		// A constant in a different carrier has no value in that slot.
		value.literal = "0"
	case c.nominalAssignable(target.file, value.typ, target.text):
	default:
		return typedOperand{}, false
	}
	value.typ, value.source = target.text, target
	return value, true
}

func (c *graphCtx) runtimeCastTarget(target sourceType) bool {
	switch target.text {
	case "object", "bool", "int", "int64", "float", "string", "LocString", "Vector2", "Vector3", "Quaternion", "Color", "Type":
		return true
	}
	if _, _, _, ok := target.collection(); ok {
		return true
	}
	if _, ok := c.functionSignature(target); ok {
		return true
	}
	if c.bs.TypesByName[target.text] != 0 || len(c.visibleAliasTypes(target.file, target.text)) != 0 {
		return true
	}
	if c.enumScalar(target.file, target.text) != "" {
		return true
	}
	if c.enumElement(target.file, target.text) != "" {
		return true
	}
	_, ok := c.tupleDeclarationAt(target.file, target.text)
	return ok
}

func (v typedOperand) hasRuntimeValue() bool {
	return v.symbol.kind != 0 || v.call != nil || v.property != nil || v.graphField != nil ||
		v.collectionRead != nil || v.operator != nil || v.entity != ""
}

func (v typedOperand) isEntity() bool {
	return isEntity(v.typ) || v.enum != nil && isEntity(v.enumBase)
}

func unwrapTo(n *gnode, rule string) *gnode {
	for n != nil {
		if n.Rule == rule {
			return n
		}
		if len(n.Children) != 1 {
			break
		}
		n = n.Children[0]
	}
	return nil
}

func canAssign(want, actual string) bool {
	return actual != "" && (want == actual || want == "object" || (rootEntityType(want) && isEntity(actual)) ||
		(want == "Number" && numberType(actual)))
}

func numberType(typ string) bool { return typ == "int" || typ == "float" || typ == "Number" }

func rootEntityType(typ string) bool { return typ == "entity" || typ == "entity<Entity>" }

func (c *graphCtx) entityCast(value typedOperand, target string) bool {
	// A runtime caller or read keeps its operand under a typed entity
	// assertion. Literal conversions use a distinct wire representation.
	if !value.isEntity() && value.typ != "object" && !value.hasRuntimeValue() {
		return false
	}
	if rootEntityType(target) {
		return true
	}
	component, hasPrefix := strings.CutPrefix(target, "entity<")
	component, hasSuffix := strings.CutSuffix(component, ">")
	return hasPrefix && hasSuffix && c.componentType(component) != 0
}

func operandAssignable(want string, v typedOperand) bool {
	if canAssign(want, v.typ) || (want == "float" || want == "int64") && v.typ == "int" {
		return true
	}
	if enumAssignableTo(v, want) || v.enumBase != "" && v.enumBase == want || rootEntityType(want) && v.isEntity() {
		return true
	}
	_, _, _, collection := collectionTypes(want)
	return v.isNil && (isEntity(want) || collection)
}

func enumAssignableTo(value typedOperand, target string) bool {
	return value.enum != nil && (value.enum.isString && target == "string" || !value.enum.isString && target == "int")
}

func (c *graphCtx) callArgumentAssignable(f callable, p Param, value typedOperand) bool {
	want := p.Type
	if c.assignmentCompatibleAt(f.file, want, value) {
		return true
	}
	expected := sourceType{text: want, file: f.file, node: p.typeNode}
	if _, ok := c.functionSignature(expected); ok {
		return value.isNil || c.sameFunctionType(expected, value.source)
	}
	family, key, element, ok := collectionTypes(want)
	actual, _, _, known := collectionTypes(value.typ)
	if f.builtin && family == "List" && element == "object" && !known {
		_, tuple := c.tupleDeclarationAt(value.source.file, value.typ)
		return tuple
	}
	return f.builtin && ok && known && family == actual && element == "object" && (family == "List" || key == "object")
}

// The generic collection retains its element types in the binder, even
// when a FuncDefParam uses the erased collection type in the wire ABI.
func collectionTypes(typ string) (family, key, value string, ok bool) {
	family, args, found := strings.Cut(typ, "<")
	if !found || !strings.HasSuffix(args, ">") {
		return "", "", "", false
	}
	args = args[:len(args)-1]
	if family == "List" && args != "" {
		return family, "int", args, true
	}
	if family != "Map" {
		return "", "", "", false
	}
	depth := 0
	for i, r := range args {
		switch r {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 && i > 0 && i+1 < len(args) {
				return family, strings.TrimSpace(args[:i]), strings.TrimSpace(args[i+1:]), true
			}
		}
	}
	return "", "", "", false
}

func (c *graphCtx) resultType(expr *gnode) string {
	if v, ok := c.bindOperand(expr); ok {
		return v.typ
	}
	return ""
}

func primitiveLiteralType(s string) string {
	if s == "true" || s == "false" {
		return "bool"
	}
	if len(s) >= 2 && s[0] == s[len(s)-1] && (s[0] == '"' || s[0] == 0x60) {
		return "string"
	}
	if _, ok := parseIntegerLiteral(s); ok {
		return "int"
	}
	if _, ok := parseColorLiteral(s); ok {
		return "Color"
	}
	if strings.ContainsAny(s, ".eE") {
		if _, err := strconv.ParseFloat(s, 32); err == nil {
			return "float"
		}
	}
	return ""
}

func (c *graphCtx) bindCall(s callSyntax) (callIR, bool) {
	ir := callIR{position: s.position, mode: s.mode, receiver: s.receiver, indirect: s.indirect}
	outNames := map[string]bool{}
	type argumentGap struct {
		index int
		node  *gnode
	}
	var unbound []argumentGap
	for _, arg := range s.args {
		if arg.Rule == "outVarArgExpr" {
			q := findChild(arg, "qualifiedIdent")
			name := identOf(q)
			if name == "" || outNames[name] || c.scope == nil {
				return callIR{}, false
			}
			if _, exists := c.scope.values[name]; exists {
				return callIR{}, false
			}
			outNames[name] = true
			ir.operands = append(ir.operands, typedOperand{outName: name, position: c.pos(tokAt(q))})
			continue
		}
		val, ok := c.bindAfter(ir.inputPrefix(ir.operands), arg, "")
		if !ok {
			unbound = append(unbound, argumentGap{len(ir.operands), arg})
		}
		ir.operands = append(ir.operands, val)
	}
	args := ir.operands
	var matched []typedOperand
	found := false
	for _, f := range c.callCandidates(s) {
		if len(f.params) < len(args) || !c.acceptCallMode(f, s.mode) {
			continue
		}
		candidate := args
		if len(unbound) != 0 || len(f.params) > len(args) {
			candidate = append([]typedOperand(nil), args...)
			for _, gap := range unbound {
				p := f.params[gap.index]
				if value, ok := c.bindAfterType(ir.inputPrefix(candidate[:gap.index]), gap.node, sourceType{p.Type, f.file, p.typeNode}); ok {
					candidate[gap.index] = value
				}
			}
			for _, p := range f.params[len(args):] {
				if p.defaultExpr == nil || p.IsOut {
					break
				}
				value, ok := c.bindExpectedOperand(p.defaultExpr, p.Type)
				if !ok || (value.literal == "" && !value.isNil) {
					break
				}
				candidate = append(candidate, value)
			}
		}
		if len(candidate) != len(f.params) {
			continue
		}
		match := true
		for i, p := range f.params {
			operation := candidate[i]
			if p.Type == "" || (operation.outName != "") != p.IsOut || (!p.IsOut && !c.callArgumentAssignable(f, p, operation)) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		if found {
			return callIR{}, false
		}
		ir.target, found = f, true
		matched = candidate
	}
	if found {
		c.checkPlatform(ir.target.platform, ir.target.name, s.position)
		ir.operands = matched
		for i := range ir.operands {
			if ir.operands[i].outName != "" {
				p := ir.target.params[i]
				ir.operands[i].typ = p.Type
				ir.operands[i].source = sourceType{p.Type, ir.target.file, p.typeNode}
			}
		}
		if !c.validCallOutputs(ir) {
			return callIR{}, false
		}
		if ir.target.builtin && s.builtinPosition != "" {
			ir.position = s.builtinPosition
		}
	}
	return ir, found
}

func (ir callIR) inputReceiver() *typedOperand {
	if ir.indirect != nil {
		return ir.indirect
	}
	return ir.receiver
}

func (ir callIR) inputPrefix(args []typedOperand) []typedOperand {
	if receiver := ir.inputReceiver(); receiver != nil {
		return append([]typedOperand{*receiver}, args...)
	}
	return args
}

func (c *graphCtx) validCallOutputs(ir callIR) bool {
	var seen map[string]bool
	for out := range (typedOperand{call: &ir}).outputDeclarations() {
		if c.scope == nil || seen[out.outName] {
			return false
		}
		if _, duplicate := c.scope.values[out.outName]; duplicate {
			return false
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[out.outName] = true
	}
	return true
}

func (c *graphCtx) acceptCallMode(f callable, mode callMode) bool {
	switch mode {
	case callStart:
		return f.async
	case callWait:
		return f.async && c.asyncContext
	case callExpression:
		return !f.async && f.result != ""
	default:
		return !f.async || c.asyncContext
	}
}

// EventID alone does not prove that a dispatch carries the declared payload.
// Use the candidate declaration and the builtin's unique boxed-list parameter.
