package dialect

// LiteralKind classifies one atomic literal spelling (GRAMMAR
// §10.2). It is the value-level kind: the frontend parser owns
// the AST spelling kinds and lower copies verdicts into IR, but
// the parsed value that sema/emit/wire consume carries exactly
// this one kind, so no stage re-derives meaning from spelling.
type LiteralKind uint8

const (
	LitInt LiteralKind = iota + 1
	LitFloat
	LitImag
	LitString
	LitRune
	LitBool
	LitNil
	LitColor
	// LitVector2/LitVector3 are synthetic literal values minted
	// by sema for vector-carried enum members (stock probe
	// 2026-12-30: Vector2{1.0, 2.0} as an enum member value);
	// appended so existing kind values stay frozen.
	LitVector2
	LitVector3
)

// Decimal holds the exact decimal parts of a numeric literal:
// sign, coefficient digits (integer scaled by 10^Exp), and the
// decimal exponent. Digits is the spelling's digit sequence with
// sign, point, exponent marker, and underscores removed; float
// spellings may carry leading zeros, which the wire encoder
// trims. Rounding to stock's 18 significant digits happens at
// wire encode time (the stock encoding fact), never here.
type Decimal struct {
	Neg    bool
	Digits string
	Exp    int32
}

// LiteralValue is a literal parsed exactly once by the frontend
// (frontend/ast.ParseLiteralValue) and consumed typed by every
// later stage. It is a sealed envelope: Kind
// classifies the spelling for dispatch, Lit carries the
// payload selected by Kind. Payload fields for other kinds do
// not exist, so an impossible combination (a string payload on
// an int kind, an I64OK flag on a float) is unrepresentable
// instead of a convention. The *OK flags inside payloads mean
// "spelling parsed but not representable here" and stay data,
// not a re-parse: consumers branch on them exactly where the
// old per-stage parsers branched on their error returns.
type LiteralValue struct {
	Kind LiteralKind
	Lit  LiteralPayload
}

// LiteralPayload is sealed to this package.
type LiteralPayload interface{ isLiteralPayload() }

// IntLit is a LitInt value: I64/I64OK use strconv base-0
// semantics (0x/0b/0o prefixes and legacy leading-zero octal,
// per stock probe I4P15; I64OK=false on overflow or invalid
// digit); Dec/DecOK hold exact decimal parts for plain decimal
// spellings only (stock's BigFloat compiler rejects prefixed
// and leading-zero int spellings, probes I4P18/I4P21).
type IntLit struct {
	I64   int64
	I64OK bool
	Dec   Decimal
	DecOK bool
}

func (*IntLit) isLiteralPayload() {}

// FloatLit is a LitFloat value: F64/F64OK via strconv.ParseFloat
// (hex floats included, probe I4P8); Dec/DecOK for decimal
// spellings only (probe I4P22).
type FloatLit struct {
	F64   float64
	F64OK bool
	Dec   Decimal
	DecOK bool
}

func (*FloatLit) isLiteralPayload() {}

// ImagLit is a LitImag value: no payload fields — stock rejects
// imaginary literals into numeric targets (probe I4P13) and the
// kind stays distinct so that rejection is structural.
type ImagLit struct{}

func (*ImagLit) isLiteralPayload() {}

// StringLit is a LitString value (escape-decoded; raw strings
// decode escapes too, probe I4P19).
type StringLit struct{ Str string }

func (*StringLit) isLiteralPayload() {}

// RuneLit is a LitRune value (first decoded rune).
type RuneLit struct{ Rune rune }

func (*RuneLit) isLiteralPayload() {}

// BoolLit is a LitBool value.
type BoolLit struct{ Bool bool }

func (*BoolLit) isLiteralPayload() {}

// ColorLit is a LitColor value: Color is the sign-extended
// int32 of the expanded #RGB/#RGBA/#RRGGBB/#RRGGBBAA form
// (probe I4P10); ColorOK reports one of the four legal lengths.
type ColorLit struct {
	Color   int64
	ColorOK bool
}

func (*ColorLit) isLiteralPayload() {}

// Vector2Lit is a LitVector2 value: the resolved components
// of a Vector2{...} enum member (stock probe 2026-12-30).
type Vector2Lit struct {
	Comps [2]float64
	OK    bool
}

func (*Vector2Lit) isLiteralPayload() {}

// Vector3Lit is a LitVector3 value: the resolved components
// of a Vector3{...} enum member.
type Vector3Lit struct {
	Comps [3]float64
	OK    bool
}

func (*Vector3Lit) isLiteralPayload() {}

// NilLit is a LitNil value: no payload.
type NilLit struct{}

func (*NilLit) isLiteralPayload() {}

// IntLiteralOf builds a LitInt value from an already-computed
// integer (synthetic literals lower/emit mint internally).
func IntLiteralOf(n int64) LiteralValue {
	return LiteralValue{Kind: LitInt, Lit: &IntLit{I64: n, I64OK: true}}
}

// StringLiteralOf builds a LitString value from decoded text.
func StringLiteralOf(s string) LiteralValue {
	return LiteralValue{Kind: LitString, Lit: &StringLit{Str: s}}
}

// Vector2LiteralOf builds a LitVector2 value from resolved
// components (sema enum-member synthesis).
func Vector2LiteralOf(comps [2]float64) LiteralValue {
	return LiteralValue{Kind: LitVector2, Lit: &Vector2Lit{Comps: comps, OK: true}}
}

// Vector3LiteralOf builds a LitVector3 value from resolved
// components (sema enum-member synthesis).
func Vector3LiteralOf(comps [3]float64) LiteralValue {
	return LiteralValue{Kind: LitVector3, Lit: &Vector3Lit{Comps: comps, OK: true}}
}

// Int64 returns the int64 payload when the value is a
// representable LitInt.
func (v LiteralValue) Int64() (int64, bool) {
	if p, ok := v.Lit.(*IntLit); ok && p.I64OK {
		return p.I64, true
	}
	return 0, false
}

// UncompilableFor reports whether this spelling cannot be
// represented in the target carrier's literal form — the
// single representability verdict every stage consumes
// (stock Error_UncompilableValue family, probes I4P*):
// BigFloat targets take only exact decimal parts (plain
// decimal ints/floats), every other numeric target takes
// the parsed int64/float64 form, colors take the four
// legal hex lengths, and imaginary spellings never
// compile. String/bool/nil spellings always represent.
func (v LiteralValue) UncompilableFor(carrier BuiltinType) bool {
	switch lit := v.Lit.(type) {
	case *IntLit:
		if carrier == BuiltinBigFloat {
			return !lit.DecOK
		}
		return !lit.I64OK
	case *FloatLit:
		if carrier == BuiltinBigFloat {
			return !lit.DecOK
		}
		return !lit.F64OK
	case *ColorLit:
		return !lit.ColorOK
	case *ImagLit:
		return true
	}
	return false
}

// Float64 returns the float64 payload when the value is a
// representable LitFloat.
func (v LiteralValue) Float64() (float64, bool) {
	if p, ok := v.Lit.(*FloatLit); ok && p.F64OK {
		return p.F64, true
	}
	return 0, false
}

// DecimalOf returns the exact decimal parts when the spelling
// has them (plain decimal int/float only).
func (v LiteralValue) DecimalOf() (Decimal, bool) {
	switch p := v.Lit.(type) {
	case *IntLit:
		return p.Dec, p.DecOK
	case *FloatLit:
		return p.Dec, p.DecOK
	}
	return Decimal{}, false
}

// StrVal returns the decoded string payload ("" for non-strings).
func (v LiteralValue) StrVal() string {
	if p, ok := v.Lit.(*StringLit); ok {
		return p.Str
	}
	return ""
}

// RuneVal returns the decoded rune payload (0 for non-runes).
func (v LiteralValue) RuneVal() rune {
	if p, ok := v.Lit.(*RuneLit); ok {
		return p.Rune
	}
	return 0
}

// BoolVal returns the bool payload (false for non-bools).
func (v LiteralValue) BoolVal() bool {
	if p, ok := v.Lit.(*BoolLit); ok {
		return p.Bool
	}
	return false
}

// ColorVal returns the expanded color payload when the spelling
// has a legal length.
func (v LiteralValue) ColorVal() (int64, bool) {
	if p, ok := v.Lit.(*ColorLit); ok && p.ColorOK {
		return p.Color, true
	}
	return 0, false
}

// Vector2Val returns the components of a LitVector2 value.
func (v LiteralValue) Vector2Val() ([2]float64, bool) {
	if p, ok := v.Lit.(*Vector2Lit); ok && p.OK {
		return p.Comps, true
	}
	return [2]float64{}, false
}

// Vector3Val returns the components of a LitVector3 value.
func (v LiteralValue) Vector3Val() ([3]float64, bool) {
	if p, ok := v.Lit.(*Vector3Lit); ok && p.OK {
		return p.Comps, true
	}
	return [3]float64{}, false
}
