package compiler

import (
	"fmt"
	"strings"

	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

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

func (c *graphCtx) bindCollectionRead(n *syntax.Node) (irpkg.CollectionReadIR, bool) {
	if n == nil || n.Kind != syntax.KindExpression {
		return irpkg.CollectionReadIR{}, false
	}
	if len(n.Children) == 3 && n.Children[1].Tok == "." && n.Children[2].Kind == syntax.KindQualifiedIdent {
		return c.bindTupleField(n)
	}
	if len(n.Children) != 2 || n.Children[1].Kind != syntax.KindIndex {
		return irpkg.CollectionReadIR{}, false
	}
	index := n.Children[1]
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return irpkg.CollectionReadIR{}, false
	}
	typ := base.Source
	if typ.Text == "" {
		typ = syntax.SourceType{Text: base.Typ, File: c.file}
	}
	family, keyType, valueType, ok := typ.Collection()
	if !ok {
		return irpkg.CollectionReadIR{}, false
	}
	key, ok := c.bindAfterType([]irpkg.TypedOperand{base}, findChild(index, syntax.KindExpression), keyType)
	if !ok || !c.assignmentCompatibleAt(keyType.File, keyType.Text, key) {
		return irpkg.CollectionReadIR{}, false
	}
	return irpkg.CollectionReadIR{Family: family, Typ: valueType.Text, Position: c.pos(tokAt(index)), Base: base, Key: key, Source: valueType}, true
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

func (c *graphCtx) lowerCollectionRead(n irpkg.CollectionReadIR) *wire.Msg {
	spec := collectionAPIs[n.Family]
	id := c.collectionAPIID(spec, false)
	base, key := c.lowerOperand(n.Base), c.lowerOperand(n.Key)
	if id == 0 || base == nil || key == nil {
		c.unres("collection-read:" + n.Family)
		return nil
	}
	return caller(n.Position, "Invoke "+spec.read, id, []*wire.Msg{base, key}, nil)
}

// Capture dynamic address operands once, then use the same typed address
// for reading and writing the element. Native temp slots live to block exit.
func (c *graphCtx) bindIndexedUpdate(ir *irpkg.AssignmentIR) bool {
	n := ir.Index
	if !c.assignmentCompatibleAt(n.Source.File, n.Typ, ir.Value) {
		c.unres("indexed update:" + ir.Pos)
		return false
	}
	capture := func(value irpkg.TypedOperand) irpkg.TypedOperand {
		if value.Literal != "" || value.Enum != nil || value.IsNil {
			return value
		}
		typ := value.Source
		if typ.Text == "" {
			typ = syntax.SourceType{Text: value.Typ, File: c.file}
		}
		slot := c.nextSlot
		c.nextSlot++
		id := fmt.Sprintf("%s:$modify:%d", ir.Pos, slot-c.scope.BaseSlot)
		ir.Locals = append(ir.Locals, irpkg.LocalIR{Pos: ir.Pos, Type: typ, Declaration: id, Value: value})
		return irpkg.TypedOperand{
			Typ: typ.Text, Source: typ, Position: ir.Pos,
			Symbol: irpkg.ValueSymbol{Kind: irpkg.LocalSlot, Typ: typ.Text, Source: typ, Position: id, Slot: slot},
		}
	}
	n.Base, n.Key = capture(n.Base), capture(n.Key)
	current := irpkg.TypedOperand{Typ: n.Typ, Source: n.Source, CollectionRead: n}
	operator, _ := strings.CutSuffix(ir.Assignment, "=")
	value, ok := c.bindCompoundOperator(operator, ir.Pos, ir.Pos, current, ir.Value)
	if !ok || !c.assignmentCompatibleAt(n.Source.File, n.Typ, value) {
		c.unres("indexed update:" + ir.Pos)
		return false
	}
	ir.Value = value
	ir.Assignment = "="
	return true
}

func (c *graphCtx) lowerCollectionWrite(n irpkg.CollectionReadIR, pos string, v irpkg.TypedOperand) *wire.Msg {
	spec := collectionAPIs[n.Family]
	id := c.collectionAPIID(spec, true)
	base, key, value := c.lowerOperand(n.Base), c.lowerOperand(n.Key), c.lowerOperand(v)
	if id == 0 || base == nil || key == nil || value == nil {
		c.unres("collection-write-abi:" + n.Family)
		return nil
	}
	return statementCaller(pos, "Invoke "+spec.write, id, []*wire.Msg{base, key, value}, nil)
}

func (c *graphCtx) bindCollectionLiteral(expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	if n := unwrapTo(expr, syntax.KindMapV); n != nil {
		typ := syntax.TypeAt(findChild(n, syntax.KindMapT), c.file)
		if typ.Text == "" {
			typ = expected
		}
		family, keyType, valueType, ok := typ.Collection()
		if !ok || family != "Map" {
			return irpkg.TypedOperand{}, false
		}
		out := irpkg.TypedOperand{Typ: typ.Text, Source: typ, Entries: []irpkg.MapEntry{}}
		for _, entry := range findChildren(findChild(n, syntax.KindMapLiteralList), syntax.KindMapLiteralListItem) {
			operands := findChildren(entry, syntax.KindExpression)
			if len(operands) != 2 {
				return irpkg.TypedOperand{}, false
			}
			k, keyOK := c.bindTypedValue(operands[0], keyType)
			v, valueOK := c.bindTypedValue(operands[1], valueType)
			if !keyOK || !valueOK {
				return irpkg.TypedOperand{}, false
			}
			out.Entries = append(out.Entries, irpkg.MapEntry{Key: k, Value: v})
		}
		return out, true
	}
	n := unwrapTo(expr, syntax.KindListV)
	if n == nil {
		return irpkg.TypedOperand{}, false
	}
	typ := syntax.TypeAt(findChild(n, syntax.KindListT), c.file)
	items := findChildren(findChild(n, syntax.KindLiteralList), syntax.KindExpression)
	if typ.Text == "" {
		typ = expected
		// Empty braces use the list grammar alternative even in Map context.
		if family, _, _, ok := typ.Collection(); ok && family == "Map" && len(items) == 0 {
			return irpkg.TypedOperand{Typ: typ.Text, Source: typ, Entries: []irpkg.MapEntry{}}, true
		}
		if len(items) == 0 && typ.Text == "" {
			return irpkg.TypedOperand{}, false
		}
		if typ.Text == "object" {
			typ = syntax.SourceType{Text: "List<object>", File: c.file}
		}
	}
	family, _, element, ok := typ.Collection()
	if !ok || family != "List" {
		return irpkg.TypedOperand{}, false
	}
	out := irpkg.TypedOperand{Typ: typ.Text, Source: typ, List: []irpkg.TypedOperand{}}
	for _, item := range items {
		v, ok := c.bindTypedValue(item, element)
		if !ok {
			return irpkg.TypedOperand{}, false
		}
		out.List = append(out.List, v)
	}
	return out, true
}

func (c *graphCtx) lowerMap(entries []irpkg.MapEntry) *wire.Msg {
	var keys, values []*wire.Msg
	for _, pair := range entries {
		k, v := c.lowerOperand(pair.Key), c.lowerOperand(pair.Value)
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
func (c *graphCtx) lowerValueWrite(target irpkg.ValueSymbol, pos string, v irpkg.TypedOperand, assignment string) *wire.Msg {
	mode, ok := propertyAssignmentMode(target.Typ, assignment)
	if !ok || !c.assignmentCompatibleAt(target.Source.File, target.Typ, v) {
		c.unres("value-write:" + pos + ":" + target.Name + ":" + target.Typ + assignment + v.Typ)
		return nil
	}
	rhs := c.lowerOperand(v)
	if rhs == nil {
		return nil
	}
	if target.Kind == irpkg.LocalSlot {
		return statementCaller(pos, "Invoke SetLocalVarByIndex", opSetLocalVarByIndex, []*wire.Msg{
			intVal(int64(target.Slot)), rhs, intVal(mode), strVal(target.Position),
		}, nil)
	}
	return statementCaller(pos, "Invoke SetSelfGraphProperty", opSetSelfGraphProperty, []*wire.Msg{
		strVal(target.Position), rhs, intVal(mode),
	}, nil)
}
