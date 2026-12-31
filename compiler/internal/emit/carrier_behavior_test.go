package emit

import (
	"testing"

	"craftland/compiler/internal/dialect"
)

// TestCarrierBehaviorTablesExhaustive pins the Phase 8R Inc5
// tables against the dialect fact rows: adding a ZeroKind or a
// LiteralKind without a behavior row goes red here, the same
// way a HeaderKind without a stage row does (Inc3).
func TestCarrierBehaviorTablesExhaustive(t *testing.T) {
	// Every non-None ZeroKind used by a carrier row needs a
	// wire constructor; ZeroNone must stay rowless (empty value).
	usedZero := map[dialect.ZeroKind]bool{}
	for _, row := range dialect.AllCarriers() {
		if row.ZeroKind != dialect.ZeroNone {
			usedZero[row.ZeroKind] = true
		}
	}
	for zk := range usedZero {
		if _, ok := zeroWireByKind[zk]; !ok {
			t.Errorf("zero kind %d used by a carrier row has no zeroWireByKind entry", zk)
		}
	}
	if _, ok := zeroWireByKind[dialect.ZeroNone]; ok {
		t.Errorf("ZeroNone must not have a zeroWireByKind row (it encodes as the empty VarValue)")
	}
	for zk := range zeroWireByKind {
		if zk == dialect.ZeroNone {
			t.Errorf("zeroWireByKind carries a ZeroNone row")
		}
		if mk := zeroWireByKind[zk](); mk == nil {
			t.Errorf("zeroWireByKind[%d] constructor returned nil", zk)
		}
	}

	// Every literal kind needs a default encode func (Inc9b
	// func-table form; the Inc5 plan enums are gone). The
	// literal-cast matrix itself moved to sema in Inc9b and
	// is pinned by TestLitCastAction in sema.
	kinds := []dialect.LiteralKind{
		dialect.LitInt, dialect.LitFloat, dialect.LitImag, dialect.LitString,
		dialect.LitRune, dialect.LitBool, dialect.LitNil, dialect.LitColor,
		dialect.LitVector2, dialect.LitVector3,
	}
	for _, k := range kinds {
		if fn, ok := encodeDefaultTable[k]; !ok || fn == nil {
			t.Errorf("literal kind %d has no encodeDefaultTable row", k)
		}
	}

	// Special encode rows and enum-decode families must key
	// on real carriers with non-nil behavior.
	for key, fn := range encodeSpecialTable {
		if _, ok := dialect.CarrierOf(key.target); !ok {
			t.Errorf("encodeSpecialTable keys on unknown carrier %d", key.target)
		}
		if fn == nil {
			t.Errorf("encodeSpecialTable[%v] has a nil func", key)
		}
	}
	for carrier, fam := range enumDecodeFamilyTable {
		if _, ok := dialect.CarrierOf(carrier); !ok {
			t.Errorf("enumDecodeFamilyTable keys on unknown carrier %d", carrier)
		}
		for kind, fn := range fam {
			if fn == nil {
				t.Errorf("enumDecodeFamilyTable[%d][%d] has a nil func", carrier, kind)
			}
		}
	}
	for kind, fn := range enumDecodeDefaultTable {
		if fn == nil {
			t.Errorf("enumDecodeDefaultTable[%d] has a nil func", kind)
		}
	}
	for kind, carrier := range enumItemTargetByKind {
		if _, ok := dialect.CarrierOf(carrier); !ok {
			t.Errorf("enumItemTargetByKind[%d] = unknown carrier %d", kind, carrier)
		}
	}
}
