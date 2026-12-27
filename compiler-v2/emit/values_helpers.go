package emit

import (
	"encoding/binary"
	"math"

	"craftland/compiler-v2/contract"
	"craftland/compiler-v2/ir"
)

// vectorLiteralPayload encodes literal vector components in stock
// shape (V1 compwire VectorPayload): component-tagged fixed32 entries
// ((index+1)<<3|5 + little-endian float32), zero components omitted.
// Non-literal components report ok=false.
func vectorLiteralPayload(v *ir.VectorLitValue) ([]byte, bool) {
	var arity int
	switch v.Kind {
	case "Vector2":
		arity = 2
	case "Vector3":
		arity = 3
	case "Quaternion":
		arity = 4
	default:
		return nil, false
	}
	if len(v.Items) != arity {
		return nil, false
	}
	var out []byte
	for i, it := range v.Items {
		var f float64
		switch it.Kind {
		case ir.ValueInt:
			f = float64(it.Int)
		case ir.ValueFloat:
			f = it.Float
		default:
			return nil, false
		}
		if f == 0 {
			continue
		}
		var b [4]byte
		binary.LittleEndian.PutUint32(b[:], math.Float32bits(float32(f)))
		out = append(out, byte((i+1)<<3|5))
		out = append(out, b[:]...)
	}
	return out, true
}

// leftmostSpan returns the span of the leftmost leaf of a binary
// value tree (stock operand Pos semantics), falling back to the
// value's own span.
func leftmostSpan(v ir.Value) string {
	if v.Kind == ir.ValueBinary && v.Binary != nil {
		if s := leftmostSpan(v.Binary.Left); s != "" {
			return s
		}
	}
	return v.Span
}

func (e *emitter) strVarValue(s string) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "StringValue", contract.StrVal(s))
	return contract.MsgVal(m)
}

func (e *emitter) intVarValue(v int64) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "IntValue", contract.IntVal(v))
	return contract.MsgVal(m)
}

func (e *emitter) zeroVarValueMsg() contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.set(&m, "VarValue", "IntValue", contract.IntVal(0))
	return contract.MsgVal(m)
}

func (e *emitter) varValue(v ir.Value) contract.FieldValue {
	m := contract.WireMessage{Schema: e.schemaID("VarValue")}
	e.fillVarValue(&m, v)
	return contract.MsgVal(m)
}
