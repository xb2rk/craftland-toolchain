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

	// Every literal kind needs a default encode plan and a cast
	// default mode; kinds with a natural carrier need a
	// litCarrierByKind row. LitNil has no carrier by construction.
	kinds := []dialect.LiteralKind{
		dialect.LitInt, dialect.LitFloat, dialect.LitImag, dialect.LitString,
		dialect.LitRune, dialect.LitBool, dialect.LitNil, dialect.LitColor,
	}
	for _, k := range kinds {
		if _, ok := defaultEncodePlan[k]; !ok {
			t.Errorf("literal kind %d has no defaultEncodePlan row", k)
		}
		if _, ok := castLitDefaultMode[k]; !ok {
			t.Errorf("literal kind %d has no castLitDefaultMode row", k)
		}
		if k != dialect.LitNil {
			if _, ok := litCarrierByKind[k]; !ok {
				t.Errorf("literal kind %d has no litCarrierByKind row", k)
			}
		}
	}

	// Special encode/cast rows must key on real carriers.
	for key := range encodePlanTable {
		if _, ok := dialect.CarrierOf(key.target); !ok {
			t.Errorf("encodePlanTable keys on unknown carrier %d", key.target)
		}
	}
	for key := range castLitSpecialTable {
		if _, ok := dialect.CarrierOf(key.target); !ok {
			t.Errorf("castLitSpecialTable keys on unknown carrier %d", key.target)
		}
	}
	for carrier := range enumDecodeCarrierFamilies {
		if _, ok := dialect.CarrierOf(carrier); !ok {
			t.Errorf("enumDecodeCarrierFamilies keys on unknown carrier %d", carrier)
		}
	}
	for kind, carrier := range enumItemTargetByKind {
		if _, ok := dialect.CarrierOf(carrier); !ok {
			t.Errorf("enumItemTargetByKind[%d] = unknown carrier %d", kind, carrier)
		}
	}
}
