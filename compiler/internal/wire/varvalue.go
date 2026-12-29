package wire

import (
	"math"
	"strconv"
	"strings"
)

// VarValue constructors for the scalar carriers. These are the
// exact wire shapes every emitter zone must produce identically,
// so they live with the schema instead of being rebuilt inline
// at each site (V1 had them in compwire; V3 kept that placement).

// LocStringMarker is the stock locstring VarValue marker string,
// single-sourced here with the other wire constants.
const LocStringMarker = "@LOC_STRING_V2"

func varField(f Field, v Value) *Msg {
	m := NewMsg(MsgVarValue)
	m.Add(f, v)
	return m
}

// VarValueInt builds an int VarValue.
func VarValueInt(n int64) *Msg { return varField(VarValue_IntValue, VarintValue(uint64(n))) }

// VarValueBool builds a bool VarValue.
func VarValueBool(b bool) *Msg {
	v := uint64(0)
	if b {
		v = 1
	}
	return varField(VarValue_BoolValue, VarintValue(v))
}

// VarValueString builds a string VarValue.
func VarValueString(s string) *Msg { return varField(VarValue_StringValue, StringValue(s)) }

// VarValueFloat builds a float VarValue (field 6, little-endian
// float32).
func VarValueFloat(f float64) *Msg {
	bits := math.Float32bits(float32(f))
	b := []byte{byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
	return varField(VarValue_FloatValue, BytesValue(b))
}

// VarValueInt64 builds a boxed int64 VarValue (IsInt64 + value).
func VarValueInt64(id uint64) *Msg {
	m := NewMsg(MsgVarValue)
	m.Add(VarValue_IsInt64, VarintValue(1))
	m.Add(VarValue_Int64Value, VarintValue(id))
	return m
}

// BoxedInt64Value builds the boxed int64 form where zero omits
// the value field (a Type/0 reference encodes as IsInt64 alone).
func BoxedInt64Value(id uint64) *Msg {
	m := NewMsg(MsgVarValue)
	m.Add(VarValue_IsInt64, VarintValue(1))
	if id != 0 {
		m.Add(VarValue_Int64Value, VarintValue(id))
	}
	return m
}

// VectorPayload encodes nonzero float32 components as
// (field<<3|5) + 4-byte little-endian float, verified against
// stock vector dumps. Zero components are omitted entirely.
func VectorPayload(vals []float64) []byte {
	var b []byte
	for i, f := range vals {
		if f == 0 {
			continue
		}
		bits := math.Float32bits(float32(f))
		b = append(b, byte((i+1)<<3|5), byte(bits), byte(bits>>8), byte(bits>>16), byte(bits>>24))
	}
	return b
}

// VarValueVector3 builds a Vector3 VarValue.
func VarValueVector3(x, y, z float64) *Msg {
	return varField(VarValue_Vector3Value, BytesValue(VectorPayload([]float64{x, y, z})))
}

// VarValueVector2 builds a Vector2 VarValue.
func VarValueVector2(x, y float64) *Msg {
	return varField(VarValue_Vector2Value, BytesValue(VectorPayload([]float64{x, y})))
}

// VarValueQuaternion builds a Quaternion VarValue.
func VarValueQuaternion(values []float64) *Msg {
	return varField(VarValue_QuaternionValue, BytesValue(VectorPayload(values)))
}

// incrementDecimal adds one to a decimal digit string.
func incrementDecimal(d string) string {
	b := []byte(d)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] != '9' {
			b[i]++
			return string(b)
		}
		b[i] = '0'
	}
	return "1" + string(b)
}

// VarValueBigFloat encodes a decimal literal as BigFloatValue
// (mantissa * 10^exponent; zero fields omitted).
//
// Stock rounds every BigFloat literal to 18 significant decimal
// digits before encoding (fresh stock probes P6/P7, Increment 0:
// 12345678901234567890 -> 123456789012345679e2, pi digits ->
// 314159265358979324e-17, 0.1 -> 1e-1), so the mantissa always
// fits a uint64 varint. V1's exact ParseUint path overflowed
// on literals past 64 bits; rounding is done on the decimal
// string itself (round half up on the first dropped digit),
// never through float64.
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
	for _, r := range digits {
		if r < '0' || r > '9' {
			return nil, false
		}
	}
	exp10 -= len(fracPart)
	digits = strings.TrimLeft(digits, "0")
	bf := NewMsg(MsgBigFloatValue)
	if digits == "" {
		return varField(VarValue_BigFloatValue, MessageValue{bf}), true
	}
	for strings.HasSuffix(digits, "0") {
		digits = strings.TrimSuffix(digits, "0")
		exp10++
	}
	if len(digits) > 18 {
		exp10 += len(digits) - 18
		roundUp := digits[18] >= '5'
		digits = digits[:18]
		if roundUp {
			digits = incrementDecimal(digits)
			for strings.HasSuffix(digits, "0") {
				digits = digits[:len(digits)-1]
				exp10++
			}
		}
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
		bf.Add(BigFloatValue_Mantissa, VarintValue(mant))
	}
	if exp10 != 0 {
		bf.Add(BigFloatValue_Exponent, VarintValue(uint64(int64(exp10))))
	}
	return varField(VarValue_BigFloatValue, MessageValue{bf}), true
}
