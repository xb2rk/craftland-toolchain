package emit

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// Carrier behavior, one owner: dialect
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

// encodeFunc is one row's encoding behaviour for a
// (literal kind, target carrier) cell. Phase 8R Inc9b: the
// tables hold the functions themselves (the Inc5 plan-enum +
// switch indirection is gone). The *OK verdicts are the
// frontend parse results (Inc4, sealed payloads since Inc8):
// a spelling that parsed but is not representable in the
// target form reports unsupported and yields the same
// placeholder the pre-table switch returned.
type encodeFunc func(b *builder, lit *ir.LiteralPayload, target ir.TypeRef, span contract.Span) *wire.Msg

type encodeKey struct {
	kind   dialect.LiteralKind
	target dialect.BuiltinType
}

// encodeSpecialTable holds only the cells where the target
// carrier changes the encoding. Every other cell falls back
// to encodeDefaultTable by literal kind.
var encodeSpecialTable = map[encodeKey]encodeFunc{
	{dialect.LitInt, dialect.BuiltinBigFloat}:   encodeBigFloatDec,
	{dialect.LitFloat, dialect.BuiltinBigFloat}: encodeBigFloatDec,
	{dialect.LitImag, dialect.BuiltinBigFloat}:  encodeBigFloatDec,
	{dialect.LitInt, dialect.BuiltinInt64}:      encodeInt64Value,
}

var encodeDefaultTable = map[dialect.LiteralKind]encodeFunc{
	dialect.LitInt:     encodeIntRange,
	dialect.LitFloat:   encodeFloatValue,
	dialect.LitImag:    encodeFloatValue,
	dialect.LitString:  encodeStringValue,
	dialect.LitBool:    encodeBoolValue,
	dialect.LitNil:     encodeNilValue,
	dialect.LitRune:    encodeRuneValue,
	dialect.LitColor:   encodeColorValue,
	dialect.LitVector2: encodeVector2Value,
	dialect.LitVector3: encodeVector3Value,
}

const (
	minInt32 = -2147483648
	maxInt32 = 2147483647
)

func encodeBigFloatDec(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	if dec, ok := lit.Value.DecimalOf(); ok {
		return wire.VarValueBigFloat(dec)
	}
	b.unsupported(span, "unsupported BigFloat literal %q", lit.Text)
	return wire.VarValueInt(0)
}

func encodeInt64Value(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	n, ok := lit.Value.Int64()
	if !ok {
		b.unsupported(span, "unsupported int literal %q", lit.Text)
		return wire.VarValueInt(0)
	}
	return wire.VarValueInt64(uint64(n))
}

func encodeIntRange(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	n, ok := lit.Value.Int64()
	if !ok {
		b.unsupported(span, "unsupported int literal %q", lit.Text)
		return wire.VarValueInt(0)
	}
	if n < minInt32 || n > maxInt32 {
		return wire.VarValueInt64(uint64(n))
	}
	return wire.VarValueInt(n)
}

func encodeFloatValue(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	f, ok := lit.Value.Float64()
	if !ok {
		b.unsupported(span, "unsupported float literal %q", lit.Text)
		return wire.VarValueFloat(0)
	}
	return wire.VarValueFloat(f)
}

func encodeStringValue(_ *builder, lit *ir.LiteralPayload, _ ir.TypeRef, _ contract.Span) *wire.Msg {
	return wire.VarValueString(lit.Value.StrVal())
}

func encodeBoolValue(_ *builder, lit *ir.LiteralPayload, _ ir.TypeRef, _ contract.Span) *wire.Msg {
	return wire.VarValueBool(lit.Value.BoolVal())
}

func encodeNilValue(_ *builder, _ *ir.LiteralPayload, _ ir.TypeRef, _ contract.Span) *wire.Msg {
	return wire.NewMsg(wire.MsgVarValue)
}

func encodeRuneValue(_ *builder, lit *ir.LiteralPayload, _ ir.TypeRef, _ contract.Span) *wire.Msg {
	return wire.VarValueInt(int64(lit.Value.RuneVal()))
}

func encodeColorValue(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	if c, ok := lit.Value.ColorVal(); ok {
		return wire.VarValueInt(c)
	}
	b.unsupported(span, "unsupported color literal %q", lit.Text)
	return wire.VarValueInt(0)
}

func encodeVector2Value(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	if comps, ok := lit.Value.Vector2Val(); ok {
		return wire.VarValueVector2(comps[0], comps[1])
	}
	b.unsupported(span, "unsupported Vector2 literal %q", lit.Text)
	return wire.NewMsg(wire.MsgVarValue)
}

func encodeVector3Value(b *builder, lit *ir.LiteralPayload, _ ir.TypeRef, span contract.Span) *wire.Msg {
	if comps, ok := lit.Value.Vector3Val(); ok {
		return wire.VarValueVector3(comps[0], comps[1], comps[2])
	}
	b.unsupported(span, "unsupported Vector3 literal %q", lit.Text)
	return wire.NewMsg(wire.MsgVarValue)
}

// --- enum value decode -------------------------------------------------

// enumDecodeFunc is one enum-decode row's behaviour
// (Phase 8R Inc9b func-table form of the Inc5 action enum).
// Handled=false falls through to the generic undecodable
// diagnostic in runEnumDecode.
type enumDecodeFunc func(b *builder, carrier dialect.BuiltinType, v dialect.LiteralValue, span contract.Span) (*wire.Msg, bool)

// enumDecodeFamilyTable holds carriers whose decode rules are
// their own family (today only string). A carrier with a
// family but no row for the literal kind is undecodable;
// carriers without a family use enumDecodeDefaultTable.
var enumDecodeFamilyTable = map[dialect.BuiltinType]map[dialect.LiteralKind]enumDecodeFunc{
	dialect.BuiltinString: {
		dialect.LitString: decodeStringText,
		dialect.LitRune:   decodeStringRune,
		dialect.LitInt:    decodeStringInt,
	},
	// Type/EventID/Property element enums box their int
	// operands to int64 (stock probe 2026-12-30:
	// BuiltInUIType operands are IsInt64=1).
	dialect.BuiltinTypeType: {
		dialect.LitInt: decodeBoxedInt,
	},
	dialect.BuiltinEventID: {
		dialect.LitInt: decodeBoxedInt,
	},
	dialect.BuiltinProperty: {
		dialect.LitInt: decodeBoxedInt,
	},
}

func decodeBoxedInt(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	if n, ok := v.Int64(); ok {
		return wire.VarValueInt64(uint64(n)), true
	}
	return nil, false
}

var enumDecodeDefaultTable = map[dialect.LiteralKind]enumDecodeFunc{
	dialect.LitColor:   decodeColorInt,
	dialect.LitInt:     decodeIntCarrier,
	dialect.LitFloat:   decodeFloatValue,
	dialect.LitBool:    decodeBoolValue,
	dialect.LitVector2: decodeVector2Value,
	dialect.LitVector3: decodeVector3Value,
}

func decodeFloatValue(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	if f, ok := v.Float64(); ok {
		return wire.VarValueFloat(f), true
	}
	return nil, false
}

func decodeBoolValue(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	return wire.VarValueBool(v.BoolVal()), true
}

func decodeVector2Value(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	if comps, ok := v.Vector2Val(); ok {
		return wire.VarValueVector2(comps[0], comps[1]), true
	}
	return nil, false
}

func decodeVector3Value(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	if comps, ok := v.Vector3Val(); ok {
		return wire.VarValueVector3(comps[0], comps[1], comps[2]), true
	}
	return nil, false
}

func decodeStringText(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	return wire.VarValueString(v.StrVal()), true
}

func decodeStringRune(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	return wire.VarValueString(string(v.RuneVal())), true
}

func decodeStringInt(_ *builder, _ dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	if n, ok := v.Int64(); ok {
		return wire.VarValueString(strconv.FormatInt(n, 10)), true
	}
	return nil, false
}

func decodeColorInt(b *builder, _ dialect.BuiltinType, v dialect.LiteralValue, span contract.Span) (*wire.Msg, bool) {
	if c, ok := v.ColorVal(); ok {
		return wire.VarValueInt(c), true
	}
	b.unsupported(span, "enum color value undecodable")
	return wire.NewMsg(wire.MsgVarValue), true
}

func decodeIntCarrier(_ *builder, carrier dialect.BuiltinType, v dialect.LiteralValue, _ contract.Span) (*wire.Msg, bool) {
	n, ok := v.Int64()
	if !ok {
		return nil, false
	}
	if row, ok := dialect.CarrierOf(carrier); ok && row.BoxedInt64 {
		return wire.VarValueInt64(uint64(n)), true
	}
	return wire.VarValueInt(n), true
}

// runEnumDecode dispatches through the decode func-tables,
// preserving the pre-table diagnostics verbatim.
func (b *builder) runEnumDecode(carrier dialect.BuiltinType, v dialect.LiteralValue, span contract.Span) *wire.Msg {
	var fn enumDecodeFunc
	if fam, hasFam := enumDecodeFamilyTable[carrier]; hasFam {
		fn = fam[v.Kind]
	} else {
		fn = enumDecodeDefaultTable[v.Kind]
	}
	if fn != nil {
		if m, handled := fn(b, carrier, v, span); handled {
			return m
		}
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
