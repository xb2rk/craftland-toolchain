package compwire

import "math"

// VarValue constructors for the scalar carriers. These are the exact
// wire shapes the compiler's emit helpers built inline for years;
// they live with the field constants so every zone (carrier registry,
// lowering) encodes values identically.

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
