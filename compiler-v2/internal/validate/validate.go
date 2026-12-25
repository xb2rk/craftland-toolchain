package validate

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/model"
)

// Validator checks an emitted artifact against the model/invariants.
//
// Boundary: validation is independent of emit/bind internals on purpose.
// A validator that reuses emitter code would just agree with its own bugs;
// reading bytes + model keeps it honest.
type Validator interface {
	Validate(artifact []byte, schema model.SchemaRegistry) diag.Diagnostics
}
