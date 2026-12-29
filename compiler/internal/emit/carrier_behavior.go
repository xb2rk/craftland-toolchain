package emit

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// Carrier behavior, one owner (Phase 8R Increment 5): dialect
// owns the carrier FACTS (ZeroKind, BoxedInt64, Numeric,
// PrimitiveLiteral, EnumLiteral, EnumStorage); emit owns what
// they DO on the wire. Zero/encode/literal-cast/enum-decode
// decisions live in the tables below, keyed by
// dialect.BuiltinType / ZeroKind / LiteralKind; dispatchers in
// literal.go/value.go/assembly.go only look rows up, and
// archguard (TestCarrierBehaviorSingleOwner) bans direct carrier
// comparisons outside the tables. Truth sources: stock probes
// I0P6/I0P7, I4P*, I5P1–I5P15 (docs/PHASE8-CENSUS.md Inc5);
// divergences recorded there (BigFloat casts panicking in stock,
// string->object rejected by stock) are kept verbatim here.

// --- zero values ---------------------------------------------------

// zeroWireByKind maps a carrier's ZeroKind fact to its wire
// constructor. ZeroNone deliberately has no row: non-value
// carriers (object, Type, Number, ...) zero to the empty
// VarValue, which the zeroValue dispatcher supplies.
var zeroWireByKind = map[dialect.ZeroKind]func() *wire.Msg{
	dialect.ZeroBool:       func() *wire.Msg { return wire.VarValueBool(false) },
	dialect.ZeroInt:        func() *wire.Msg { return wire.VarValueInt(0) },
	dialect.ZeroBoxedInt64: func() *wire.Msg { return wire.BoxedInt64Value(0) },
	dialect.ZeroFloat:      func() *wire.Msg { return wire.VarValueFloat(0) },
	dialect.ZeroString:     func() *wire.Msg { return wire.VarValueString("") },
	dialect.ZeroVector2:    func() *wire.Msg { return wire.VarValueVector2(0, 0) },
	dialect.ZeroVector3:    func() *wire.Msg { return wire.VarValueVector3(0, 0, 0) },
	dialect.ZeroQuaternion: func() *wire.Msg { return wire.VarValueQuaternion([]float64{0, 0, 0, 0}) },
	dialect.ZeroBigFloat:   func() *wire.Msg { return wire.VarValueBigFloat(dialect.Decimal{Digits: "0"}) },
}

// --- literal encode --------------------------------------------------

// encodePlan is one row's encoding decision for a
// (literal kind, target carrier) cell.
type encodePlan uint8

const (
	planUnsupported encodePlan = iota
	planBigFloatDec            // BigFloat target: encode the frontend-parsed decimal parts
	planInt64Value             // LitInt into int64: boxed int64 form
	planIntRange               // LitInt plain: int form, boxed when outside int32 range
	planFloatValue
	planStringValue
	planBoolValue
	planNilValue
	planRuneValue
	planColorValue
)

type encodeKey struct {
	kind   dialect.LiteralKind
	target dialect.BuiltinType
}

// encodePlanTable holds only the cells where the target carrier
// changes the encoding. Every other cell falls back to
// defaultEncodePlan by literal kind.
var encodePlanTable = map[encodeKey]encodePlan{
	{dialect.LitInt, dialect.BuiltinBigFloat}:   planBigFloatDec,
	{dialect.LitFloat, dialect.BuiltinBigFloat}: planBigFloatDec,
	{dialect.LitImag, dialect.BuiltinBigFloat}:  planBigFloatDec,
	{dialect.LitInt, dialect.BuiltinInt64}:      planInt64Value,
}

// defaultEncodePlan is the per-literal-kind encoding when the
// target carrier has no special row.
var defaultEncodePlan = map[dialect.LiteralKind]encodePlan{
	dialect.LitInt:    planIntRange,
	dialect.LitFloat:  planFloatValue,
	dialect.LitImag:   planFloatValue,
	dialect.LitString: planStringValue,
	dialect.LitBool:   planBoolValue,
	dialect.LitNil:    planNilValue,
	dialect.LitRune:   planRuneValue,
	dialect.LitColor:  planColorValue,
}

const (
	minInt32 = -2147483648
	maxInt32 = 2147483647
)

// runEncodePlan executes one encode-plan row. The *OK flags are
// the frontend parse verdicts (Inc4): a spelling that parsed but
// is not representable in the target form reports unsupported and
// yields the same placeholder the pre-table switch returned, so
// diagnostics and wire shapes are unchanged.
func (b *builder) runEncodePlan(plan encodePlan, lit *ir.LiteralPayload, span contract.Span) *wire.Msg {
	v := lit.Value
	switch plan {
	case planBigFloatDec:
		if dec, ok := v.DecimalOf(); ok {
			return wire.VarValueBigFloat(dec)
		}
		b.unsupported(span, "unsupported BigFloat literal %q", lit.Text)
		return wire.VarValueInt(0)
	case planInt64Value:
		n, ok := v.Int64()
		if !ok {
			b.unsupported(span, "unsupported int literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		return wire.VarValueInt64(uint64(n))
	case planIntRange:
		n, ok := v.Int64()
		if !ok {
			b.unsupported(span, "unsupported int literal %q", lit.Text)
			return wire.VarValueInt(0)
		}
		if n < minInt32 || n > maxInt32 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	case planFloatValue:
		f, ok := v.Float64()
		if !ok {
			b.unsupported(span, "unsupported float literal %q", lit.Text)
			return wire.VarValueFloat(0)
		}
		return wire.VarValueFloat(f)
	case planStringValue:
		return wire.VarValueString(v.StrVal())
	case planBoolValue:
		return wire.VarValueBool(v.BoolVal())
	case planNilValue:
		return wire.NewMsg(wire.MsgVarValue)
	case planRuneValue:
		return wire.VarValueInt(int64(v.RuneVal()))
	case planColorValue:
		if c, ok := v.ColorVal(); ok {
			return wire.VarValueInt(c)
		}
		b.unsupported(span, "unsupported color literal %q", lit.Text)
		return wire.VarValueInt(0)
	default:
		b.unsupported(span, "unsupported literal kind %d", v.Kind)
		return wire.VarValueInt(0)
	}
}

// --- literal casts (emit side) ---------------------------------------

// castLitAction is one special (literal kind, target carrier)
// cast cell whose behavior is not the per-kind default.
type castLitAction uint8

const (
	castActIntRaw       castLitAction = iota // LitInt as int: value kept, unboxed
	castActInt64Raw                          // LitInt as int64: value kept, boxed
	castActEncodeTarget                      // literal re-encoded through the target carrier (same-carrier float)
)

type castLitKey struct {
	kind   dialect.LiteralKind
	target dialect.BuiltinType
}

// castLitSpecialTable: same-carrier numeric literal casts keep
// their value (probes I5P8/S009 `5 as int`, I5P15 `1.5 as
// float` — the float cell is a probe-backed Inc5 correction:
// emit previously read the zero slot there); every other
// numeric-literal cast cell reads the target zero slot through
// the per-kind default below (probes I5P1/I5P3/I5P6/I5P7/
// I5P9/I5P12–I5P14, matching sema's cast-literal verdicts).
var castLitSpecialTable = map[castLitKey]castLitAction{
	{dialect.LitInt, dialect.BuiltinInt}:     castActIntRaw,
	{dialect.LitInt, dialect.BuiltinInt64}:   castActInt64Raw,
	{dialect.LitFloat, dialect.BuiltinFloat}: castActEncodeTarget,
}

// castLitMode is the per-literal-kind default when no special
// cell matches.
type castLitMode uint8

const (
	castModeFallthrough castLitMode = iota
	// Numeric literal kinds: an unmatched scalar target reads
	// its zero slot; a target with no carrier row falls through
	// to natural literal encoding (pre-Inc5 behavior).
	castModeNumericZero
	// Non-numeric kinds: encode into the literal's own carrier,
	// zero into any other carrier, fall through otherwise.
	castModeMatchCarrier
	castModeNilZero
)

var castLitDefaultMode = map[dialect.LiteralKind]castLitMode{
	dialect.LitInt:    castModeNumericZero,
	dialect.LitFloat:  castModeNumericZero,
	dialect.LitImag:   castModeNumericZero,
	dialect.LitString: castModeMatchCarrier,
	dialect.LitBool:   castModeMatchCarrier,
	dialect.LitRune:   castModeMatchCarrier,
	dialect.LitColor:  castModeMatchCarrier,
	dialect.LitNil:    castModeNilZero,
}

// litCarrierByKind is the carrier a bare literal of each kind
// classifies as. Rune literals read
// as int and imaginary literals as float, the historical
// candidate reading (stock rejects rune->int; divergence
// recorded in Inc4, unchanged by Inc5).
var litCarrierByKind = map[dialect.LiteralKind]dialect.BuiltinType{
	dialect.LitInt:    dialect.BuiltinInt,
	dialect.LitRune:   dialect.BuiltinInt,
	dialect.LitFloat:  dialect.BuiltinFloat,
	dialect.LitImag:   dialect.BuiltinFloat,
	dialect.LitString: dialect.BuiltinString,
	dialect.LitBool:   dialect.BuiltinBool,
	dialect.LitColor:  dialect.BuiltinColor,
}

// --- enum value decode -------------------------------------------------

// enumDecodeAction is one enum-decode row.
type enumDecodeAction uint8

const (
	enumDecodeUnsupported enumDecodeAction = iota
	enumDecodeStringText                   // string-carrier enums: decoded text verbatim
	enumDecodeStringRune                   // string-carrier enums: rune as one-char string
	enumDecodeStringInt                    // string-carrier enums: int formatted decimal
	enumDecodeColorInt                     // color member: expanded integer value
	enumDecodeIntCarrier                   // int member: boxed iff the carrier row says BoxedInt64
)

// enumDecodeCarrierFamilies holds carriers whose decode rules are
// their own family (today only string). A carrier with a family
// row but no row for the literal kind is undecodable; carriers
// without a family use enumDecodeDefaultByKind.
var enumDecodeCarrierFamilies = map[dialect.BuiltinType]map[dialect.LiteralKind]enumDecodeAction{
	dialect.BuiltinString: {
		dialect.LitString: enumDecodeStringText,
		dialect.LitRune:   enumDecodeStringRune,
		dialect.LitInt:    enumDecodeStringInt,
	},
}

var enumDecodeDefaultByKind = map[dialect.LiteralKind]enumDecodeAction{
	dialect.LitColor: enumDecodeColorInt,
	dialect.LitInt:   enumDecodeIntCarrier,
}

// runEnumDecode executes one enum-decode row, preserving the
// pre-table diagnostics verbatim.
func (b *builder) runEnumDecode(action enumDecodeAction, carrier dialect.BuiltinType, v dialect.LiteralValue, span contract.Span) *wire.Msg {
	switch action {
	case enumDecodeStringText:
		return wire.VarValueString(v.StrVal())
	case enumDecodeStringRune:
		return wire.VarValueString(string(v.RuneVal()))
	case enumDecodeStringInt:
		if n, ok := v.Int64(); ok {
			return wire.VarValueString(strconv.FormatInt(n, 10))
		}
	case enumDecodeColorInt:
		if c, ok := v.ColorVal(); ok {
			return wire.VarValueInt(c)
		}
		b.unsupported(span, "enum color value undecodable")
		return wire.NewMsg(wire.MsgVarValue)
	case enumDecodeIntCarrier:
		n, ok := v.Int64()
		if !ok {
			break
		}
		if row, ok := dialect.CarrierOf(carrier); ok && row.BoxedInt64 {
			return wire.VarValueInt64(uint64(n))
		}
		return wire.VarValueInt(n)
	}
	b.unsupported(span, "enum value undecodable (kind %d)", v.Kind)
	return wire.NewMsg(wire.MsgVarValue)
}

// --- assembly literal targets ------------------------------------------

// enumItemTargetByKind picks the assembly enum-item literal
// target carrier by literal kind; kinds without a row encode
// against the int carrier (the V1 kind default in emitEnumAssembly).
var enumItemTargetByKind = map[dialect.LiteralKind]dialect.BuiltinType{
	dialect.LitString: dialect.BuiltinString,
	dialect.LitColor:  dialect.BuiltinColor,
}

// assemblyDefaultInt reports whether a field-default literal is
// the assembly int64 cell: LitInt into an int64 field encodes as
// the unboxed assembly int (V1 defaultValueMsg), not the boxed
// graph form the encode table would produce.
func assemblyDefaultInt(lit dialect.LiteralValue, target ir.TypeRef) (*wire.Msg, bool) {
	if n, ok := lit.Int64(); ok && carrierOf(target) == dialect.BuiltinInt64 {
		return wire.VarValueInt(n), true
	}
	return nil, false
}
