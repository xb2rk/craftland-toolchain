package wire

import (
	"math"
	"strconv"
	"strings"
)

// VarValue constructors for the scalar carriers. These are the exact
// wire shapes the compiler's emit helpers built inline for years;
// they live with the field constants so every zone (carrier registry,
// lowering) encodes values identically.

// LocStringMarker is the stock locstring VarValue marker string
// (V1 emit_lower.go locstring shape), single-sourced here with the
// other wire constants.
const LocStringMarker = "@LOC_STRING_V2"

func varField(field int, v any) *Msg {
	return &Msg{V: map[int][]any{field: {v}}}
}

// VarValueInt builds an int VarValue.
func VarValueInt(n int64) *Msg { return varField(VarValueFieldIntValue, uint64(n)) }

// VarValueBool builds a bool VarValue (field 4).
func VarValueBool(b bool) *Msg {
	v := uint64(0)
	if b {
		v = 1
	}
	return varField(4, v)
}

// VarValueString builds a string VarValue.
func VarValueString(s string) *Msg { return varField(VarValueFieldStringValue, s) }

// VarValueFloat builds a float VarValue (field 6, little-endian float32).
func VarValueFloat(f float64) *Msg {
	bits := math.Float32bits(float32(f))
	b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
	return varField(6, b)
}

// VarValueInt64 builds a boxed int64 VarValue (IsInt64 + value).
func VarValueInt64(id uint64) *Msg {
	return &Msg{V: map[int][]any{
		VarValueFieldIsInt64:    {uint64(1)},
		VarValueFieldInt64Value: {id},
	}}
}

// BoxedInt64Value builds the boxed int64 form where zero omits the
// value field (a Type/0 reference encodes as IsInt64 alone).
func BoxedInt64Value(id uint64) *Msg {
	value := VarValueInt64(id)
	if id == 0 {
		delete(value.V, VarValueFieldInt64Value)
	}
	return value
}

// VectorPayload encodes nonzero float32 components as
// (field<<3|5) + 4-byte little-endian float, verified against stock
// vector dumps. Zero components are omitted entirely.
func VectorPayload(vals []float64) []byte {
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

// VarValueVector3 builds a Vector3 VarValue (field 8).
func VarValueVector3(x, y, z float64) *Msg {
	return varField(8, VectorPayload([]float64{x, y, z}))
}

// VarValueVector2 builds a Vector2 VarValue (field 11).
func VarValueVector2(x, y float64) *Msg {
	return varField(11, VectorPayload([]float64{x, y}))
}

// VarValueQuaternion builds a Quaternion VarValue (field 10).
func VarValueQuaternion(values []float64) *Msg {
	return varField(10, VectorPayload(values))
}

// VarValueBigFloat encodes a decimal literal as BigFloatValue
// (mantissa * 10^exponent, trailing zeros stripped; zero fields omitted).
// Ported shape from V1 carrier.bigFloatLiteralValue.
func VarValueBigFloat(text string) (*Msg, bool) {
	s := strings.TrimSpace(text)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	exp10 := 0
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil {
			return nil, false
		}
		exp10 = e
		s = s[:i]
	}
	intPart, fracPart := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, fracPart = s[:i], s[i+1:]
	}
	digits := strings.ReplaceAll(intPart+fracPart, "_", "")
	exp10 -= len(fracPart)
	digits = strings.TrimLeft(digits, "0")
	bf := &Msg{V: map[int][]any{}}
	if digits == "" {
		return &Msg{V: map[int][]any{VarValueFieldBigFloatValue: {bf}}}, true
	}
	for strings.HasSuffix(digits, "0") {
		digits = strings.TrimSuffix(digits, "0")
		exp10++
	}
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return nil, false
	}
	mant := n
	if neg {
		mant = -n
	}
	if mant != 0 {
		bf.V[BigFloatValueFieldMantissa] = []any{mant}
	}
	if exp10 != 0 {
		bf.V[BigFloatValueFieldExponent] = []any{uint64(int64(exp10))}
	}
	return &Msg{V: map[int][]any{VarValueFieldBigFloatValue: {bf}}}, true
}
