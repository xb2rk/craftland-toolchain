package compiler

// Type semantics shared by lowering, casts and control flow.

import wire "craftland/compiler/internal/compwire"

// isKnownType reports whether typ names a language value type that can carry
// a default value. Scalar carriers have populated zeros; every other known
// type (enum, nominal, alias, tuple, collection, entity, object) uses an
// empty VarValue as its zero.
func (c *graphCtx) isKnownType(file, typ string) bool {
	if c.scalarDefault(typ) != nil {
		return true
	}
	if typ == "object" || isEntity(typ) {
		return true
	}
	if _, _, _, ok := collectionTypes(typ); ok {
		return true
	}
	if _, ok := c.tupleDeclarationAt(file, typ); ok {
		return true
	}
	if len(c.visibleAliasTypes(file, typ)) != 0 {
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
		if c.scalarDefault(typ) != nil {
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

// coercibleTo collects stock's implicit control-value conversions: integer
// carriers are accepted as truthy bool conditions, and Number/int64 integer
// carriers are accepted where an int index is expected.
func coercibleTo(actual, expected string) bool {
	if actual == expected || canAssign(expected, actual) {
		return true
	}
	switch expected {
	case "int":
		return actual == "Number" || actual == "int64"
	case "bool":
		return actual == "int" || actual == "int64" || actual == "Number"
	}
	return false
}
