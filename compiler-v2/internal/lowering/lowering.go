package lowering

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// Lowerer maps resolved (semantic) IR into a target-ready IR form.
//
// Boundary: lowering is where "language meaning" becomes "target-shaped data".
// It may consult model descriptors, but it must not encode bytes; byte layout
// belongs to the backend. Keeping this pure makes it deterministic and easy to
// golden-test.
type Lowerer interface {
	Lower(mod *ir.Module) (*ir.Module, diag.Diagnostics)
}
