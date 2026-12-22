package alloc

// EnumValue is one decoded enum member value: the product of carrier
// decoding (see the carrier registry in internal/compiler) and the
// element-enum witness table. Integer carries int/Color members, Str
// string members, and Literal+Carrier the raw literal of
// literal-carried members (bool/float/vector) for wire encoding.
type EnumValue struct {
	Name      string
	Integer   int64
	Str       string
	IsString  bool
	LocalType uint64
	Literal   string
	Carrier   string
}
