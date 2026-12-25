package sema

import (
	"craftland/compiler-v2/internal/diag"
	"craftland/compiler-v2/internal/ir"
)

// Resolver binds names and types, producing a resolved IR ready for lowering.
//
// Boundary: sema owns meaning (symbols, types, rules). It depends on IR but
// must not depend on backend/model encoding details. That keeps language rules
// testable without a target.
type Resolver interface {
	Resolve(mod *ir.Module) diag.Diagnostics
}
