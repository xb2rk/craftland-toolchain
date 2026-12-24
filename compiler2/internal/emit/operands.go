package emit

import (
	"fmt"
	"strconv"
	"strings"

	"craftland/compiler2/internal/cliteral"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/contract"
	"craftland/compiler2/internal/ir"
)

// Operand lowering: bound IR operands become VarValue messages.
// Non-constant operands wrap their FuncCaller in a FuncValue;
// constants encode directly. Expected-type contexts (typed slots)
// re-carry literals the way stock's literal cast does.

func (e *emitter) operand(op *ir.Operand) (*compwire.Message, error) {
	return e.operandFor(op, ir.TypeRef{})
}

// operandFor encodes op, using expected (when non-zero) to re-carry
// literal constants into the expected carrier.
func (e *emitter) operandFor(op *ir.Operand, expected ir.TypeRef) (*compwire.Message, error) {
	if op == nil {
		return nil, fmt.Errorf("emit: nil operand")
	}
	switch op.Kind {
	case ir.OpLit:
		// Enum-typed int literals box when the enum's carrier is
		// int64 or its type is an int64-backed identity (Type /
		// EventID / Property pins); assembly enum items never box.
		if op.Lit == ir.LitInt && expected.IsZero() &&
			(op.Type.Carrier == "int64" || e.boxedIdentity(op.Type)) {
			n, err := cliteral.Int(op.Text)
			if err != nil {
				return nil, fmt.Errorf("emit: bad int literal %q: %v", op.Text, err)
			}
			return int64Value(uint64(n)), nil
		}
		return e.litForExpected(op, expected)
	case ir.OpName:
		return e.nameOperand(op)
	case ir.OpMember:
		return e.memberOperand(op)
	case ir.OpGenericAccess:
		// `entity<T>` is a typed view of the same value: the wire
		// encoding is the target's (prop resolution happened in
		// bind and travels on the enclosing member operand).
		if op.Target == nil {
			return nil, fmt.Errorf("emit: generic-access operand without target at %s", e.pos(op.Span))
		}
		return e.operand(op.Target)
	case ir.OpCall:
		c, err := e.lowerCall(op)
		if err != nil {
			return nil, err
		}
		return funcValue(c), nil
	case ir.OpIndex:
		return e.indexOperand(op)
	case ir.OpComposite:
		return e.compositeOperand(op)
	case ir.OpUnary:
		return e.unaryOperand(op)
	case ir.OpBinary:
		c, err := e.binaryOperand(op)
		if err != nil {
			return nil, err
		}
		return funcValue(c), nil
	case ir.OpCast:
		return e.castOperand(op)
	case ir.OpTypeOf:
		if op.RefType == nil {
			return nil, fmt.Errorf("emit: typeof without referenced type at %s", e.pos(op.Span))
		}
		return boxedTypeValue(storageID(*op.RefType)), nil
	case ir.OpOutVar:
		return strValue(e.pos(op.DeclSpan)), nil
	case ir.OpFuncLit:
		return nil, fmt.Errorf("emit: anonymous function operand at %s (V4.4)", e.pos(op.Span))
	}
	return nil, fmt.Errorf("emit: unsupported operand kind %s at %s", op.Kind, e.pos(op.Span))
}

func (e *emitter) nameOperand(op *ir.Operand) (*compwire.Message, error) {
	switch {
	case op.IsLocal:
		rd, err := e.opcode("GetLocalVarByIndex")
		if err != nil {
			return nil, err
		}
		c := e.caller(e.pos(op.Span), "Invoke GetLocalVarByIndex", rd,
			[]*compwire.Message{intValue(int64(op.Slot)), strValue(e.pos(op.DeclSpan))}, nil)
		return funcValue(c), nil
	case op.IsField:
		rd, err := e.opcode("GetSelfGraphProperty")
		if err != nil {
			return nil, err
		}
		c := e.caller(e.pos(op.Span), "Invoke GetSelfGraphProperty", rd,
			[]*compwire.Message{strValue(e.pos(op.DeclSpan))}, nil)
		return funcValue(c), nil
	case op.EventID != 0:
		return int64Value(op.EventID), nil
	case op.Name == "thisEntity":
		c, err := e.runtimeEntity("thisEntity", op.Span)
		if err != nil {
			return nil, err
		}
		return funcValue(c), nil
	case op.Name == "globalEntity":
		c, err := e.runtimeEntity("globalEntity", op.Span)
		if err != nil {
			return nil, err
		}
		return funcValue(c), nil
	case op.Call != nil:
		return nil, fmt.Errorf("emit: function %s used as a value at %s (V4.4)", op.Name, e.pos(op.Span))
	}
	return nil, fmt.Errorf("emit: unresolved name operand %q at %s", op.Name, e.pos(op.Span))
}

// runtimeEntity builds the ThisEntity/GetGlobalEntity caller with
// its interned runtime type as ReturnType when registered.
func (e *emitter) runtimeEntity(name string, span contract.Span) (*compwire.Message, error) {
	opName, label := "ThisEntity", "Invoke ThisEntity"
	if name == "globalEntity" {
		opName, label = "GlobalEntity", "Invoke GetGlobalEntity"
	}
	op, err := e.opcode(opName)
	if err != nil {
		return nil, err
	}
	c := e.caller(e.pos(span), label, op, nil, nil)
	if id := e.in.DerivedIDs["runtime:"+name]; id != 0 {
		c.SetVar(compwire.FuncCallerFieldReturnType, id)
	}
	return c, nil
}

// graphFieldAddress builds the shared Get/SetGraphProperty
// operand prefix: [receiver, graphID, fieldAddress]. EditorGen
// graphs address by registration ID + member registration ID;
// project graphs by blob ID + declaration position. A nil
// receiver rides the global entity keyed by recvSpan.
func (e *emitter) graphFieldAddress(gf *ir.GraphFieldTarget, recvSpan contract.Span) ([]*compwire.Message, error) {
	var receiver *compwire.Message
	var err error
	if gf.Receiver != nil {
		receiver, err = e.operand(gf.Receiver)
		if err != nil {
			return nil, err
		}
	} else {
		recv, err := e.runtimeEntity("globalEntity", recvSpan)
		if err != nil {
			return nil, err
		}
		receiver = funcValue(recv)
	}
	fieldParam := gf.FieldPos
	if gf.MemberID != "" {
		fieldParam = gf.MemberID
	}
	return []*compwire.Message{receiver, strValue(gf.GraphID), strValue(fieldParam)}, nil
}

func (e *emitter) memberOperand(op *ir.Operand) (*compwire.Message, error) {
	if op.GraphField != nil {
		gf := op.GraphField
		recvSpan := gf.DotSpan
		if recvSpan.Line == 0 {
			recvSpan = e.tokSpan(op)
		}
		addr, err := e.graphFieldAddress(gf, recvSpan)
		if err != nil {
			return nil, err
		}
		typ, err := e.opcode("GetGraphField")
		if err != nil {
			return nil, err
		}
		// Caller ID: name token for static/editor access (no
		// receiver operand), dot token for instance access.
		callerSpan := gf.NameSpan
		if gf.Receiver != nil {
			callerSpan = gf.DotSpan
		}
		if callerSpan.Line == 0 {
			callerSpan = e.tokSpan(op)
		}
		c := e.caller(e.pos(callerSpan), "Invoke GetGraphProperty", typ, addr, nil)
		return funcValue(c), nil
	}
	if op.Prop == nil {
		return nil, fmt.Errorf("emit: member access %s at %s has no resolved property (V4.4)", op.Name, e.pos(op.Span))
	}
	host, err := e.operand(op.Target)
	if err != nil {
		return nil, err
	}
	apiName, err := e.intrinsic("replication.get")
	if err != nil {
		return nil, err
	}
	id, ok := e.uniqueAPI(apiName)
	if !ok {
		return nil, fmt.Errorf("emit: %s API not in mirror", apiName)
	}
	c := e.caller(e.opPos(op), "Invoke "+apiName, id,
		[]*compwire.Message{host, int64Value(uint64(op.Prop.ID))}, nil)
	return funcValue(c), nil
}

func (e *emitter) indexOperand(op *ir.Operand) (*compwire.Message, error) {
	family, apiName, err := e.collectionReadSpec(op)
	if err != nil {
		return nil, err
	}
	base, err := e.operand(op.Target)
	if err != nil {
		return nil, err
	}
	key, err := e.operand(op.Index)
	if err != nil {
		return nil, err
	}
	c := e.caller(e.opPos(op), "Invoke "+apiName, e.collectionAPIID(family, apiName),
		[]*compwire.Message{base, key}, nil)
	if c == nil {
		return nil, fmt.Errorf("emit: collection read API %s missing at %s", apiName, e.pos(op.Span))
	}
	return funcValue(c), nil
}

// intrinsic resolves a purpose key to its mirror API name.
func (e *emitter) intrinsic(key string) (string, error) {
	name, ok := e.in.Intrinsics[key]
	if !ok || name == "" {
		return "", fmt.Errorf("emit: descriptor has no intrinsic %q", key)
	}
	return name, nil
}

// collectionReadSpec maps an index operand's target type to its
// collection family and intrinsic API name from descriptor data.
func (e *emitter) collectionReadSpec(op *ir.Operand) (family, apiName string, err error) {
	if op.Target == nil {
		return "", "", fmt.Errorf("emit: index operand without target at %s", e.pos(op.Span))
	}
	if op.Target.Type.Kind == ir.TypeTuple {
		// Tuple fields address through the List ABI by slot.
		name, err := e.intrinsic("collection.list.read")
		if err != nil {
			return "", "", err
		}
		return "List", name, nil
	}
	head := op.Target.Type.Head
	switch head {
	case "List", "Map":
		name, err := e.intrinsic("collection." + strings.ToLower(head) + ".read")
		if err != nil {
			return "", "", err
		}
		return head, name, nil
	}
	return "", "", fmt.Errorf("emit: index into non-collection type %s at %s (V4.4)", op.Target.Type.Text, e.pos(op.Span))
}

// collectionAPIID resolves an intrinsic by library table.
func (e *emitter) collectionAPIID(family, apiName string) uint64 {
	lib := family + ".fcc"
	if m, ok := e.in.LibraryAPIs[lib]; ok {
		return m[apiName]
	}
	return 0
}

// uniqueAPI resolves an API expected to have one mirror identity.
func (e *emitter) uniqueAPI(name string) (uint64, bool) {
	var id uint64
	found := false
	for _, m := range e.in.LibraryAPIs {
		if v, ok := m[name]; ok && v != 0 {
			if found && v != id {
				return 0, false
			}
			id, found = v, true
		}
	}
	return id, found
}

func (e *emitter) compositeOperand(op *ir.Operand) (*compwire.Message, error) {
	if op.Type.Kind != ir.TypeTuple {
		for _, el := range op.Elems {
			if el.Key != nil && el.Key.Kind == ir.OpName && el.Key.Type.IsZero() && el.Key.Type.Head == "" {
				return nil, fmt.Errorf("emit: named composite entries without tuple type at %s", e.pos(op.Span))
			}
		}
	}
	return compositeWith(op, e.operand)
}

// assignmentMode returns the wire mode for a compound assignment
// operator (0 for plain "="), from descriptor data.
func (e *emitter) assignmentMode(assignment string) (int64, bool) {
	if assignment == "=" {
		return 0, true
	}
	if !strings.HasSuffix(assignment, "=") {
		return 0, false
	}
	spec, ok := e.in.BinaryOps[strings.TrimSuffix(assignment, "=")]
	if !ok {
		return 0, false
	}
	return spec.Selector, true
}

func (e *emitter) binaryOperand(op *ir.Operand) (*compwire.Message, error) {
	spec, ok := e.in.BinaryOps[op.Op]
	if !ok {
		return nil, fmt.Errorf("emit: unknown binary operator %q at %s", op.Op, e.pos(op.Span))
	}
	left, err := e.operand(op.Left)
	if err != nil {
		return nil, err
	}
	right, err := e.operand(op.Right)
	if err != nil {
		return nil, err
	}
	// String concatenation has its own intrinsic.
	if op.Op == "+" && (op.Left.Type.Carrier == "string" || op.Right.Type.Carrier == "string") {
		apiName, err := e.intrinsic("string.concat")
		if err != nil {
			return nil, err
		}
		id, ok := e.uniqueAPI(apiName)
		if !ok {
			return nil, fmt.Errorf("emit: %s API not in mirror at %s", apiName, e.pos(op.Span))
		}
		c := e.caller(e.opPos(op), "Invoke "+apiName, id,
			[]*compwire.Message{left, right}, nil)
		c.SetVar(compwire.FuncCallerFieldReturnType, e.pin("string"))
		return c, nil
	}
	typ, err := e.opcode(spec.Opcode)
	if err != nil {
		return nil, err
	}
	var name string
	var ret uint64
	switch spec.Opcode {
	case "Compare":
		name, ret = "Invoke Compare", e.pin("bool")
	case "Arithmetic":
		name, ret = "Invoke Arithmetic", e.pin("Number")
	case "BitwiseCommon":
		name, ret = "Invoke BitwiseCommon", e.pin("int")
	}
	var params []*compwire.Message
	if spec.SelectorLast {
		params = []*compwire.Message{left, right, intValue(spec.Selector)}
	} else {
		params = []*compwire.Message{left, intValue(spec.Selector), right}
	}
	idPos := e.opPos(op)
	if spec.SelectorLast {
		// Stock keys bitwise callers by the left operand's first
		// token, not the operator (proven by control parity).
		idPos = e.pos(op.Left.Span)
	}
	c := e.caller(idPos, name, typ, params, nil)
	c.SetVar(compwire.FuncCallerFieldReturnType, ret)
	return c, nil
}

func (e *emitter) unaryOperand(op *ir.Operand) (*compwire.Message, error) {
	if op.Postfix {
		return nil, fmt.Errorf("emit: postfix %s as a value at %s (statement form only)", op.Op, e.pos(op.Span))
	}
	switch op.Op {
	case "!":
		v, err := e.operand(op.Operand)
		if err != nil {
			return nil, err
		}
		typ, err := e.opcode("Not")
		if err != nil {
			return nil, err
		}
		c := e.caller(e.opPos(op), "Invoke Not", typ, []*compwire.Message{v}, nil)
		c.SetVar(compwire.FuncCallerFieldReturnType, e.pin("bool"))
		return funcValue(c), nil
	case "-":
		// Literal negation folds into the literal text; anything
		// else lowers to multiplication by -1 (stock shape).
		if op.Operand != nil && op.Operand.Kind == ir.OpLit &&
			(op.Operand.Lit == ir.LitInt || op.Operand.Lit == ir.LitFloat) {
			neg := *op.Operand
			neg.Text = "-" + neg.Text
			return e.litForExpected(&neg, op.Type)
		}
		v, err := e.operand(op.Operand)
		if err != nil {
			return nil, err
		}
		typ, err := e.opcode("Arithmetic")
		if err != nil {
			return nil, err
		}
		c := e.caller(e.opPos(op), "Invoke Arithmetic", typ,
			[]*compwire.Message{intValue(-1), intValue(3), v}, nil)
		c.SetVar(compwire.FuncCallerFieldReturnType, e.pin("Number"))
		return funcValue(c), nil
	case "+":
		return e.operand(op.Operand)
	}
	return nil, fmt.Errorf("emit: unsupported unary operator %q at %s", op.Op, e.pos(op.Span))
}

func (e *emitter) castOperand(op *ir.Operand) (*compwire.Message, error) {
	if op.RefType == nil {
		return nil, fmt.Errorf("emit: cast without target type at %s", e.pos(op.Span))
	}
	if op.Operand != nil && op.Operand.Kind == ir.OpLit {
		return e.litForExpected(op.Operand, *op.RefType)
	}
	// Runtime casts are erased: the value representation does not
	// change, only its bound type (already carried by the IR).
	return e.operand(op.Operand)
}

// boxedIdentity reports whether t is one of the int64-backed
// identity types whose values box on the wire.
func (e *emitter) boxedIdentity(t ir.TypeRef) bool {
	id := t.ID()
	if id == 0 {
		return false
	}
	return id == e.pin("Type") || id == e.pin("EventID") || id == e.pin("Property")
}

// litCarrier maps a literal kind to its carrier name.
func litCarrier(lit ir.LitKind) string {
	switch lit {
	case ir.LitInt:
		return "int"
	case ir.LitFloat:
		return "float"
	case ir.LitString, ir.LitRawString:
		return "string"
	case ir.LitBool:
		return "bool"
	case ir.LitColor:
		return "Color"
	}
	return "object"
}

// litForExpected encodes a literal operand for a typed slot,
// re-carrying across carriers the way stock's literal cast does:
// same carrier keeps the value, int/float cross-reads the zero of
// the target slot, int64 boxes, BigFloat re-expresses decimally,
// any other carrier mismatch reads the target carrier's zero.
func (e *emitter) litForExpected(op *ir.Operand, expected ir.TypeRef) (*compwire.Message, error) {
	if expected.IsZero() || expected.Carrier == "" {
		return litValue(op)
	}
	lit := litCarrier(op.Lit)
	target := expected.Carrier
	switch {
	case target == "BigFloat" && (lit == "int" || lit == "float"):
		return bigFloatValue(op.Text)
	case target == "int64" && lit == "int":
		n, err := cliteral.Int(op.Text)
		if err != nil {
			return nil, fmt.Errorf("emit: bad int64 literal %q: %v", op.Text, err)
		}
		return int64Value(uint64(n)), nil
	case target == lit:
		return litValue(op)
	case (target == "int" || target == "float") && (lit == "int" || lit == "float"):
		return zeroWireValue(target), nil
	case target != "":
		return zeroWireValue(target), nil
	}
	return litValue(op)
}

// zeroWireValue is the wire zero for a value carrier (empty
// VarValue for carriers without a zero form).
func zeroWireValue(carrier string) *compwire.Message {
	m := compwire.NewMessage("VarValue")
	switch carrier {
	case "bool":
		m.SetVar(compwire.VarValueFieldBoolValue, 0)
	case "int", "Color":
		m.SetVar(compwire.VarValueFieldIntValue, 0)
	case "string":
		m.SetStr(compwire.VarValueFieldStringValue, "")
	case "float":
		m.SetBytes(compwire.VarValueFieldFloatValue, compwire.KFixed, float32LE(0))
	case "int64":
		m.SetVar(compwire.VarValueFieldIsInt64, 1)
	case "Vector2":
		m.SetBytes(compwire.VarValueFieldVector2Value, compwire.KOpaque, nil)
	case "Vector3":
		m.SetBytes(compwire.VarValueFieldVector3Value, compwire.KOpaque, nil)
	case "Quaternion":
		m.SetBytes(compwire.VarValueFieldQuaternion, compwire.KOpaque, nil)
	default:
		// No zero wire for this carrier: empty VarValue.
	}
	return m
}

// zeroForType is the no-initializer default for a typed slot:
// scalar carriers get their wire zero; locals of reference types
// get an empty VarValue; graph fields omit the Value field.
func (e *emitter) zeroWire(t ir.TypeRef) *compwire.Message {
	// Only true value carriers have a wire zero; identity and
	// reference types (Type, EventID, ...) store empty/none.
	switch t.Carrier {
	case "int", "float", "string", "bool", "int64", "Color", "Vector2", "Vector3", "Quaternion":
		return zeroWireValue(t.Carrier)
	}
	return nil
}

// bigFloatValue encodes a decimal literal as stock BigFloat:
// mantissa * 10^exponent with trailing decimal zeros stripped.
func bigFloatValue(text string) (*compwire.Message, error) {
	t := strings.TrimSpace(strings.ReplaceAll(text, "_", ""))
	neg := false
	if strings.HasPrefix(t, "-") {
		neg, t = true, t[1:]
	} else if strings.HasPrefix(t, "+") {
		t = t[1:]
	}
	exp10 := 0
	if i := strings.IndexAny(t, "eE"); i >= 0 {
		v, err := strconv.Atoi(t[i+1:])
		if err != nil {
			return nil, fmt.Errorf("emit: bad BigFloat literal %q: %v", text, err)
		}
		exp10, t = v, t[:i]
	}
	intPart, fracPart := t, ""
	if i := strings.IndexByte(t, '.'); i >= 0 {
		intPart, fracPart = t[:i], t[i+1:]
	}
	digits := strings.TrimLeft(intPart+fracPart, "0")
	exp := exp10 - len(fracPart)
	for len(digits) > 0 && digits[len(digits)-1] == '0' {
		digits, exp = digits[:len(digits)-1], exp+1
	}
	var mantissa uint64
	if digits != "" {
		v, err := strconv.ParseUint(digits, 10, 64)
		if err != nil {
			// Beyond uint64: stock BigFloat mantissas are JS
			// numbers; refuse instead of truncating silently.
			return nil, fmt.Errorf("emit: BigFloat literal %q out of range", text)
		}
		mantissa = v
	} else {
		exp = 0
	}
	if neg && mantissa != 0 {
		mantissa = uint64(-int64(mantissa))
	}
	bf := compwire.NewMessage("BigFloatValue")
	if mantissa != 0 {
		bf.SetVar(compwire.BigFloatFieldMantissa, mantissa)
	}
	if exp != 0 {
		bf.SetVar(compwire.BigFloatFieldExponent, uint64(int64(exp)))
	}
	m := compwire.NewMessage("VarValue")
	m.SetMsg(compwire.VarValueFieldBigFloatValue, bf)
	return m, nil
}
