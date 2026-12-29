package dialect

// ScalarKind is the typed scalar vocabulary: the storage category
// of a builtin type, independent of its pinned mirror ID. Values
// and assignments follow V3's table (proven by its sema), with
// carrier-specific facts living on the Carrier row, not here.
type ScalarKind uint8

const (
	ScalarUnknown ScalarKind = iota
	ScalarInt
	ScalarFloat
	ScalarBool
	ScalarString
	ScalarEntity
	ScalarNil
	ScalarObject
	ScalarList
	ScalarMap
)

func (k ScalarKind) String() string {
	switch k {
	case ScalarInt:
		return "int"
	case ScalarFloat:
		return "float"
	case ScalarBool:
		return "bool"
	case ScalarString:
		return "string"
	case ScalarEntity:
		return "entity"
	case ScalarNil:
		return "nil"
	case ScalarObject:
		return "object"
	case ScalarList:
		return "List"
	case ScalarMap:
		return "Map"
	default:
		return "unknown"
	}
}

// LiteralClass classifies literal text by the carrier it belongs
// to. This is a fact stored on the Carrier row; the matching
// implementation (scanning text) belongs to the frontend lexer,
// which is the single text->token boundary. Dialect never parses
// source text.
type LiteralClass uint8

const (
	LiteralNone LiteralClass = iota
	LiteralBool
	LiteralString
	LiteralInt
	LiteralColor
	LiteralFloat
	// LiteralVector means a composite vector literal of this
	// carrier's shape (prefix and arity come from the row).
	LiteralVector
)

// ZeroKind tags the wire shape of a carrier's zero value. Every
// component of every zero is the zero scalar (vectors are all-zero
// components), so the kind alone determines the wire zero; emit
// constructs it (dialect owns the fact, wire owns the encoding).
// ZeroNone marks names that are registered for pins or cast
// targets but are not value carriers.
type ZeroKind uint8

const (
	ZeroNone ZeroKind = iota
	ZeroBool
	ZeroInt
	// ZeroBoxedInt64 is the boxed-int64 wire form (int64 carrier).
	ZeroBoxedInt64
	ZeroFloat
	ZeroString
	ZeroVector2
	ZeroVector3
	ZeroQuaternion
	// ZeroBigFloat is the BigFloatValue wire form (zero
	// mantissa/exponent, both fields omitted on the wire).
	ZeroBigFloat
	// ZeroList is the empty-list wire form (IsList flag, no
	// elements): a non-nil empty list, unlike ZeroNone's
	// empty VarValue (nil).
	ZeroList
	// ZeroMap is the empty-map wire form (IsMap flag plus an
	// empty MapValue): a non-nil empty map.
	ZeroMap
)

// EnumStorageKind is how an enum's member values are stored for
// assembly, decided by the member literal carrier. It is named
// "storage" (not "carrier") to keep the two vocabularies apart:
// the carrier is the literal's type, the storage is the encoded
// member shape.
type EnumStorageKind uint8

const (
	// EnumStorageNone: this carrier cannot carry enum members
	// (no enum literal classifier; stock rejects such enums).
	EnumStorageNone EnumStorageKind = iota
	// EnumStorageInt32Range: integer members with auto-increment
	// decoding, constrained to the int32 range (the int carrier;
	// OB56 boxes int64 in graphs but its enum assembler only
	// accepts the narrower literal carrier).
	EnumStorageInt32Range
	// EnumStorageString: string members stored as decoded text.
	EnumStorageString
	// EnumStorageInteger: members decoded to an integer value
	// (Color literals).
	EnumStorageInteger
	// EnumStorageLiteralText: members stored as raw literal text
	// and re-encoded through the carrier at assembly time.
	EnumStorageLiteralText
)

// VectorAxis is one typed vector axis member. The set is closed
// (X/Y/Z): V1's vector binding accepts exactly these spellings at
// the syntax boundary, and Quaternion intentionally has no axis
// ABI (its Carrier row carries no Axes).
type VectorAxis uint8

const (
	VectorAxisNone VectorAxis = iota
	VectorAxisX
	VectorAxisY
	VectorAxisZ
)

func (a VectorAxis) String() string {
	switch a {
	case VectorAxisX:
		return "X"
	case VectorAxisY:
		return "Y"
	case VectorAxisZ:
		return "Z"
	}
	return ""
}

// ParseVectorAxis converts a written member name to its typed
// axis. This is the single spelling->typed boundary for axis
// names.
func ParseVectorAxis(name string) (VectorAxis, bool) {
	switch name {
	case "X":
		return VectorAxisX, true
	case "Y":
		return VectorAxisY, true
	case "Z":
		return VectorAxisZ, true
	}
	return VectorAxisNone, false
}
