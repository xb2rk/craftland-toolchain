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
// later stage. Only the fields for Kind are meaningful:
//
//   - LitInt: I64/I64OK (strconv base-0 semantics: 0x/0b/0o
//     prefixes and legacy leading-zero octal, per stock probe
//     I4P15; I64OK=false on overflow or invalid digit) and
//     Dec/DecOK for plain decimal spellings (stock's BigFloat
//     compiler rejects prefixed and leading-zero int spellings,
//     probes I4P18/I4P21).
//   - LitFloat: F64/F64OK (hex floats included, probe I4P8) and
//     Dec/DecOK for decimal spellings only (probe I4P22).
//   - LitImag: no value fields set — stock rejects imaginary
//     literals into numeric targets (probe I4P13) and the
//     historical candidate did too; the kind stays distinct so
//     that rejection is structural, not a parse accident.
//   - LitString: Str (escape-decoded; raw strings decode
//     escapes too, probe I4P19).
//   - LitRune: Rune (first decoded rune, historical decode).
//   - LitBool: Bool.
//   - LitColor: Color (sign-extended int32 of the expanded
//     #RGB/#RGBA/#RRGGBB/#RRGGBBAA form, probe I4P10) and
//     ColorOK for the four legal lengths.
//   - LitNil: no payload.
//
// The *OK flags exist so "spelling parsed but not representable
// here" stays data, not a re-parse: consumers branch on the flag
// exactly where the old per-stage parsers branched on their
// error returns.
type LiteralValue struct {
	Kind    LiteralKind
	I64     int64
	I64OK   bool
	F64     float64
	F64OK   bool
	Str     string
	Bool    bool
	Rune    rune
	Color   int64
	ColorOK bool
	Dec     Decimal
	DecOK   bool
}
