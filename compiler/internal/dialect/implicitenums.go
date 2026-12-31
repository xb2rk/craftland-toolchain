package dialect

import (
	_ "embed"
	"encoding/json"
	"sync"
)

// ImplicitEnumValue is one reviewed implicit element-enum
// member value (integer or string form).
type ImplicitEnumValue struct {
	Name     string `json:"name"`
	Integer  int64  `json:"integer"`
	Str      string `json:"string"`
	IsString bool   `json:"isString"`
}

// IsZero reports the all-zero entry, which resolution treats
// as missing (V1 ResolveElementEnums rule): a reviewed member
// always carries a name and a value.
func (v ImplicitEnumValue) IsZero() bool {
	return v.Integer == 0 && !v.IsString && v.Str == "" && v.Name == ""
}

// LiteralValue renders the reviewed value as a typed basic
// literal — the same LiteralValue shape an explicit enum
// member carries — so consumers stamp operands without
// branching on the table's storage form. The reviewed table
// only ever carries integer or string entries (V1 harvest
// format); a future literal kind extends this decode here.
func (v ImplicitEnumValue) LiteralValue() LiteralValue {
	if v.IsString {
		return StringLiteralOf(v.Str)
	}
	return IntLiteralOf(v.Integer)
}

// implicitenums.json is the reviewed implicit element-enum
// value table, extracted verbatim from the V1 dialect
// profile ob56-1.14.0 (V1 internal/dialect/profiles.json —
// snapshot archived/ at tag v1.0.0, ImplicitEnumValues), which V1
// captured offline from stock. The localType field of the
// source entries is dropped: candidate resolution keys only
// on Type.Member and needs only the value. Verified against
// stock manifests (lethalrun ItemIDType values, Phase 8 C7).
//
//go:embed implicitenums.json
var implicitEnumsJSON []byte

var implicitEnumsOnce = sync.OnceValue(loadImplicitEnums)

// ImplicitEnumValues returns the reviewed implicit
// element-enum table keyed by "Type.Member". The returned
// map is shared and must not be mutated.
func ImplicitEnumValues() map[string]ImplicitEnumValue {
	return implicitEnumsOnce()
}

func loadImplicitEnums() map[string]ImplicitEnumValue {
	var m map[string]ImplicitEnumValue
	if err := json.Unmarshal(implicitEnumsJSON, &m); err != nil {
		panic("dialect: embedded implicit enum table is corrupt: " + err.Error())
	}
	return m
}
