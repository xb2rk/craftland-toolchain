package compiler

import irpkg "craftland/compiler/internal/ir"
import "craftland/compiler/internal/loader"
import "craftland/compiler/internal/syntax"

import "strings"

// These are grammar intrinsics in the reviewed compiler, even when the
// source omits Math.fcc. Take their numeric identities from its paired mirror.
var vectorExpressions = map[string]irpkg.VectorABI{
	"Vector2": {Constructor: "NewVector2", Axes: map[string]irpkg.VectorAxisABI{"X": {Read: "Vector2GetX", Write: "Vector2SetX"}, "Y": {Read: "Vector2GetY", Write: "Vector2SetY"}},
		Binary: map[string]string{"+": "Vector2Add", "-": "Vector2Sub", "*": "Vector2Scale"}},
	"Vector3": {Constructor: "NewVector3", Axes: map[string]irpkg.VectorAxisABI{"X": {Read: "GetX", Write: "SetX"}, "Y": {Read: "GetY", Write: "SetY"}, "Z": {Read: "GetZ", Write: "SetZ"}},
		Binary: map[string]string{"+": "Add", "-": "Sub", "*": "Mul"}},
}

// vectorABIFor resolves the intrinsic table by the operand type's
// identity in the pinned mirror when available, falling back to the
// grammar keyword text for minimal hermetic mirrors.
func (c *graphCtx) vectorABIFor(typ string, src syntax.SourceType) (irpkg.VectorABI, bool) {
	file := src.File
	if file == "" {
		file = c.file
	}
	if c.bs != nil {
		if id, ok := c.namedTypeID(file, typ); ok {
			if id != 0 && id == c.bs.TypesByName["Vector2"] {
				return vectorExpressions["Vector2"], true
			}
			if id != 0 && id == c.bs.TypesByName["Vector3"] {
				return vectorExpressions["Vector3"], true
			}
			return irpkg.VectorABI{}, false
		}
	}
	spec, ok := vectorExpressions[typ]
	return spec, ok
}

func vectorArity(typ string) int {
	if typ == "Quaternion" {
		return 4
	}
	return len(vectorExpressions[typ].Axes)
}

func (c *graphCtx) vectorIntrinsic(name, typ, pos string, args ...irpkg.TypedOperand) (irpkg.TypedOperand, bool) {
	id := c.bs.APIsByFile["Math.fcc"][name]
	if name == "" || id == 0 || (typ != "" && c.bs.TypesByName[typ] == 0) {
		return irpkg.TypedOperand{}, false
	}
	t := loader.Callable{File: "Math.fcc", Name: name, APIID: id, Builtin: true}
	return irpkg.TypedOperand{Typ: typ, Call: &irpkg.CallIR{Target: t, Result: syntax.SourceType{Text: typ, File: t.File}, Position: pos, Operands: args}}, true
}

func (c *graphCtx) bindVectorLiteral(n *syntax.Node) (irpkg.TypedOperand, bool) {
	tok := tokAt(n)
	typ := tok.Tok
	arity := vectorArity(typ)
	raw := tokTextJoined(n)
	if values, parsed := syntax.ParseFloatList(raw); arity != 0 && parsed && len(values) == arity {
		return irpkg.TypedOperand{Typ: typ, Literal: raw}, true
	}
	spec, supported := c.vectorABIFor(typ, syntax.SourceType{Text: typ, File: c.file})
	items := findChildren(findChild(n, syntax.KindLiteralList), syntax.KindExpression)
	if !supported || len(items) != arity {
		return irpkg.TypedOperand{}, false
	}
	args := make([]irpkg.TypedOperand, 0, arity)
	for _, item := range items {
		v, ok := c.bindAfter(args, item, "")
		if !ok || !numberType(v.Typ) {
			return irpkg.TypedOperand{}, false
		}
		args = append(args, v)
	}
	return c.vectorIntrinsic(spec.Constructor, typ, c.pos(tok), args...)
}

func (c *graphCtx) bindVectorAxis(n *syntax.Node) (irpkg.TypedOperand, bool) {
	axis, ok := c.bindVectorAddress(n)
	if !ok {
		return irpkg.TypedOperand{}, false
	}
	return c.vectorIntrinsic(axis.ABI.Read, "float", axis.Pos, axis.Base)
}

func (c *graphCtx) bindVectorAddress(n *syntax.Node) (irpkg.VectorAxisIR, bool) {
	if n == nil || n.Kind != syntax.KindExpression || len(n.Children) != 3 || n.Children[1].Tok != "." {
		return irpkg.VectorAxisIR{}, false
	}
	axis := identOf(n.Children[2])
	if axis != "X" && axis != "Y" && axis != "Z" {
		return irpkg.VectorAxisIR{}, false
	}
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return irpkg.VectorAxisIR{}, false
	}
	spec, supported := c.vectorABIFor(base.Typ, base.Source)
	if !supported {
		return irpkg.VectorAxisIR{}, false
	}
	abi, ok := spec.Axes[axis]
	return irpkg.VectorAxisIR{Base: base, ABI: abi, Pos: c.pos(n.Children[1])}, ok
}

func (c *graphCtx) bindVectorWrite(axis irpkg.VectorAxisIR, value irpkg.TypedOperand, pos, assignment string) *irpkg.CallIR {
	if _, allowed := propertyAssignmentMode("float", assignment); !allowed || !numberType(value.Typ) {
		c.unres("vector-assignment:" + pos)
		return nil
	}
	if assignment != "=" {
		current, ok := c.vectorIntrinsic(axis.ABI.Read, "float", axis.Pos, axis.Base)
		if !ok {
			c.unres("vector-getter:" + pos)
			return nil
		}
		value = irpkg.TypedOperand{
			Typ: "float", Operator: &irpkg.OperatorIR{
				Binary: binaryOperators[strings.TrimSuffix(assignment, "=")],
				Pos:    pos, Left: current, Right: value,
			},
		}
	}
	result, ok := c.vectorIntrinsic(axis.ABI.Write, "", pos, axis.Base, value)
	if !ok {
		c.unres("vector-setter:" + pos)
		return nil
	}
	result.Call.Mode = irpkg.CallStatement
	return result.Call
}

func (c *graphCtx) bindVectorOperator(token, pos string, left, right irpkg.TypedOperand) (irpkg.TypedOperand, bool) {
	if token == "*" && numberType(left.Typ) {
		if spec, supported := c.vectorABIFor(right.Typ, right.Source); supported {
			return c.vectorIntrinsic(spec.Binary[token], right.Typ, pos, right, left)
		}
	}
	spec, supported := c.vectorABIFor(left.Typ, left.Source)
	if !supported || (token == "*" && !numberType(right.Typ)) || (token != "*" && right.Typ != left.Typ) {
		return irpkg.TypedOperand{}, false
	}
	return c.vectorIntrinsic(spec.Binary[token], left.Typ, pos, left, right)
}
