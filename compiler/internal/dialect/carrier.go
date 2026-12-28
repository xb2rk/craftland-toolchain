package dialect

import (
	"errors"
	"fmt"
	"slices"
)

// BuiltinType is the typed handle for a builtin/reserved type
// name (GRAMMAR reserved-type vocabulary). Handles are compared,
// never spelled strings, outside the name-resolution boundary.
//
// Declaration order is load-bearing in two places, inherited from
// V1's carrier registry: the first block lists the value carriers
// in literal-classification precedence order (bool, string, int,
// int64, Color, float, Vector3, Vector2, Quaternion, BigFloat,
// object, Type, LocString), and the table below follows the same
// order. Do not sort or reorder rows casually.
type BuiltinType uint8

const (
	BuiltinUnknown BuiltinType = iota
	BuiltinBool
	BuiltinString
	BuiltinInt
	BuiltinInt64
	BuiltinColor
	BuiltinFloat
	BuiltinVector3
	BuiltinVector2
	BuiltinQuaternion
	BuiltinBigFloat
	BuiltinObject
	BuiltinTypeType
	BuiltinLocString
	// Extended builtins: pinned vocabulary with no value-carrier
	// encoding of their own (collections, entity, ID types).
	BuiltinNumber
	BuiltinEntity
	BuiltinList
	BuiltinMap
	BuiltinEventID
	BuiltinPropID
	BuiltinProperty
	BuiltinScriptID
	BuiltinStaticScriptID
	BuiltinComponent
)

// Carrier is the single fact row for one builtin type. Every
// carrier fact lives here exactly once — pin, scalar kind, zero,
// literal classes, enum storage, numeric/boxed/runtime-cast
// classification — so adding a fact is editing one row, and no
// consumer switches on type names. (V1 D-050 proved this shape;
// V3 split zero/encode out of the row, which this design fixes:
// zero is owned here as ZeroLiteral+ZeroKind, and emit encodes
// from those facts.)
//
// Zero-valued fields are meaningful: HasPin=false means stock
// pins no mirror ID for the type; Required=false means a mirror
// missing the pin is not an error; ZeroKind=ZeroNone means the
// name is registered (pin/cast target) but is not a value
// carrier; LiteralNone means no literal classifies to it in that
// position. Rows are immutable after init; do not mutate Axes.
type Carrier struct {
	Type     BuiltinType
	Name     string
	Scalar   ScalarKind
	Pin      uint64
	HasPin   bool
	Required bool
	// ZeroLiteral is the source-text zero. Empty for non-value
	// carriers (BigFloat's zero is spelled by the encoder, not a
	// literal).
	ZeroLiteral string
	ZeroKind    ZeroKind
	Numeric     bool
	// BoxedInt64 marks values encoded in boxed-int64 wire form
	// (the int64 carrier only).
	BoxedInt64 bool
	// RuntimeCast marks membership in the runtime-cast target set.
	RuntimeCast bool
	// NamedBase marks carriers whose name is reported as an
	// enum's element type when bases are not implied (all except
	// int and string).
	NamedBase bool
	// PrimitiveLiteral is the literal class a bare operand
	// literal of this carrier classifies as (LiteralNone for
	// int64/BigFloat/vectors: integer literals are int, vector
	// literals are structural).
	PrimitiveLiteral LiteralClass
	// EnumLiteral is the literal class an explicit enum member
	// literal of this carrier classifies as (vectors included;
	// Quaternion/int64/BigFloat excluded, as stock rejects them).
	EnumLiteral LiteralClass
	EnumStorage EnumStorageKind
	// LiteralPrefix is the encode-dispatch prefix fact for
	// prefix-shaped literals (Color "#", Vector3{, ...). Empty
	// for non-prefix carriers.
	LiteralPrefix string
	// Axes is the vector axis ABI (Vector2: X/Y, Vector3: X/Y/Z).
	// Nil for non-vectors and for Quaternion (no axis ABI).
	Axes []VectorAxis
}

// carrierTable is the OB56 carrier registry, in BuiltinType
// declaration order. Pins are stock mirror IDs (BuiltinSymbol.json,
// StdLibrary.fcc components; see testdata fixture provenance for
// the three places stock overrules V1/V3: Quaternion 151,
// LocString 149, Number 7). Required follows V1's
// validateBuiltinScalars set; every other pinned builtin is
// optional (a mirror may omit it without failing validation).
var carrierTable = []Carrier{
	{
		Type: BuiltinBool, Name: "bool", Scalar: ScalarBool,
		Pin: 2, HasPin: true, Required: true,
		ZeroLiteral: "false", ZeroKind: ZeroBool,
		RuntimeCast: true, NamedBase: true,
		PrimitiveLiteral: LiteralBool, EnumLiteral: LiteralBool,
		EnumStorage: EnumStorageLiteralText,
	},
	{
		Type: BuiltinString, Name: "string", Scalar: ScalarString,
		Pin: 5, HasPin: true, Required: true,
		ZeroLiteral: `""`, ZeroKind: ZeroString,
		RuntimeCast:      true,
		PrimitiveLiteral: LiteralString, EnumLiteral: LiteralString,
		EnumStorage: EnumStorageString,
	},
	{
		Type: BuiltinInt, Name: "int", Scalar: ScalarInt,
		Pin: 3, HasPin: true, Required: true,
		ZeroLiteral: "0", ZeroKind: ZeroInt,
		Numeric: true, RuntimeCast: true,
		PrimitiveLiteral: LiteralInt, EnumLiteral: LiteralInt,
		EnumStorage: EnumStorageInt32Range,
	},
	{
		Type: BuiltinInt64, Name: "int64", Scalar: ScalarInt,
		Pin: 108, HasPin: true, Required: true,
		ZeroLiteral: "0", ZeroKind: ZeroBoxedInt64,
		Numeric: true, BoxedInt64: true, RuntimeCast: true, NamedBase: true,
	},
	{
		Type: BuiltinColor, Name: "Color", Scalar: ScalarUnknown,
		Pin: 87, HasPin: true,
		ZeroLiteral: "#00000000", ZeroKind: ZeroInt,
		RuntimeCast: true, NamedBase: true,
		PrimitiveLiteral: LiteralColor, EnumLiteral: LiteralColor,
		EnumStorage:   EnumStorageInteger,
		LiteralPrefix: "#",
	},
	{
		Type: BuiltinFloat, Name: "float", Scalar: ScalarFloat,
		Pin: 4, HasPin: true, Required: true,
		ZeroLiteral: "0", ZeroKind: ZeroFloat,
		Numeric: true, RuntimeCast: true, NamedBase: true,
		PrimitiveLiteral: LiteralFloat, EnumLiteral: LiteralFloat,
		EnumStorage: EnumStorageLiteralText,
	},
	{
		Type: BuiltinVector3, Name: "Vector3", Scalar: ScalarUnknown,
		Pin: 6, HasPin: true, Required: true,
		ZeroLiteral: "Vector3{0,0,0}", ZeroKind: ZeroVector3,
		RuntimeCast: true, NamedBase: true,
		EnumLiteral:   LiteralVector,
		EnumStorage:   EnumStorageLiteralText,
		LiteralPrefix: "Vector3{",
		Axes:          []VectorAxis{VectorAxisX, VectorAxisY, VectorAxisZ},
	},
	{
		Type: BuiltinVector2, Name: "Vector2", Scalar: ScalarUnknown,
		Pin: 159, HasPin: true,
		ZeroLiteral: "Vector2{0,0}", ZeroKind: ZeroVector2,
		RuntimeCast: true, NamedBase: true,
		EnumLiteral:   LiteralVector,
		EnumStorage:   EnumStorageLiteralText,
		LiteralPrefix: "Vector2{",
		Axes:          []VectorAxis{VectorAxisX, VectorAxisY},
	},
	{
		Type: BuiltinQuaternion, Name: "Quaternion", Scalar: ScalarUnknown,
		Pin: 151, HasPin: true,
		ZeroLiteral: "Quaternion{0,0,0,0}", ZeroKind: ZeroQuaternion,
		RuntimeCast: true, NamedBase: true,
		LiteralPrefix: "Quaternion{",
	},
	{
		Type: BuiltinBigFloat, Name: "BigFloat", Scalar: ScalarFloat,
		Pin: 69, HasPin: true, ZeroKind: ZeroBigFloat,
		Numeric: true,
	},
	{
		Type: BuiltinObject, Name: "object", Scalar: ScalarObject,
		Pin: 0, HasPin: true, Required: true,
		RuntimeCast: true,
	},
	{
		Type: BuiltinTypeType, Name: "Type", Scalar: ScalarUnknown,
		Pin: 1027, HasPin: true,
		RuntimeCast: true,
	},
	{
		Type: BuiltinLocString, Name: "LocString", Scalar: ScalarString,
		Pin: 149, HasPin: true,
		RuntimeCast: true,
	},
	{
		Type: BuiltinNumber, Name: "Number", Scalar: ScalarUnknown,
		Pin: 7, HasPin: true,
		Numeric: true,
	},
	{
		Type: BuiltinEntity, Name: "entity", Scalar: ScalarEntity,
		Pin: 240, HasPin: true,
	},
	{
		Type: BuiltinList, Name: "List", Scalar: ScalarList,
		Pin: 19, HasPin: true,
	},
	{
		Type: BuiltinMap, Name: "Map", Scalar: ScalarMap,
		Pin: 217, HasPin: true,
	},
	{
		Type: BuiltinEventID, Name: "EventID", Scalar: ScalarUnknown,
		Pin: 358, HasPin: true,
	},
	{
		Type: BuiltinPropID, Name: "PropID", Scalar: ScalarUnknown,
		// No stock pin: PropID does not appear in
		// BuiltinSymbol.json components.
	},
	{
		Type: BuiltinProperty, Name: "Property", Scalar: ScalarUnknown,
		Pin: 180, HasPin: true,
	},
	{
		Type: BuiltinScriptID, Name: "ScriptID", Scalar: ScalarUnknown,
		Pin: 286, HasPin: true,
	},
	{
		Type: BuiltinStaticScriptID, Name: "StaticScriptID", Scalar: ScalarUnknown,
		Pin: 287, HasPin: true,
	},
	{
		Type: BuiltinComponent, Name: "Component", Scalar: ScalarUnknown,
		Pin: 164, HasPin: true,
	},
}

var (
	carrierByType = map[BuiltinType]Carrier{}
	carrierByName = map[string]Carrier{}
)

// init indexes the table and fails fast on programmer error: a
// missing, duplicate, or out-of-order row would otherwise surface
// later as a silent lookup miss.
func init() {
	for i, row := range carrierTable {
		want := BuiltinType(i + 1) // BuiltinUnknown occupies 0.
		if row.Type != want {
			panic(fmt.Sprintf("dialect: carrierTable[%d] Type = %d, want %d (table order must match BuiltinType declaration order)", i, row.Type, want))
		}
		if row.Name == "" {
			panic(fmt.Sprintf("dialect: carrierTable[%d] has empty Name", i))
		}
		if _, dup := carrierByName[row.Name]; dup {
			panic(fmt.Sprintf("dialect: duplicate carrier name %q", row.Name))
		}
		carrierByType[row.Type] = row
		carrierByName[row.Name] = row
	}
}

// AllBuiltins returns every builtin handle in declaration order.
func AllBuiltins() []BuiltinType {
	out := make([]BuiltinType, 0, len(carrierTable))
	for _, row := range carrierTable {
		out = append(out, row.Type)
	}
	return out
}

// AllCarriers returns every carrier row in declaration order.
// Rows are shared read-only data; do not mutate them or their
// Axes slices.
func AllCarriers() []Carrier {
	out := make([]Carrier, len(carrierTable))
	copy(out, carrierTable)
	return out
}

// CarrierOf returns the fact row for b. The boolean is false for
// BuiltinUnknown and out-of-range handles — there is no silent
// zero row.
func CarrierOf(b BuiltinType) (Carrier, bool) {
	row, ok := carrierByType[b]
	return row, ok
}

// CarrierByName resolves a canonical builtin spelling to its row.
// This is the single name->typed boundary for builtin types; all
// other code compares BuiltinType handles.
func CarrierByName(name string) (Carrier, bool) {
	row, ok := carrierByName[name]
	return row, ok
}

// CarrierByPrimitiveLiteral returns the first carrier row (in
// declaration order, which is the literal-classification
// precedence order) whose PrimitiveLiteral fact equals class.
// LiteralNone has no carrier by construction.
func CarrierByPrimitiveLiteral(class LiteralClass) (Carrier, bool) {
	if class == LiteralNone {
		return Carrier{}, false
	}
	for _, row := range carrierTable {
		if row.PrimitiveLiteral == class {
			return row, true
		}
	}
	return Carrier{}, false
}

// Name returns the canonical spelling of b, or "" for
// BuiltinUnknown/out-of-range handles.
func (b BuiltinType) Name() string {
	row, ok := carrierByType[b]
	if !ok {
		return ""
	}
	return row.Name
}

// Pin is one pinned carrier identity from the table.
type Pin struct {
	Type     BuiltinType
	Name     string
	ID       uint64
	Required bool
}

// Pins returns every pinned carrier in declaration order.
func Pins() []Pin {
	var out []Pin
	for _, row := range carrierTable {
		if row.HasPin {
			out = append(out, Pin{Type: row.Type, Name: row.Name, ID: row.Pin, Required: row.Required})
		}
	}
	return out
}

// ValidatePins checks a mirror's pinned IDs (keyed by builtin
// handle) against this table, failing closed on any drift:
// a Required pin missing or mismatched, an ID present for a
// builtin stock does not pin, or a bogus handle key. Optional
// pins may be absent. All mismatches are reported together.
// Toolchain builds the input map from the loaded mirror; dialect
// deliberately does not import toolchain to do it itself.
func ValidatePins(got map[BuiltinType]uint64) error {
	var errs []error
	for _, row := range carrierTable {
		if !row.HasPin {
			continue
		}
		id, ok := got[row.Type]
		switch {
		case !ok && row.Required:
			errs = append(errs, fmt.Errorf("dialect: required builtin %q (pin %d) missing from mirror pins", row.Name, row.Pin))
		case ok && id != row.Pin:
			errs = append(errs, fmt.Errorf("dialect: builtin %q pin = %d, want %d", row.Name, id, row.Pin))
		}
	}
	// Deterministic order for unexpected keys: by handle value.
	keys := make([]BuiltinType, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		row, ok := carrierByType[k]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("dialect: unknown builtin handle %d in mirror pins", k))
		case !row.HasPin:
			errs = append(errs, fmt.Errorf("dialect: unexpected pin %d for unpinned builtin %q", got[k], row.Name))
		}
	}
	return errors.Join(errs...)
}
