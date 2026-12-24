package emit

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"

	"craftland/compiler2/internal/cliteral"
	"craftland/compiler2/internal/compwire"
	"craftland/compiler2/internal/ir"
)

// Constant operand encoding: bound literal/composite operands (from
// assembly defaults and enum values) lower to VarValue wire
// messages. Non-constant shapes fail closed — emit never guesses an
// encoding without bind evidence.

// varValue encodes one constant operand as a VarValue message.
func varValue(op *ir.Operand) (*compwire.Message, error) {
	if op == nil {
		return nil, fmt.Errorf("emit: nil constant operand")
	}
	switch op.Kind {
	case ir.OpLit:
		return litValue(op)
	case ir.OpTypeOf:
		if op.RefType == nil {
			return nil, fmt.Errorf("emit: typeof operand without referenced type")
		}
		m := compwire.NewMessage("VarValue")
		m.SetVar(compwire.VarValueFieldIsInt64, 1)
		if id := op.RefType.ID(); id != 0 {
			m.SetVar(compwire.VarValueFieldInt64Value, id)
		}
		return m, nil
	case ir.OpComposite:
		return compositeValue(op)
	}
	return nil, fmt.Errorf("emit: operand kind %s is not a constant", op.Kind)
}

func litValue(op *ir.Operand) (*compwire.Message, error) {
	m := compwire.NewMessage("VarValue")
	switch op.Lit {
	case ir.LitInt:
		n, err := cliteral.Int(op.Text)
		if err != nil {
			return nil, fmt.Errorf("emit: bad int literal %q: %v", op.Text, err)
		}
		m.SetVar(compwire.VarValueFieldIntValue, uint64(n))
	case ir.LitFloat:
		f, err := strconv.ParseFloat(strings.TrimSpace(op.Text), 64)
		if err != nil {
			return nil, fmt.Errorf("emit: bad float literal %q: %v", op.Text, err)
		}
		m.SetBytes(compwire.VarValueFieldFloatValue, compwire.KFixed, float32LE(float32(f)))
	case ir.LitString, ir.LitRawString:
		m.SetStr(compwire.VarValueFieldStringValue, cliteral.String(op.Text))
	case ir.LitBool:
		v := uint64(0)
		if op.Text == "true" {
			v = 1
		} else if op.Text != "false" {
			return nil, fmt.Errorf("emit: bad bool literal %q", op.Text)
		}
		m.SetVar(compwire.VarValueFieldBoolValue, v)
	case ir.LitNil:
		// Empty VarValue: the wire shape of nil.
	case ir.LitColor:
		n, ok := cliteral.Color(op.Text)
		if !ok {
			return nil, fmt.Errorf("emit: bad color literal %q", op.Text)
		}
		m.SetVar(compwire.VarValueFieldIntValue, uint64(n))
	default:
		return nil, fmt.Errorf("emit: unsupported literal kind %d", op.Lit)
	}
	return m, nil
}

func compositeValue(op *ir.Operand) (*compwire.Message, error) {
	return compositeWith(op, varValue)
}

// compositeWith is the single composite encoder shared by the
// constant path (assembly defaults, recursing through varValue)
// and the operand path (graph values, recursing through emitter
// operand lowering). Vector heads bypass the callback: components
// must be numeric literals either way.
func compositeWith(op *ir.Operand, encode func(*ir.Operand) (*compwire.Message, error)) (*compwire.Message, error) {
	head := op.Type.Head
	switch head {
	case "Vector2", "Vector3", "Quaternion":
		return vectorValue(op, head)
	case "LocString":
		if len(op.Elems) != 2 {
			return nil, fmt.Errorf("emit: LocString composite has %d parts, want 2", len(op.Elems))
		}
		text, err := encode(op.Elems[0].Value)
		if err != nil {
			return nil, err
		}
		args, err := encode(op.Elems[1].Value)
		if err != nil {
			return nil, err
		}
		mm := compwire.NewMessage("VarValue")
		mm.AddMsg(compwire.VarValueFieldListValue, text)
		mm.AddMsg(compwire.VarValueFieldListValue, args)
		mm.SetStr(compwire.VarValueFieldLocString, "@LOC_STRING_V2")
		return mm, nil
	}
	if op.Type.Kind == ir.TypeTuple {
		// Tuple layouts encode positionally: bind already ordered
		// entries by declaration and filled defaults.
		mm := compwire.NewMessage("VarValue")
		mm.SetVar(compwire.VarValueFieldIsList, 1)
		for _, el := range op.Elems {
			v, err := encode(el.Value)
			if err != nil {
				return nil, err
			}
			mm.AddMsg(compwire.VarValueFieldListValue, v)
		}
		return mm, nil
	}
	if len(op.Elems) == 0 && head == "Map" {
		mv := compwire.NewMessage("MapValue")
		mm := compwire.NewMessage("VarValue")
		mm.SetVar(compwire.VarValueFieldIsMap, 1)
		mm.SetMsg(compwire.VarValueFieldMapValue, mv)
		return mm, nil
	}
	isMap := false
	for _, el := range op.Elems {
		if el.Key != nil {
			isMap = true
			break
		}
	}
	m := compwire.NewMessage("VarValue")
	if isMap {
		mv := compwire.NewMessage("MapValue")
		for _, el := range op.Elems {
			if el.Key == nil {
				return nil, fmt.Errorf("emit: map composite entry without key")
			}
			k, err := encode(el.Key)
			if err != nil {
				return nil, err
			}
			v, err := encode(el.Value)
			if err != nil {
				return nil, err
			}
			mv.AddMsg(compwire.MapValueFieldKeys, k)
			mv.AddMsg(compwire.MapValueFieldValues, v)
		}
		m.SetVar(compwire.VarValueFieldIsMap, 1)
		m.SetMsg(compwire.VarValueFieldMapValue, mv)
		return m, nil
	}
	m.SetVar(compwire.VarValueFieldIsList, 1)
	for _, el := range op.Elems {
		v, err := encode(el.Value)
		if err != nil {
			return nil, err
		}
		m.AddMsg(compwire.VarValueFieldListValue, v)
	}
	return m, nil
}

// vectorValue encodes a Vector2/Vector3/Quaternion composite as the
// packed payload form: each nonzero component is a fixed32 field
// (index<<3|5) with little-endian float bytes, zero components are
// omitted (stock vector dump shape).
func vectorValue(op *ir.Operand, head string) (*compwire.Message, error) {
	var field int
	var arity int
	switch head {
	case "Vector2":
		field, arity = compwire.VarValueFieldVector2Value, 2
	case "Vector3":
		field, arity = compwire.VarValueFieldVector3Value, 3
	case "Quaternion":
		field, arity = compwire.VarValueFieldQuaternion, 4
	}
	if len(op.Elems) != arity {
		return nil, fmt.Errorf("emit: %s composite has %d components, want %d", head, len(op.Elems), arity)
	}
	var payload []byte
	for i, el := range op.Elems {
		if el.Value == nil || el.Value.Kind != ir.OpLit {
			return nil, fmt.Errorf("emit: %s component %d is not a numeric literal", head, i)
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(el.Value.Text), 64)
		if err != nil {
			return nil, fmt.Errorf("emit: %s component %q: %v", head, el.Value.Text, err)
		}
		if f == 0 {
			continue
		}
		var tag [binary.MaxVarintLen64]byte
		n := binary.PutUvarint(tag[:], uint64((i+1)<<3|5))
		payload = append(payload, tag[:n]...)
		payload = append(payload, float32LE(float32(f))...)
	}
	m := compwire.NewMessage("VarValue")
	m.SetBytes(field, compwire.KOpaque, payload)
	return m, nil
}

func float32LE(f float32) []byte {
	bits := math.Float32bits(f)
	return []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
}
