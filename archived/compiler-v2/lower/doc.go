// Package lower normalises a resolved AST (ast + bind.BoundFile) into the
// sealed typed ir.Program. Lowering is deterministic and pure: no IO, no env,
// no goroutines, no map-order dependence.
package lower
