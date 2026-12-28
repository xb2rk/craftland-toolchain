package toolchain

import (
	"fmt"

	"craftland/compiler-v3/internal/dialect"
)

// ValidatePins fails closed when the descriptor or the mirror drifts
// from the pinned OB56 ABI:
//   - descriptor must be non-nil and structurally valid;
//   - every required opcode must be present with its pinned code;
//   - scalar carrier pins in the mirror must match the descriptor's
//     builtin table (required scalars must exist).
//
// Session must call this at generation-construction time; a nil
// descriptor (the v2.5 failure mode where the descriptor existed but
// was never loaded) is an error here, not a silent default.
func ValidatePins(desc *dialect.Descriptor, mirror *Mirror) error {
	if desc == nil {
		return fmt.Errorf("toolchain: nil descriptor (session must pass dialect.OB56Descriptor() or an equivalent validated descriptor)")
	}
	if err := desc.Validate(); err != nil {
		return fmt.Errorf("toolchain: descriptor: %w", err)
	}
	lk := dialect.NewLookup(desc)
	pinned := map[dialect.OpcodeName]int64{}
	for _, op := range dialect.OB56Opcodes() {
		pinned[op.Name] = op.Code
	}
	for _, name := range dialect.RequiredOpcodes {
		code, ok := lk.Opcode(name)
		if !ok {
			return fmt.Errorf("toolchain: required opcode %q missing from descriptor", name)
		}
		if want, known := pinned[name]; known && code != want {
			return fmt.Errorf("toolchain: opcode %q = %d, want pinned OB56 code %d", name, code, want)
		}
	}
	if mirror == nil {
		return fmt.Errorf("toolchain: nil mirror")
	}
	if desc.Pins.Mirror != "" {
		if got := mirror.Digest().String(); got != desc.Pins.Mirror {
			return fmt.Errorf("toolchain: mirror digest %s does not match descriptor pin %s", got, desc.Pins.Mirror)
		}
	}
	if err := mirror.ValidateScalars(); err != nil {
		return fmt.Errorf("toolchain: %w", err)
	}
	return nil
}
