package carrier

// Carrier knowledge for the OB56 type system lives in one descriptor
// registry (D-050, wave V2-2). Before this slice the same facts were
// re-encoded as string switches in at least six places: the wire zero
// (scalarDefault), the source zero literal (scalarZeroLiteral), literal
// classification (primitiveLiteralType), enum carrier inference and
// decoding (enumLiteralCarrier/enumValues), the runtime-cast target list
// (runtimeCastTarget), and the literal encoder (encodeLiteralValue).
// Adding a carrier (bool/string/Color beside int, as happened in the
// past) meant editing every switch consistently.
//
// Each carrierDescriptor now owns its facts exactly once:
//
//   - pinID: the pinned OB56 mirror ID, validated on every builtin load
//     by validateBuiltinScalars (drift fails closed, D-033); hasPin=false
//     means the type is not part of the pinned scalar table.
//   - zeroLiteral/zero: the source-text zero and its wire encoding.
//     zero == nil marks a name that is registered (for pins or cast
//     targets) but is not a value carrier - scalarCarrier never stops
//     there, matching the old scalarDefault == nil behavior.
//   - matchPrimitive: literal classification for operand typing
//     (primitiveLiteralType). Vector literals deliberately have none;
//     bindVectorLiteral handles them structurally.
//   - matchEnum/enumConstraint: enum carrier classification. The int
//     descriptor carries the OB56 int32-range constraint, so enum
//     inference stays a registry lookup instead of a special case.
//   - decodeEnum: per-member enum value decoding with the integer
//     auto-increment state threaded through.
//   - encode: literal text to wire VarValue for encodeLiteralValue.
//   - numeric/boxedInt64: ordering and int64-boxing classification.
//   - runtimeCast: membership in the runtimeCastTarget set.
//   - namedBase: whether enumBaseName reports the carrier name as the
//     enum element type (false for int/string, whose bases are implied).
//
// Adding a carrier for a future dialect means adding one descriptor
// (plus a parity test); no switch elsewhere changes. Type-name checks
// that are about operand typing rather than carrier resolution (for
// example arithmetic operand rules in operators.go) intentionally stay
// where they are.

import (
	"fmt"
	"strconv"
	"strings"

	"craftland/compiler/internal/alloc"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/syntax"
)

// Pinned OB56 mirror IDs for the carrier types (validated against the
// mirror on every builtin load by the pipeline; drift fails closed).
const (
	pinObject  = 0
	pinBool    = 2
	pinInt     = 3
	pinFloat   = 4
	pinString  = 5
	pinVector3 = 6
	pinVector2 = 159
	pinColor   = 87
	pinInt64   = 108
	pinType    = 1027
)

type carrierDescriptor struct {
	name string

	pinID       uint64
	hasPin      bool
	pinRequired bool

	zeroLiteral string
	zero        func() *wire.Msg

	matchPrimitive func(t string) bool
	matchEnum      func(t string) bool
	enumConstraint func(t string) bool
	encode         func(t string) *wire.Msg
	decodeEnum     func(t string, v *alloc.EnumValue, autoNext *int64) bool

	// literalPrefix, when set, makes this descriptor a prefix carrier in
	// encodeLiteralValue dispatch (Color "#", Vector2{, ...), in registry
	// declaration order.
	literalPrefix string

	numeric     bool
	boxedInt64  bool
	runtimeCast bool
	namedBase   bool
}

type Registry struct {
	byName map[string]*carrierDescriptor
	// all keeps declaration order, which is load-bearing in two places:
	// literalKind checks matchers in order (bool, string, int, Color,
	// float) and prefix encode dispatch visits Color before the vector
	// Table. Do not sort.
	all []*carrierDescriptor
}

func (r *Registry) Lookup(name string) (*carrierDescriptor, bool) {
	d, ok := r.byName[name]
	return d, ok
}

// isValueCarrier reports whether name is a scalar value carrier (has a
// wire zero). This replaces the old scalarDefault(name) != nil test.
func (r *Registry) IsValueCarrier(name string) bool {
	d, ok := r.byName[name]
	return ok && d.zero != nil
}

// zeroLiteral returns the source zero literal for a carrier, or "0" for
// names without one (the old scalarZeroLiteral default branch).
func (r *Registry) ZeroLiteral(name string) string {
	if d, ok := r.byName[name]; ok && d.zeroLiteral != "" {
		return d.zeroLiteral
	}
	return "0"
}

func (r *Registry) IsNumeric(name string) bool {
	d, ok := r.byName[name]
	return ok && d.numeric
}

func (r *Registry) IsBoxedInt64(name string) bool {
	d, ok := r.byName[name]
	return ok && d.boxedInt64
}

func (r *Registry) IsRuntimeCast(name string) bool {
	d, ok := r.byName[name]
	return ok && d.runtimeCast
}

// literalKind classifies a literal by primitive operand typing. Port of
// the old primitiveLiteralType switch, matcher order preserved.
func (r *Registry) LiteralKind(s string) string {
	for _, d := range r.all {
		if d.matchPrimitive != nil && d.matchPrimitive(s) {
			return d.name
		}
	}
	return ""
}

// enumLiteralKind classifies one explicit enum member literal by its
// language carrier, applying the descriptor constraint (int32 range for
// int). An empty literal yields ("", true): it carries no vote, matching
// the old enumLiteralCarrier contract.
func (r *Registry) EnumLiteralKind(lit string) (string, bool) {
	t := strings.TrimSpace(lit)
	if t == "" {
		return "", true
	}
	for _, d := range r.all {
		if d.matchEnum == nil || !d.matchEnum(t) {
			continue
		}
		if d.enumConstraint != nil && !d.enumConstraint(t) {
			return "", false
		}
		return d.name, true
	}
	return "", false
}

// Pin is one pinned carrier identity, validated against the mirror by
// the caller (the pipeline owns pin validation timing and errors).
type Pin struct {
	Name     string
	ID       uint64
	Required bool
}

// Pins returns every descriptor pin in declaration order.
// PinType is the pinned mirror ID of the Type identity type.
const PinType = pinType

// PinBool is the pinned mirror ID of the bool carrier.
const PinBool = pinBool

// PinInt is the pinned mirror ID of the int carrier.
const PinInt = pinInt

// PinFloat is the pinned mirror ID of the float carrier.
const PinFloat = pinFloat

// PinColor is the pinned mirror ID of the color carrier.
const PinColor = pinColor

// PinInt64 is the pinned mirror ID of the int64 carrier.
const PinInt64 = pinInt64

// PinObject is the pinned mirror ID of the object carrier.
const PinObject = pinObject

// PinVector2 is the pinned mirror ID of the Vector2 carrier.
const PinVector2 = pinVector2

// PinVector3 is the pinned mirror ID of the Vector3 carrier.
const PinVector3 = pinVector3

// PinString is the pinned mirror ID of the string carrier.
const PinString = pinString

// PinID returns the pinned mirror ID for a carrier/type name.
func (r *Registry) PinID(name string) (uint64, bool) {
	d, ok := r.byName[name]
	if !ok || !d.hasPin {
		return 0, false
	}
	return d.pinID, true
}

func (r *Registry) Pins() []Pin {
	var out []Pin
	for _, d := range r.all {
		if d.hasPin {
			out = append(out, Pin{Name: d.name, ID: d.pinID, Required: d.pinRequired})
		}
	}
	return out
}

// ValidatePins checks every registry pin against the mirror's type
// table, failing closed on drift (same errors the pipeline wrapper
// produced before V2-4b).
func (r *Registry) ValidatePins(typesByName map[string]uint64) error {
	for _, s := range r.Pins() {
		id, ok := typesByName[s.Name]
		if !ok {
			if s.Required {
				return fmt.Errorf("builtin scalar %q missing from pinned mirror", s.Name)
			}
			continue
		}
		if id != s.ID {
			return fmt.Errorf("builtin scalar %q id=%d, want pinned OB56 id=%d", s.Name, id, s.ID)
		}
	}
	return nil
}

// ZeroWire returns the wire zero for a value carrier, or nil when the
// name is not a value carrier.
func (r *Registry) ZeroWire(name string) *wire.Msg {
	d, ok := r.byName[name]
	if !ok || d.zero == nil {
		return nil
	}
	return d.zero()
}
func (r *Registry) EncodeLiteral(text, typeText string) *wire.Msg {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil
	}
	for _, d := range r.all {
		if d.literalPrefix != "" && d.encode != nil && (typeText == d.name || strings.HasPrefix(t, d.literalPrefix)) {
			return d.encode(t)
		}
	}
	if t == "true" || t == "false" {
		if d, ok := r.byName["bool"]; ok {
			return d.encode(t)
		}
	}
	for _, name := range []string{"float", "int64", "BigFloat", "string"} {
		if typeText == name {
			if d, ok := r.byName[name]; ok && d.encode != nil {
				return d.encode(t)
			}
			return nil
		}
	}
	if matchStringLiteral(t) {
		if d, ok := r.byName["string"]; ok {
			return d.encode(t)
		}
	}
	return encodeUntypedLiteral(t)
}

func encodeUntypedLiteral(t string) *wire.Msg {
	if n, ok := syntax.ParseIntegerLiteral(t); ok {
		if n < -2147483648 || n > 2147483647 {
			return wire.BoxedInt64Value(uint64(n))
		}
		return wire.VarValueInt(n)
	}
	if f, err := strconv.ParseFloat(t, 64); err == nil {
		return wire.VarValueFloat(f)
	}
	return nil
}

// Table is the OB56 carrier registry. Declaration order matters; see
// the Registry comment. It is built in init() rather than a var
// initializer because a descriptor zero func reaches literalVarValue,
// which reaches encodeLiteralValue, which reads Table - a var
// initializer would be an initialization cycle.
var Table *Registry

func init() { Table = newOB56CarrierRegistry(nil) }

// ForDescriptor builds a carrier registry whose mirror pins come from
// the descriptor's CarrierPins table — the single source of truth for
// pin IDs. A nil descriptor returns the legacy OB56 Table. Missing
// required pins are an error, never a silent zero.
func ForDescriptor(d *dialect.Descriptor) (*Registry, error) {
	if d == nil {
		return Table, nil
	}
	if d.CarrierPins == nil {
		return nil, fmt.Errorf("carrier: descriptor %q has no carrier pins", d.ID)
	}
	for _, name := range dialect.RequiredCarrierPinNames {
		if _, ok := d.CarrierPins[name]; !ok {
			return nil, fmt.Errorf("carrier: descriptor %q missing pin %q", d.ID, name)
		}
	}
	return newOB56CarrierRegistry(d.CarrierPins), nil
}

func newOB56CarrierRegistry(pins map[string]uint64) *Registry {
	r := &Registry{byName: map[string]*carrierDescriptor{}}
	add := func(d *carrierDescriptor) { r.all = append(r.all, d); r.byName[d.name] = d }
	// pinOf resolves one pin ID: from the descriptor table when pins
	// are supplied (missing optional pin => no pin), else the legacy
	// OB56 default. This keeps Table's behaviour byte-identical for
	// callers that have not threaded a descriptor yet.
	pinOf := func(name string, legacy uint64) (uint64, bool) {
		if pins == nil {
			return legacy, true
		}
		v, ok := pins[name]
		return v, ok
	}
	boolID, boolHas := pinOf("bool", pinBool)
	stringID, stringHas := pinOf("string", pinString)
	intID, intHas := pinOf("int", pinInt)
	int64ID, int64Has := pinOf("int64", pinInt64)
	colorID, colorHas := pinOf("Color", pinColor)
	floatID, floatHas := pinOf("float", pinFloat)
	vector3ID, vector3Has := pinOf("Vector3", pinVector3)
	vector2ID, vector2Has := pinOf("Vector2", pinVector2)
	objectID, objectHas := pinOf("object", pinObject)
	typeID, typeHas := pinOf("Type", pinType)
	componentID, componentHas := pinOf("Component", 164)
	eventIDPin, eventIDHas := pinOf("EventID", 358)
	propertyID, propertyHas := pinOf("Property", 180)

	add(&carrierDescriptor{
		name: "bool", pinID: boolID, hasPin: boolHas, pinRequired: true,
		zeroLiteral:    "false",
		zero:           func() *wire.Msg { return wire.VarValueBool(false) },
		matchPrimitive: matchBoolLiteral, matchEnum: matchBoolLiteral,
		encode:      func(t string) *wire.Msg { return wire.VarValueBool(t == "true") },
		decodeEnum:  decodeLiteralEnum,
		runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "string", pinID: stringID, hasPin: stringHas, pinRequired: true,
		zeroLiteral:    "\"\"",
		zero:           func() *wire.Msg { return wire.VarValueString("") },
		matchPrimitive: matchStringLiteral, matchEnum: matchStringLiteral,
		encode: func(t string) *wire.Msg {
			if v, ok := syntax.StringLiteralValue(t); ok {
				return wire.VarValueString(v)
			}
			return nil
		},
		decodeEnum:  decodeStringEnum,
		runtimeCast: true,
	})
	add(&carrierDescriptor{
		name: "int", pinID: intID, hasPin: intHas, pinRequired: true,
		zeroLiteral:    "0",
		zero:           func() *wire.Msg { return wire.VarValueInt(0) },
		matchPrimitive: matchIntLiteral, matchEnum: matchIntLiteral,
		enumConstraint: func(t string) bool {
			n, _ := syntax.ParseIntegerLiteral(t)
			// OB56 can box int64 in a graph, but its enum assembly encoder
			// only accepts the narrower integer literal carrier.
			return n == int64(int32(n))
		},
		decodeEnum: decodeIntEnum,
		numeric:    true, runtimeCast: true,
	})
	add(&carrierDescriptor{
		name: "int64", pinID: int64ID, hasPin: int64Has, pinRequired: true,
		zeroLiteral: "0",
		zero:        func() *wire.Msg { return wire.BoxedInt64Value(0) },
		encode: func(t string) *wire.Msg {
			if n, ok := syntax.ParseIntegerLiteral(t); ok {
				return wire.BoxedInt64Value(uint64(n))
			}
			return nil
		},
		decodeEnum: decodeLiteralEnum,
		numeric:    true, boxedInt64: true, runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "Color", pinID: colorID, hasPin: colorHas,
		zeroLiteral:    "#00000000",
		zero:           func() *wire.Msg { return wire.VarValueInt(0) },
		matchPrimitive: matchColorLiteral, matchEnum: matchColorLiteral,
		encode: func(t string) *wire.Msg {
			if v, ok := syntax.ParseColorLiteral(t); ok {
				return wire.VarValueInt(v)
			}
			return nil
		},
		decodeEnum:    decodeColorEnum,
		literalPrefix: "#", runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "float", pinID: floatID, hasPin: floatHas, pinRequired: true,
		zeroLiteral:    "0",
		zero:           func() *wire.Msg { return Table.EncodeLiteral("0", "float") },
		matchPrimitive: matchFloatLiteral, matchEnum: matchFloatLiteral,
		encode: func(t string) *wire.Msg {
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				return wire.VarValueFloat(f)
			}
			return nil
		},
		decodeEnum: decodeLiteralEnum,
		numeric:    true, runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "Vector3", pinID: vector3ID, hasPin: vector3Has, pinRequired: true,
		zeroLiteral: "Vector3{0,0,0}",
		zero:        func() *wire.Msg { return wire.VarValueVector3(0, 0, 0) },
		matchEnum:   matchVectorEnum("Vector3{", 3),
		encode: func(t string) *wire.Msg {
			if vals, ok := syntax.ParseFloatList(t); ok && len(vals) == 3 {
				return wire.VarValueVector3(vals[0], vals[1], vals[2])
			}
			return nil
		},
		decodeEnum:    decodeLiteralEnum,
		literalPrefix: "Vector3{", runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "Vector2", pinID: vector2ID, hasPin: vector2Has,
		zeroLiteral: "Vector2{0,0}",
		zero:        func() *wire.Msg { return wire.VarValueVector2(0, 0) },
		matchEnum:   matchVectorEnum("Vector2{", 2),
		encode: func(t string) *wire.Msg {
			if vals, ok := syntax.ParseFloatList(t); ok && len(vals) == 2 {
				return wire.VarValueVector2(vals[0], vals[1])
			}
			return nil
		},
		decodeEnum:    decodeLiteralEnum,
		literalPrefix: "Vector2{", runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name:        "Quaternion",
		zeroLiteral: "Quaternion{0,0,0,0}",
		zero:        func() *wire.Msg { return wire.VarValueQuaternion([]float64{0, 0, 0, 0}) },
		// No enum matcher: stock rejects quaternion-carried enums, as
		// before this registry existed.
		encode: func(t string) *wire.Msg {
			if vals, ok := syntax.ParseFloatList(t); ok && len(vals) == 4 {
				return wire.VarValueQuaternion(vals)
			}
			return nil
		},
		decodeEnum:    decodeLiteralEnum,
		literalPrefix: "Quaternion{", runtimeCast: true, namedBase: true,
	})
	add(&carrierDescriptor{
		name: "BigFloat",
		encode: func(t string) *wire.Msg {
			if v, ok := bigFloatLiteralValue(t); ok {
				return v
			}
			return nil
		},
		numeric: true,
	})
	// Registered names without a value carrier: pinned or runtime-cast
	// targets whose zero is the empty VarValue handled by localDefault.
	add(&carrierDescriptor{name: "object", pinID: objectID, hasPin: objectHas, pinRequired: true, runtimeCast: true})
	add(&carrierDescriptor{name: "Type", pinID: typeID, hasPin: typeHas, runtimeCast: true})
	// Identity types pinned in the mirror but not value carriers:
	// registered so ValidatePins covers their IDs from the same
	// descriptor table (previously a second pin list in emit).
	add(&carrierDescriptor{name: "Component", pinID: componentID, hasPin: componentHas, runtimeCast: true})
	add(&carrierDescriptor{name: "EventID", pinID: eventIDPin, hasPin: eventIDHas, runtimeCast: true})
	add(&carrierDescriptor{name: "Property", pinID: propertyID, hasPin: propertyHas, runtimeCast: true})
	add(&carrierDescriptor{name: "LocString", runtimeCast: true})
	return r
}

// --- literal matchers (ported from primitiveLiteralType) ---

func matchBoolLiteral(t string) bool { return t == "true" || t == "false" }

func matchStringLiteral(t string) bool {
	return len(t) >= 2 && t[0] == t[len(t)-1] && (t[0] == '"' || t[0] == 0x60)
}

func matchIntLiteral(t string) bool { _, ok := syntax.ParseIntegerLiteral(t); return ok }

func matchColorLiteral(t string) bool { _, ok := syntax.ParseColorLiteral(t); return ok }

func matchFloatLiteral(t string) bool {
	if u := strings.TrimPrefix(t, "-"); strings.HasPrefix(u, "0x") || strings.HasPrefix(u, "0X") {
		if _, err := strconv.ParseFloat(t, 64); err == nil {
			return true
		}
	}
	if strings.ContainsAny(t, ".eE") {
		if _, err := strconv.ParseFloat(t, 32); err == nil {
			return true
		}
	}
	return false
}

func matchVectorEnum(prefix string, arity int) func(string) bool {
	return func(t string) bool {
		if !strings.HasPrefix(t, prefix) {
			return false
		}
		vals, ok := syntax.ParseFloatList(t)
		return ok && len(vals) == arity
	}
}

// --- enum member decoders (ported from enumValues) ---

func decodeStringEnum(t string, v *alloc.EnumValue, _ *int64) bool {
	v.IsString = true
	if t == "" {
		return true
	}
	s, err := strconv.Unquote(t)
	v.Str = s
	return err == nil
}

func decodeColorEnum(t string, v *alloc.EnumValue, _ *int64) bool {
	if t == "" {
		return false
	}
	color, ok := syntax.ParseColorLiteral(t)
	if !ok {
		return false
	}
	v.Integer = color
	return true
}

func decodeIntEnum(t string, v *alloc.EnumValue, autoNext *int64) bool {
	if t != "" {
		n, ok := syntax.ParseIntegerLiteral(t)
		if !ok {
			// Keep the legacy shape: the member still takes the current
			// auto-increment slot before the enum is rejected.
			v.Integer = *autoNext
			*autoNext++
			return false
		}
		*autoNext = n
	}
	v.Integer = *autoNext
	*autoNext++
	return true
}

// decodeLiteralEnum stores the raw literal for wire encoding through the
// carrier encoder; empty text is invalid for literal-carried enums.
func decodeLiteralEnum(t string, v *alloc.EnumValue, _ *int64) bool {
	v.Literal = t
	return t != ""
}

// bigFloatLiteralValue encodes a BigFloat literal as decimal mantissa *
// 10^exponent with trailing decimal zeros stripped.
func bigFloatLiteralValue(t string) (*wire.Msg, bool) {
	s := strings.TrimSpace(t)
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
	bf := &wire.Msg{V: map[int][]any{}}
	if digits == "" {
		return &wire.Msg{V: map[int][]any{wire.VarValueFieldBigFloatValue: {bf}}}, true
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
		bf.V[wire.BigFloatValueFieldMantissa] = []any{mant}
	}
	if exp10 != 0 {
		bf.V[wire.BigFloatValueFieldExponent] = []any{uint64(int64(exp10))}
	}
	return &wire.Msg{V: map[int][]any{wire.VarValueFieldBigFloatValue: {bf}}}, true

}

// EnumCarrierKind infers the common literal carrier of an enum
// declaration. Empty integer members follow the stock auto-increment
// path (carrier int).
func EnumCarrierKind(d syntax.Decl) (string, bool) {
	kind := ""
	for _, m := range d.Members {
		t := strings.TrimSpace(m.InitText)
		if t == "" {
			continue
		}
		next, ok := Table.EnumLiteralKind(t)
		if !ok {
			return "", false
		}
		if kind == "" {
			kind = next
		} else if kind != next {
			return "", false
		}
	}
	if kind == "" {
		kind = "int"
	}
	return kind, true
}

// EnumBaseName returns the element type name reported for an enum:
// the explicit element type, or the carrier name for carriers whose
// base is not implied (namedBase descriptors).
func EnumBaseName(d syntax.Decl) string {
	if d.ElementType != "" {
		return d.ElementType
	}
	if kind, ok := EnumCarrierKind(d); ok {
		if dc, found := Table.Lookup(kind); found && dc.namedBase {
			return kind
		}
	}
	return ""
}

// DecodeEnumValues decodes every member of an enum declaration through
// its carrier descriptor, returning the values, the pinned item type
// ID, and whether the declaration is valid (mixed carriers, missing
// literal-carried values and bad literals are invalid).
func DecodeEnumValues(d syntax.Decl) ([]alloc.EnumValue, uint64, bool) {
	kind, valid := EnumCarrierKind(d)
	itemType := uint64(pinInt)
	dc, hasDC := Table.Lookup(kind)
	if hasDC && dc.hasPin {
		itemType = dc.pinID
	}
	var out []alloc.EnumValue
	var next int64
	for _, m := range d.Members {
		t := strings.TrimSpace(m.InitText)
		value := alloc.EnumValue{Name: m.Name}
		decode := decodeLiteralEnum
		if hasDC {
			value.Carrier = dc.name
			if dc.decodeEnum != nil {
				decode = dc.decodeEnum
			}
		}
		if !decode(t, &value, &next) {
			valid = false
		}
		out = append(out, value)
	}
	return out, itemType, valid
}
