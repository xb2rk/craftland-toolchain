package bind

import (
	"fmt"
	"strings"

	wire "craftland/compiler/internal/compwire"
	irpkg "craftland/compiler/internal/ir"
	"craftland/compiler/internal/loader"
	"craftland/compiler/internal/syntax"
)

type CollectionABI struct {
	Library, Read, Write, Erased string
	// Native signatures derived from stock header-decl constructors
	// (REA: ListGetElementHeaderDecl 0x834ba0, ListSetElementHeaderDecl
	// 0x834640, MapGetElementHeaderDecl 0x835560, MapSetElementHeaderDecl
	// 0x835000): parameter type-node
	// offsets identify List/Map erased receiver, int index for List,
	// object key/value for Map, object return for reads, none for writes.
	ReadParams, WriteParams []string
	ReadReturn, WriteReturn string
}

var CollectionAPIs = map[string]CollectionABI{
	"List": {Library: "List.fcc", Read: "ListGetElement", Write: "ListSetElement", Erased: "List<object>",
		ReadParams: []string{"List<object>", "int"}, ReadReturn: "object",
		WriteParams: []string{"List<object>", "int", "object"}},
	"Map": {Library: "Map.fcc", Read: "MapGetValue", Write: "SetElement", Erased: "Map<object, object>",
		ReadParams: []string{"Map<object, object>", "object"}, ReadReturn: "object",
		WriteParams: []string{"Map<object, object>", "object", "object"}},
}

func CallableMatchesSignature(cand loader.Callable, wantTypes []string, wantReturn string) bool {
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
	return ok && (family == "List" || family == "Map") && target.Builtin && target.File == CollectionAPIs[family].Library && target.Name == "New"
}

func (c *GraphCtx) bindCollectionRead(n *syntax.Node) (irpkg.CollectionReadIR, bool) {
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
		typ = syntax.SourceType{Text: base.Typ, File: c.File}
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
func (c *GraphCtx) collectionAPIID(spec CollectionABI, write bool) uint64 {
	name := spec.Read
	wantTypes, wantReturn := spec.ReadParams, spec.ReadReturn
	if write {
		name = spec.Write
		wantTypes, wantReturn = spec.WriteParams, spec.WriteReturn
	}
	mirrorID := c.BS.APIsByFile[spec.Library][name]
	var sigID uint64
	for _, cand := range c.BS.Callables[name] {
		if cand.File != spec.Library {
			continue
		}
		if !CallableMatchesSignature(cand, wantTypes, wantReturn) || cand.APIID != mirrorID {
			return 0
		}
		sigID = cand.APIID
	}
	if sigID != 0 {
		return sigID
	}
	return mirrorID
}

func (c *GraphCtx) lowerCollectionRead(n irpkg.CollectionReadIR) *wire.Msg {
	spec := CollectionAPIs[n.Family]
	id := c.collectionAPIID(spec, false)
	base, key := c.LowerOperand(n.Base), c.LowerOperand(n.Key)
	if id == 0 || base == nil || key == nil {
		c.unres("collection-Read:" + n.Family)
		return nil
	}
	return wire.Caller(n.Position, "Invoke "+spec.Read, id, []*wire.Msg{base, key}, nil)
}

// Capture dynamic address operands once, then use the same typed address
// for reading and writing the element. Native temp slots live to block exit.
func (c *GraphCtx) bindIndexedUpdate(ir *irpkg.AssignmentIR) bool {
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
			typ = syntax.SourceType{Text: value.Typ, File: c.File}
		}
		slot := c.NextSlot
		c.NextSlot++
		id := fmt.Sprintf("%s:$modify:%d", ir.Pos, slot-c.Scope.BaseSlot)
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

func (c *GraphCtx) lowerCollectionWrite(n irpkg.CollectionReadIR, pos string, v irpkg.TypedOperand) *wire.Msg {
	spec := CollectionAPIs[n.Family]
	id := c.collectionAPIID(spec, true)
	base, key, value := c.LowerOperand(n.Base), c.LowerOperand(n.Key), c.LowerOperand(v)
	if id == 0 || base == nil || key == nil || value == nil {
		c.unres("collection-write-abi:" + n.Family)
		return nil
	}
	return statementCaller(pos, "Invoke "+spec.Write, id, []*wire.Msg{base, key, value}, nil)
}

func (c *GraphCtx) bindCollectionLiteral(expr *syntax.Node, expected syntax.SourceType) (irpkg.TypedOperand, bool) {
	if n := unwrapTo(expr, syntax.KindMapV); n != nil {
		typ := syntax.TypeAt(findChild(n, syntax.KindMapT), c.File)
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
	typ := syntax.TypeAt(findChild(n, syntax.KindListT), c.File)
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
			typ = syntax.SourceType{Text: "List<object>", File: c.File}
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

func (c *GraphCtx) lowerMap(entries []irpkg.MapEntry) *wire.Msg {
	var keys, values []*wire.Msg
	for _, pair := range entries {
		k, v := c.LowerOperand(pair.Key), c.LowerOperand(pair.Value)
		if k == nil || v == nil {
			return nil
		}
		keys = append(keys, k)
		values = append(values, v)
	}
	return wire.NewMsg(map[int][]any{
		wire.VarValueFieldIsMap: wire.V64(1),
		wire.VarValueFieldMapValue: wire.Sub(wire.NewMsg(map[int][]any{
			wire.MapValueFieldKeys: wire.MsgsToAny(keys), wire.MapValueFieldValues: wire.MsgsToAny(values),
		})),
	})
}

// A local setter retains both the numeric slot and the declaration's
// debug identity. Modes are the same as project-property setters.
func (c *GraphCtx) lowerValueWrite(target irpkg.ValueSymbol, pos string, v irpkg.TypedOperand, assignment string) *wire.Msg {
	mode, ok := propertyAssignmentMode(target.Typ, assignment, c.Opcodes)
	if !ok || !c.assignmentCompatibleAt(target.Source.File, target.Typ, v) {
		c.unres("value-Write:" + pos + ":" + target.Name + ":" + target.Typ + assignment + v.Typ)
		return nil
	}
	rhs := c.LowerOperand(v)
	if rhs == nil {
		return nil
	}
	if target.Kind == irpkg.LocalSlot {
		return statementCaller(pos, "Invoke SetLocalVarByIndex", c.Opcodes.SetLocalVarByIndex, []*wire.Msg{
			wire.VarValueInt(int64(target.Slot)), rhs, wire.VarValueInt(mode), wire.VarValueString(target.Position),
		}, nil)
	}
	return statementCaller(pos, "Invoke SetSelfGraphProperty", c.Opcodes.SetSelfGraphProperty, []*wire.Msg{
		wire.VarValueString(target.Position), rhs, wire.VarValueInt(mode),
	}, nil)
}
