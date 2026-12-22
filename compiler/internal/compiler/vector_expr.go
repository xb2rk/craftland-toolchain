package compiler

import "craftland/compiler/internal/loader"
import "craftland/compiler/internal/syntax"

import "strings"

type vectorABI struct {
	constructor string
	axes        map[string]vectorAxisABI
	binary      map[string]string
}

type vectorAxisABI struct{ read, write string }

type vectorAxisIR struct {
	base typedOperand
	abi  vectorAxisABI
	pos  string
}

// These are grammar intrinsics in the reviewed compiler, even when the
// source omits Math.fcc. Take their numeric identities from its paired mirror.
var vectorExpressions = map[string]vectorABI{
	"Vector2": {"NewVector2", map[string]vectorAxisABI{"X": {"Vector2GetX", "Vector2SetX"}, "Y": {"Vector2GetY", "Vector2SetY"}},
		map[string]string{"+": "Vector2Add", "-": "Vector2Sub", "*": "Vector2Scale"}},
	"Vector3": {"NewVector3", map[string]vectorAxisABI{"X": {"GetX", "SetX"}, "Y": {"GetY", "SetY"}, "Z": {"GetZ", "SetZ"}},
		map[string]string{"+": "Add", "-": "Sub", "*": "Mul"}},
}

// vectorABIFor resolves the intrinsic table by the operand type's
// identity in the pinned mirror when available, falling back to the
// grammar keyword text for minimal hermetic mirrors.
func (c *graphCtx) vectorABIFor(typ string, src syntax.SourceType) (vectorABI, bool) {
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
			return vectorABI{}, false
		}
	}
	spec, ok := vectorExpressions[typ]
	return spec, ok
}

func vectorArity(typ string) int {
	if typ == "Quaternion" {
		return 4
	}
	return len(vectorExpressions[typ].axes)
}

func (c *graphCtx) vectorIntrinsic(name, typ, pos string, args ...typedOperand) (typedOperand, bool) {
	id := c.bs.APIsByFile["Math.fcc"][name]
	if name == "" || id == 0 || (typ != "" && c.bs.TypesByName[typ] == 0) {
		return typedOperand{}, false
	}
	t := loader.Callable{File: "Math.fcc", Name: name, APIID: id, Builtin: true}
	return typedOperand{typ: typ, call: &callIR{target: t, result: syntax.SourceType{Text: typ, File: t.File}, position: pos, operands: args}}, true
}

func (c *graphCtx) bindVectorLiteral(n *syntax.Node) (typedOperand, bool) {
	tok := tokAt(n)
	typ := tok.Tok
	arity := vectorArity(typ)
	raw := tokTextJoined(n)
	if values, parsed := parseFloatList(raw); arity != 0 && parsed && len(values) == arity {
		return typedOperand{typ: typ, literal: raw}, true
	}
	spec, supported := c.vectorABIFor(typ, syntax.SourceType{Text: typ, File: c.file})
	items := findChildren(findChild(n, syntax.KindLiteralList), syntax.KindExpression)
	if !supported || len(items) != arity {
		return typedOperand{}, false
	}
	args := make([]typedOperand, 0, arity)
	for _, item := range items {
		v, ok := c.bindAfter(args, item, "")
		if !ok || !numberType(v.typ) {
			return typedOperand{}, false
		}
		args = append(args, v)
	}
	return c.vectorIntrinsic(spec.constructor, typ, c.pos(tok), args...)
}

func (c *graphCtx) bindVectorAxis(n *syntax.Node) (typedOperand, bool) {
	axis, ok := c.bindVectorAddress(n)
	if !ok {
		return typedOperand{}, false
	}
	return c.vectorIntrinsic(axis.abi.read, "float", axis.pos, axis.base)
}

func (c *graphCtx) bindVectorAddress(n *syntax.Node) (vectorAxisIR, bool) {
	if n == nil || n.Kind != syntax.KindExpression || len(n.Children) != 3 || n.Children[1].Tok != "." {
		return vectorAxisIR{}, false
	}
	axis := identOf(n.Children[2])
	if axis != "X" && axis != "Y" && axis != "Z" {
		return vectorAxisIR{}, false
	}
	base, ok := c.bindOperand(n.Children[0])
	if !ok {
		return vectorAxisIR{}, false
	}
	spec, supported := c.vectorABIFor(base.typ, base.source)
	if !supported {
		return vectorAxisIR{}, false
	}
	abi, ok := spec.axes[axis]
	return vectorAxisIR{base, abi, c.pos(n.Children[1])}, ok
}

func (c *graphCtx) bindVectorWrite(axis vectorAxisIR, value typedOperand, pos, assignment string) *callIR {
	if _, allowed := propertyAssignmentMode("float", assignment); !allowed || !numberType(value.typ) {
		c.unres("vector-assignment:" + pos)
		return nil
	}
	if assignment != "=" {
		current, ok := c.vectorIntrinsic(axis.abi.read, "float", axis.pos, axis.base)
		if !ok {
			c.unres("vector-getter:" + pos)
			return nil
		}
		value = typedOperand{
			typ: "float", operator: &operatorIR{
				binary: binaryOperators[strings.TrimSuffix(assignment, "=")],
				pos:    pos, left: current, right: value,
			},
		}
	}
	result, ok := c.vectorIntrinsic(axis.abi.write, "", pos, axis.base, value)
	if !ok {
		c.unres("vector-setter:" + pos)
		return nil
	}
	result.call.mode = callStatement
	return result.call
}

func (c *graphCtx) bindVectorOperator(token, pos string, left, right typedOperand) (typedOperand, bool) {
	if token == "*" && numberType(left.typ) {
		if spec, supported := c.vectorABIFor(right.typ, right.source); supported {
			return c.vectorIntrinsic(spec.binary[token], right.typ, pos, right, left)
		}
	}
	spec, supported := c.vectorABIFor(left.typ, left.source)
	if !supported || (token == "*" && !numberType(right.typ)) || (token != "*" && right.typ != left.typ) {
		return typedOperand{}, false
	}
	return c.vectorIntrinsic(spec.binary[token], left.typ, pos, left, right)
}
