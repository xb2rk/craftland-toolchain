package compiler

import (
	"fmt"
	"strings"

	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

type collectionReadIR struct {
	family, typ, position string
	base, key             typedOperand
	source                syntax.SourceType
}

type collectionABI struct {
	library, read, write, erased string
	// Native signatures derived from stock header-decl constructors
	// (REA: ListGetElementHeaderDecl 0x834ba0, ListSetElementHeaderDecl
	// 0x834640, MapGetElementHeaderDecl 0x835560, MapSetElementHeaderDecl
	// 0x835000): parameter type-node
	// offsets identify List/Map erased receiver, int index for List,
	// object key/value for Map, object return for reads, none for writes.
	readParams, writeParams []string
	readReturn, writeReturn string
}

var collectionAPIs = map[string]collectionABI{
	"List": {library: "List.fcc", read: "ListGetElement", write: "ListSetElement", erased: "List<object>",
		readParams: []string{"List<object>", "int"}, readReturn: "object",
		writeParams: []string{"List<object>", "int", "object"}},
	"Map": {library: "Map.fcc", read: "MapGetValue", write: "SetElement", erased: "Map<object, object>",
		readParams: []string{"Map<object, object>", "object"}, readReturn: "object",
		writeParams: []string{"Map<object, object>", "object", "object"}},
}

func callableMatchesSignature(cand loader.Callable, wantTypes []string, wantReturn string) bool {
	if len(cand.Params) != len(wantTypes) || cand.Result != wantReturn {
		return false
	}
	for i, p := range cand.Params {
		if p.Type != wantTypes[i] || p.IsOut {
			return false
		}
	}
	return true
}

func collectionConstructorFits(typ string, target loader.Callable) bool {
	family, _, _, ok := syntax.CollectionTypes(typ)
	// List.New supplies an untyped container. A read or clone of an
	// existing List<object> keeps its object element type.
	return ok && (family == "List" || family == "Map") && target.Builtin && target.File == collectionAPIs[family].library && target.Name == "New"
}

func (c *graphCtx) bindCollectionRead(n *syntax.Node) (collectionReadIR, bool) {
	if n == nil || n.Kind != syntax.KindExpression {
		return collectionReadIR{}, false
	}
	if len(n.Children) == 3 && n.Children[1].Tok == "." && n.Children[2].Kind == syntax.KindQualifiedIdent {
		return c.bindTupleField(n)
	}
	if len(n.Children) != 2 || n.Children[1].Kind != syntax.KindIndex {
		return collectionReadIR{}, false
	}
	index := n.Children[1]
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return collectionReadIR{}, false
	}
	typ := base.source
	if typ.Text == "" {
		typ = syntax.SourceType{Text: base.typ, File: c.file}
	}
	family, keyType, valueType, ok := typ.Collection()
	if !ok {
		return collectionReadIR{}, false
	}
	key, ok := c.bindAfterType([]typedOperand{base}, findChild(index, syntax.KindExpression), keyType)
	if !ok || !c.assignmentCompatibleAt(keyType.File, keyType.Text, key) {
		return collectionReadIR{}, false
	}
	return collectionReadIR{family: family, typ: valueType.Text, position: c.pos(tokAt(index)), base: base, key: key, source: valueType}, true
}

// collectionAPIID resolves a collection intrinsic by signature when a
// source declaration exists, falling back to the pinned mirror entry
// for native APIs that have no .fcc declaration (e.g. ListGetElement
// exists only in BuiltinSymbol.json). A declared candidate whose
// shape disagrees with the erased receiver fails closed.
func (c *graphCtx) collectionAPIID(spec collectionABI, write bool) uint64 {
	name := spec.read
	wantTypes, wantReturn := spec.readParams, spec.readReturn
	if write {
		name = spec.write
		wantTypes, wantReturn = spec.writeParams, spec.writeReturn
	}
	mirrorID := c.bs.APIsByFile[spec.library][name]
	var sigID uint64
	for _, cand := range c.bs.Callables[name] {
		if cand.File != spec.library {
			continue
		}
		if !callableMatchesSignature(cand, wantTypes, wantReturn) || cand.APIID != mirrorID {
			return 0
		}
		sigID = cand.APIID
	}
	if sigID != 0 {
		return sigID
	}
	return mirrorID
}

func (c *graphCtx) lowerCollectionRead(n collectionReadIR) *wire.Msg {
	spec := collectionAPIs[n.family]
	id := c.collectionAPIID(spec, false)
	base, key := c.lowerOperand(n.base), c.lowerOperand(n.key)
	if id == 0 || base == nil || key == nil {
		c.unres("collection-read:" + n.family)
		return nil
	}
	return caller(n.position, "Invoke "+spec.read, id, []*wire.Msg{base, key}, nil)
}

// Capture dynamic address operands once, then use the same typed address
// for reading and writing the element. Native temp slots live to block exit.
func (c *graphCtx) bindIndexedUpdate(ir *assignmentIR) bool {
	n := ir.index
	if !c.assignmentCompatibleAt(n.source.File, n.typ, ir.value) {
		c.unres("indexed update:" + ir.pos)
		return false
	}
	capture := func(value typedOperand) typedOperand {
		if value.literal != "" || value.enum != nil || value.isNil {
			return value
		}
		typ := value.source
		if typ.Text == "" {
			typ = syntax.SourceType{Text: value.typ, File: c.file}
		}
		slot := c.nextSlot
		c.nextSlot++
		id := fmt.Sprintf("%s:$modify:%d", ir.pos, slot-c.scope.baseSlot)
		ir.locals = append(ir.locals, localIR{pos: ir.pos, typ: typ, declaration: id, value: value})
		return typedOperand{
			typ: typ.Text, source: typ, position: ir.pos,
			symbol: valueSymbol{kind: localSlot, typ: typ.Text, source: typ, position: id, slot: slot},
		}
	}
	n.base, n.key = capture(n.base), capture(n.key)
	current := typedOperand{typ: n.typ, source: n.source, collectionRead: n}
	operator, _ := strings.CutSuffix(ir.assignment, "=")
	value, ok := c.bindCompoundOperator(operator, ir.pos, ir.pos, current, ir.value)
	if !ok || !c.assignmentCompatibleAt(n.source.File, n.typ, value) {
		c.unres("indexed update:" + ir.pos)
		return false
	}
	ir.value = value
	ir.assignment = "="
	return true
}

func (c *graphCtx) lowerCollectionWrite(n collectionReadIR, pos string, v typedOperand) *wire.Msg {
	spec := collectionAPIs[n.family]
	id := c.collectionAPIID(spec, true)
	base, key, value := c.lowerOperand(n.base), c.lowerOperand(n.key), c.lowerOperand(v)
	if id == 0 || base == nil || key == nil || value == nil {
		c.unres("collection-write-abi:" + n.family)
		return nil
	}
	return statementCaller(pos, "Invoke "+spec.write, id, []*wire.Msg{base, key, value}, nil)
}

type mapEntry struct {
	key, value typedOperand
}

func (c *graphCtx) bindCollectionLiteral(expr *syntax.Node, expected syntax.SourceType) (typedOperand, bool) {
	if n := unwrapTo(expr, syntax.KindMapV); n != nil {
		typ := syntax.TypeAt(findChild(n, syntax.KindMapT), c.file)
		if typ.Text == "" {
			typ = expected
		}
		family, keyType, valueType, ok := typ.Collection()
		if !ok || family != "Map" {
			return typedOperand{}, false
		}
		out := typedOperand{typ: typ.Text, source: typ, entries: []mapEntry{}}
		for _, entry := range findChildren(findChild(n, syntax.KindMapLiteralList), syntax.KindMapLiteralListItem) {
			operands := findChildren(entry, syntax.KindExpression)
			if len(operands) != 2 {
				return typedOperand{}, false
			}
			k, keyOK := c.bindTypedValue(operands[0], keyType)
			v, valueOK := c.bindTypedValue(operands[1], valueType)
			if !keyOK || !valueOK {
				return typedOperand{}, false
			}
			out.entries = append(out.entries, mapEntry{k, v})
		}
		return out, true
	}
	n := unwrapTo(expr, syntax.KindListV)
	if n == nil {
		return typedOperand{}, false
	}
	typ := syntax.TypeAt(findChild(n, syntax.KindListT), c.file)
	items := findChildren(findChild(n, syntax.KindLiteralList), syntax.KindExpression)
	if typ.Text == "" {
		typ = expected
		// Empty braces use the list grammar alternative even in Map context.
		if family, _, _, ok := typ.Collection(); ok && family == "Map" && len(items) == 0 {
			return typedOperand{typ: typ.Text, source: typ, entries: []mapEntry{}}, true
		}
		if len(items) == 0 && typ.Text == "" {
			return typedOperand{}, false
		}
		if typ.Text == "object" {
			typ = syntax.SourceType{Text: "List<object>", File: c.file}
		}
	}
	family, _, element, ok := typ.Collection()
	if !ok || family != "List" {
		return typedOperand{}, false
	}
	out := typedOperand{typ: typ.Text, source: typ, list: []typedOperand{}}
	for _, item := range items {
		v, ok := c.bindTypedValue(item, element)
		if !ok {
			return typedOperand{}, false
		}
		out.list = append(out.list, v)
	}
	return out, true
}

func (c *graphCtx) lowerMap(entries []mapEntry) *wire.Msg {
	var keys, values []*wire.Msg
	for _, pair := range entries {
		k, v := c.lowerOperand(pair.key), c.lowerOperand(pair.value)
		if k == nil || v == nil {
			return nil
		}
		keys = append(keys, k)
		values = append(values, v)
	}
	return msg(map[int][]any{
		wire.VarValueFieldIsMap: v64(1),
		wire.VarValueFieldMapValue: sub(msg(map[int][]any{
			wire.MapValueFieldKeys: msgsToAny(keys), wire.MapValueFieldValues: msgsToAny(values),
		})),
	})
}

// A local setter retains both the numeric slot and the declaration's
// debug identity. Modes are the same as project-property setters.
func (c *graphCtx) lowerValueWrite(target valueSymbol, pos string, v typedOperand, assignment string) *wire.Msg {
	mode, ok := propertyAssignmentMode(target.typ, assignment)
	if !ok || !c.assignmentCompatibleAt(target.source.File, target.typ, v) {
		c.unres("value-write:" + pos + ":" + target.name + ":" + target.typ + assignment + v.typ)
		return nil
	}
	rhs := c.lowerOperand(v)
	if rhs == nil {
		return nil
	}
	if target.kind == localSlot {
		return statementCaller(pos, "Invoke SetLocalVarByIndex", opSetLocalVarByIndex, []*wire.Msg{
			intVal(int64(target.slot)), rhs, intVal(mode), strVal(target.position),
		}, nil)
	}
	return statementCaller(pos, "Invoke SetSelfGraphProperty", opSetSelfGraphProperty, []*wire.Msg{
		strVal(target.position), rhs, intVal(mode),
	}, nil)
}
