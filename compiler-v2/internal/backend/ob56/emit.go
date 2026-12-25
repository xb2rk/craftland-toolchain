package ob56

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
	"craftland/compiler-v2/internal/model"
)

// Emitter renders a lowered IR unit into target bytes using a schema registry.
//
// Boundary: the backend owns encoding/byte layout and nothing else. It consumes
// typed IR + model descriptors; it must not reach back into syntax/sema or read
// source files. One owner, one place for encoding decisions.
type Emitter interface {
	Emit(mod *ir.Module, schema model.SchemaRegistry) ([]byte, diag.Diagnostics)
}
