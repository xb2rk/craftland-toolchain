package compiler

// Type semantics shared by lowering, casts and control flow.

import (
	"craftland/compiler/internal/carrier"
	wire "craftland/compiler/internal/compwire"
	"craftland/compiler/internal/syntax"
)

// isKnownType reports whether typ names a language value type that can carry
// a default value. Scalar carriers have populated zeros; every other known
// type (enum, nominal, alias, tuple, collection, entity, object) uses an
// empty VarValue as its zero.
func (c *graphCtx) isKnownType(file, typ string) bool {
	if carrier.Table.IsValueCarrier(typ) {
		return true
	}
	if typ == "object" || isEntity(typ) {
		return true
	}
	if _, _, _, ok := syntax.CollectionTypes(typ); ok {
		return true
	}
	if _, ok := c.tupleDeclarationAt(file, typ); ok {
		return true
	}
	if c.aliasDeclaration(file, typ) != nil {
		return true
	}
	if len(c.nominalParents(file, typ)) != 0 || c.nominalAssignable(file, "object", typ) {
		return true
	}
	if c.enumElement(file, typ) != "" || c.enumScalar(file, typ) != "" {
		return true
	}
	// An enum without an explicit carrier is int-backed, which enumScalar
	// reports; this fallback covers declarations not yet resolved above.
	if _, ok := c.visibleDeclAt(file, "enum", typ); ok {
		return true
	}
	return false
}

// scalarCarrier follows enum element/scalar bases and nominal parents until
// it reaches a scalar primitive. It returns "" for reference-like values.
func (c *graphCtx) scalarCarrier(file, typ string) string {
	seen := map[string]bool{}
	for typ != "" && !seen[typ] {
		seen[typ] = true
		if carrier.Table.IsValueCarrier(typ) {
			return typ
		}
		if base := c.enumElement(file, typ); base != "" {
			typ = base
			continue
		}
		if scalar := c.enumScalar(file, typ); scalar != "" {
			typ = scalar
			continue
		}
		if parents := c.nominalParents(file, typ); len(parents) != 0 {
			typ = parents[len(parents)-1]
			continue
		}
		return ""
	}
	return ""
}

// nilCastDefault is the value produced by (nil as T): the scalar zero of
// T's carrier chain when one exists, otherwise nil (caller emits {}).
func (c *graphCtx) nilCastDefault(file, typ string) *wire.Msg {
	if carrier := c.scalarCarrier(file, typ); carrier != "" {
		return c.scalarDefault(carrier)
	}
	return nil
}

// Counted loops accept int, float and Number operands for their bounds
// and step; int64 and BigFloat are rejected by stock
// (Error_NonNumericForLoop). Branch conditions are passed to the runtime
// as bound operands.
func loopIndexType(actual string) bool {
	return actual == "int" || actual == "float" || actual == "Number"
}
