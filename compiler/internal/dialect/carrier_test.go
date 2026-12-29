package dialect_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestCarrierTableCompleteness pins the table's structural
// invariants: every builtin handle (except Unknown) has exactly
// one row, names are unique and round-trip through CarrierByName,
// and declaration order is stable (literal classification order in
// V1 depended on it).
func TestCarrierTableCompleteness(t *testing.T) {
	builtins := dialect.AllBuiltins()
	if len(builtins) != 23 {
		t.Fatalf("AllBuiltins = %d, want 23", len(builtins))
	}
	rows := dialect.AllCarriers()
	if len(rows) != len(builtins) {
		t.Fatalf("AllCarriers = %d rows, want %d", len(rows), len(builtins))
	}
	seen := map[string]bool{}
	for i, b := range builtins {
		row, ok := dialect.CarrierOf(b)
		if !ok {
			t.Fatalf("CarrierOf(%v) not found", b)
		}
		if row.Type != b {
			t.Fatalf("row %d Type = %v, want %v", i, row.Type, b)
		}
		if rows[i].Type != b {
			t.Fatalf("AllCarriers order: row %d Type = %v, want %v", i, rows[i].Type, b)
		}
		if row.Name == "" || seen[row.Name] {
			t.Fatalf("duplicate or empty carrier name %q", row.Name)
		}
		seen[row.Name] = true
		if b.Name() != row.Name {
			t.Fatalf("BuiltinType.Name() = %q, want %q", b.Name(), row.Name)
		}
		byName, ok := dialect.CarrierByName(row.Name)
		if !ok || byName.Type != b {
			t.Fatalf("CarrierByName(%q) = %v, %v; want type %v", row.Name, byName.Type, ok, b)
		}
	}
	if _, ok := dialect.CarrierOf(dialect.BuiltinUnknown); ok {
		t.Fatal("BuiltinUnknown must not have a carrier row")
	}
	if _, ok := dialect.CarrierByName("nope"); ok {
		t.Fatal("unknown name must not resolve")
	}
}

// TestCarrierFacts pins every fact of the 13 V1 value carriers
// (the D-050 registry) row by row. A fact change must be a
// deliberate edit here and in the table, with a GRAMMAR/stock
// source — never a silent drift.
func TestCarrierFacts(t *testing.T) {
	type want = dialect.Carrier
	cases := map[dialect.BuiltinType]want{
		dialect.BuiltinBool: {
			Type: dialect.BuiltinBool, Name: "bool", Scalar: dialect.ScalarBool,
			Pin: 2, HasPin: true, Required: true,
			ZeroLiteral: "false", ZeroKind: dialect.ZeroBool,
			RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralBool, EnumLiteral: dialect.LiteralBool,
			EnumStorage: dialect.EnumStorageLiteralText,
		},
		dialect.BuiltinString: {
			Type: dialect.BuiltinString, Name: "string", Scalar: dialect.ScalarString,
			Pin: 5, HasPin: true, Required: true,
			ZeroLiteral: `""`, ZeroKind: dialect.ZeroString,
			RuntimeCast:      true,
			PrimitiveLiteral: dialect.LiteralString, EnumLiteral: dialect.LiteralString,
			EnumStorage: dialect.EnumStorageString,
		},
		dialect.BuiltinInt: {
			Type: dialect.BuiltinInt, Name: "int", Scalar: dialect.ScalarInt,
			Pin: 3, HasPin: true, Required: true,
			ZeroLiteral: "0", ZeroKind: dialect.ZeroInt,
			Numeric: true, RuntimeCast: true,
			PrimitiveLiteral: dialect.LiteralInt, EnumLiteral: dialect.LiteralInt,
			EnumStorage: dialect.EnumStorageInt32Range,
		},
		dialect.BuiltinInt64: {
			Type: dialect.BuiltinInt64, Name: "int64", Scalar: dialect.ScalarInt,
			Pin: 108, HasPin: true, Required: true,
			ZeroLiteral: "0", ZeroKind: dialect.ZeroBoxedInt64,
			Numeric: true, BoxedInt64: true, RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage: dialect.EnumStorageNone,
		},
		dialect.BuiltinColor: {
			Type: dialect.BuiltinColor, Name: "Color", Scalar: dialect.ScalarUnknown,
			Pin: 87, HasPin: true, Required: false,
			ZeroLiteral: "#00000000", ZeroKind: dialect.ZeroInt,
			RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralColor, EnumLiteral: dialect.LiteralColor,
			EnumStorage:   dialect.EnumStorageInteger,
			LiteralPrefix: "#",
		},
		dialect.BuiltinFloat: {
			Type: dialect.BuiltinFloat, Name: "float", Scalar: dialect.ScalarFloat,
			Pin: 4, HasPin: true, Required: true,
			ZeroLiteral: "0", ZeroKind: dialect.ZeroFloat,
			Numeric: true, RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralFloat, EnumLiteral: dialect.LiteralFloat,
			EnumStorage: dialect.EnumStorageLiteralText,
		},
		dialect.BuiltinVector3: {
			Type: dialect.BuiltinVector3, Name: "Vector3", Scalar: dialect.ScalarUnknown,
			Pin: 6, HasPin: true, Required: true,
			ZeroLiteral: "Vector3{0,0,0}", ZeroKind: dialect.ZeroVector3,
			RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralVector,
			EnumStorage:   dialect.EnumStorageLiteralText,
			LiteralPrefix: "Vector3{",
			Axes:          []dialect.VectorAxis{dialect.VectorAxisX, dialect.VectorAxisY, dialect.VectorAxisZ},
		},
		dialect.BuiltinVector2: {
			Type: dialect.BuiltinVector2, Name: "Vector2", Scalar: dialect.ScalarUnknown,
			Pin: 159, HasPin: true, Required: false,
			ZeroLiteral: "Vector2{0,0}", ZeroKind: dialect.ZeroVector2,
			RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralVector,
			EnumStorage:   dialect.EnumStorageLiteralText,
			LiteralPrefix: "Vector2{",
			Axes:          []dialect.VectorAxis{dialect.VectorAxisX, dialect.VectorAxisY},
		},
		dialect.BuiltinQuaternion: {
			Type: dialect.BuiltinQuaternion, Name: "Quaternion", Scalar: dialect.ScalarUnknown,
			Pin: 151, HasPin: true, Required: false,
			ZeroLiteral: "Quaternion{0,0,0,0}", ZeroKind: dialect.ZeroQuaternion,
			RuntimeCast: true, NamedBase: true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage:   dialect.EnumStorageNone,
			LiteralPrefix: "Quaternion{",
		},
		dialect.BuiltinBigFloat: {
			Type: dialect.BuiltinBigFloat, Name: "BigFloat", Scalar: dialect.ScalarFloat,
			Pin: 69, HasPin: true, Required: false,
			ZeroLiteral: "", ZeroKind: dialect.ZeroBigFloat,
			Numeric:          true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage: dialect.EnumStorageNone,
		},
		dialect.BuiltinObject: {
			Type: dialect.BuiltinObject, Name: "object", Scalar: dialect.ScalarObject,
			Pin: 0, HasPin: true, Required: true,
			ZeroLiteral: "", ZeroKind: dialect.ZeroNone,
			RuntimeCast:      true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage: dialect.EnumStorageNone,
		},
		dialect.BuiltinTypeType: {
			Type: dialect.BuiltinTypeType, Name: "Type", Scalar: dialect.ScalarUnknown,
			Pin: 1027, HasPin: true, Required: false,
			ZeroLiteral: "", ZeroKind: dialect.ZeroNone,
			RuntimeCast:      true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage: dialect.EnumStorageNone,
		},
		dialect.BuiltinLocString: {
			Type: dialect.BuiltinLocString, Name: "LocString", Scalar: dialect.ScalarString,
			Pin: 149, HasPin: true, Required: false,
			ZeroLiteral: "", ZeroKind: dialect.ZeroNone,
			RuntimeCast:      true,
			PrimitiveLiteral: dialect.LiteralNone, EnumLiteral: dialect.LiteralNone,
			EnumStorage: dialect.EnumStorageNone,
		},
	}
	for b, w := range cases {
		got, ok := dialect.CarrierOf(b)
		if !ok {
			t.Fatalf("CarrierOf(%v) missing", b)
		}
		if !reflect.DeepEqual(got, w) {
			t.Errorf("carrier %s facts drifted:\n got %+v\nwant %+v", w.Name, got, w)
		}
	}
}

// TestExtendedBuiltinPins spot-checks the builtins beyond the 13
// V1 carriers: stock pins (pins.json is the full authority) and
// the numeric classification of Number/BigFloat.
func TestExtendedBuiltinPins(t *testing.T) {
	cases := map[dialect.BuiltinType]struct {
		pin      uint64
		hasPin   bool
		scalar   dialect.ScalarKind
		numeric  bool
		required bool
	}{
		dialect.BuiltinNumber:         {pin: 7, hasPin: true, numeric: true},
		dialect.BuiltinEntity:         {pin: 240, hasPin: true, scalar: dialect.ScalarEntity},
		dialect.BuiltinList:           {pin: 19, hasPin: true, scalar: dialect.ScalarList},
		dialect.BuiltinMap:            {pin: 217, hasPin: true, scalar: dialect.ScalarMap},
		dialect.BuiltinEventID:        {pin: 358, hasPin: true},
		dialect.BuiltinPropID:         {hasPin: false},
		dialect.BuiltinProperty:       {pin: 180, hasPin: true},
		dialect.BuiltinScriptID:       {pin: 286, hasPin: true},
		dialect.BuiltinStaticScriptID: {pin: 287, hasPin: true},
		dialect.BuiltinComponent:      {pin: 164, hasPin: true},
	}
	for b, w := range cases {
		row, ok := dialect.CarrierOf(b)
		if !ok {
			t.Fatalf("CarrierOf(%v) missing", b)
		}
		if row.Pin != w.pin || row.HasPin != w.hasPin || row.Scalar != w.scalar || row.Numeric != w.numeric || row.Required != w.required {
			t.Errorf("%s: pin=%d/%v scalar=%v numeric=%v required=%v, want pin=%d/%v scalar=%v numeric=%v required=%v",
				row.Name, row.Pin, row.HasPin, row.Scalar, row.Numeric, row.Required,
				w.pin, w.hasPin, w.scalar, w.numeric, w.required)
		}
		wantZero := dialect.ZeroNone
		switch b {
		case dialect.BuiltinList:
			wantZero = dialect.ZeroList
		case dialect.BuiltinMap:
			wantZero = dialect.ZeroMap
		}
		if row.ZeroKind != wantZero {
			t.Errorf("%s: extended builtin must have ZeroKind %v, got %v", row.Name, wantZero, row.ZeroKind)
		}
	}
}

type pinsFixture struct {
	Provenance string            `json:"provenance"`
	Pins       map[string]uint64 `json:"pins"`
}

// TestPinsMatchStockFixture proves the table's pins are exactly
// the pins extracted from stock BuiltinSymbol.json — the drift
// check between this package and the real OB56 mirror data.
func TestPinsMatchStockFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "core", "dialect-carrier", "pins.json"))
	if err != nil {
		t.Fatal(err)
	}
	var f pinsFixture
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	got := map[string]uint64{}
	for _, p := range dialect.Pins() {
		if _, dup := got[p.Name]; dup {
			t.Fatalf("duplicate pin for %q", p.Name)
		}
		got[p.Name] = p.ID
		// Pins() must agree with the row it came from.
		row, _ := dialect.CarrierOf(p.Type)
		if row.Pin != p.ID || row.Required != p.Required {
			t.Fatalf("Pins() row for %q disagrees with CarrierOf", p.Name)
		}
	}
	if !reflect.DeepEqual(got, f.Pins) {
		t.Fatalf("Pins() = %v, want stock fixture %v", got, f.Pins)
	}
}

func pinsByType() map[dialect.BuiltinType]uint64 {
	m := map[dialect.BuiltinType]uint64{}
	for _, p := range dialect.Pins() {
		m[p.Type] = p.ID
	}
	return m
}

func TestValidatePins(t *testing.T) {
	t.Run("exact pins pass", func(t *testing.T) {
		if err := dialect.ValidatePins(pinsByType()); err != nil {
			t.Fatalf("ValidatePins = %v", err)
		}
	})
	t.Run("missing required fails closed", func(t *testing.T) {
		m := pinsByType()
		delete(m, dialect.BuiltinInt64)
		err := dialect.ValidatePins(m)
		if err == nil || !strings.Contains(err.Error(), "int64") {
			t.Fatalf("err = %v, want int64 mention", err)
		}
	})
	t.Run("missing optional passes", func(t *testing.T) {
		m := pinsByType()
		delete(m, dialect.BuiltinColor)
		delete(m, dialect.BuiltinQuaternion)
		if err := dialect.ValidatePins(m); err != nil {
			t.Fatalf("ValidatePins = %v", err)
		}
	})
	t.Run("wrong pin fails closed", func(t *testing.T) {
		m := pinsByType()
		m[dialect.BuiltinInt] = 999
		err := dialect.ValidatePins(m)
		if err == nil || !strings.Contains(err.Error(), "int") {
			t.Fatalf("err = %v, want int mention", err)
		}
	})
	t.Run("pin for unpinned builtin fails closed", func(t *testing.T) {
		m := pinsByType()
		m[dialect.BuiltinPropID] = 42
		if err := dialect.ValidatePins(m); err == nil {
			t.Fatal("unexpected pin for PropID must fail")
		}
	})
	t.Run("bogus builtin key fails closed", func(t *testing.T) {
		m := pinsByType()
		m[dialect.BuiltinType(200)] = 1
		if err := dialect.ValidatePins(m); err == nil {
			t.Fatal("bogus BuiltinType key must fail")
		}
	})
	t.Run("multiple errors are joined", func(t *testing.T) {
		m := pinsByType()
		delete(m, dialect.BuiltinBool)
		m[dialect.BuiltinString] = 424242
		err := dialect.ValidatePins(m)
		if err == nil || !strings.Contains(err.Error(), "bool") || !strings.Contains(err.Error(), "string") {
			t.Fatalf("err = %v, want both bool and string", err)
		}
	})
}

// TestCarrierByPrimitiveLiteral pins the literal-class →
// carrier derivation the checker uses: class facts live in the
// rows, first row in declaration (precedence) order wins.
func TestCarrierByPrimitiveLiteral(t *testing.T) {
	cases := map[dialect.LiteralClass]dialect.BuiltinType{
		dialect.LiteralBool:   dialect.BuiltinBool,
		dialect.LiteralString: dialect.BuiltinString,
		dialect.LiteralInt:    dialect.BuiltinInt,
		dialect.LiteralFloat:  dialect.BuiltinFloat,
		dialect.LiteralColor:  dialect.BuiltinColor,
	}
	for class, want := range cases {
		row, ok := dialect.CarrierByPrimitiveLiteral(class)
		if !ok || row.Type != want {
			t.Errorf("CarrierByPrimitiveLiteral(%v) = %v,%v want %v", class, row.Type, ok, want)
		}
	}
	if _, ok := dialect.CarrierByPrimitiveLiteral(dialect.LiteralNone); ok {
		t.Error("LiteralNone must not resolve to a carrier")
	}
	// Vector carriers are structural: no row claims
	// PrimitiveLiteralVector (their EnumLiteral does), so the
	// primitive lookup correctly misses.
	if _, ok := dialect.CarrierByPrimitiveLiteral(dialect.LiteralVector); ok {
		t.Error("LiteralVector must not resolve via PrimitiveLiteral")
	}
}

func BenchmarkCarrierOf(b *testing.B) {
	for i := 0; i < b.N; i++ {
		if _, ok := dialect.CarrierOf(dialect.BuiltinInt64); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkCarrierByName(b *testing.B) {
	for i := 0; i < b.N; i++ {
		if _, ok := dialect.CarrierByName("Vector3"); !ok {
			b.Fatal("missing")
		}
	}
}
