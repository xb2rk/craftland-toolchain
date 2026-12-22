package compiler

// Thin wrappers over the carrier registry (internal/carrier, V2-3e).
// The registry owns every carrier fact; these keep the established
// call shapes in bind/emit code. scalarDefault needs graphCtx only
// for the historical literalVarValue side effect, which the registry
// zero for float no longer needs.

import (
	"fmt"

	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/loader"
)

func (c *graphCtx) scalarDefault(typ string) *wire.Msg {
	return carrier.Table.ZeroWire(typ)
}

func scalarZeroLiteral(carrierName string) string {
	return carrier.Table.ZeroLiteral(carrierName)
}

func primitiveLiteralType(s string) string { return carrier.Table.LiteralKind(s) }

func encodeLiteralValue(text, typeText string) *wire.Msg {
	return carrier.Table.EncodeLiteral(text, typeText)
}

// validateCarrierPins checks every registry pin against the mirror,
// failing closed on drift (D-033/D-050).
func validateCarrierPins(bs *loader.BuiltinSymbol) error {
	for _, s := range carrier.Table.Pins() {
		id, ok := bs.TypesByName[s.Name]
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
