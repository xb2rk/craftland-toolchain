package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) checkBinaryMode(op ast.BinaryOp, span contract.Span, left, right ast.Expr, allowInt64 bool) TypeInfo {
	lt := c.checkExpr(left)
	rt := c.checkExpr(right)
	return c.checkBinaryOperands(op, span, lt, rt, allowInt64)
}

func isArithmeticOp(op ast.BinaryOp) bool {
	switch op {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod:
		return true
	}
	return false
}

func isStringScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinString || (t.Class == ClassScalar && t.Scalar == dialect.ScalarString)
}

func isBoolScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinBool || (t.Class == ClassScalar && t.Scalar == dialect.ScalarBool)
}

func isIntScalar(t TypeInfo) bool {
	return t.Builtin == dialect.BuiltinInt
}

// numberScalarType mirrors V1 numberType spellings for vector
// scalar operands: int, float, Number. The Number define may arrive
// as an alias union (Builtin unset), so DomainOf counts too.

// numberScalarType mirrors V1 numberType spellings for vector
// scalar operands: int, float, Number. The Number define may arrive
// as an alias union (Builtin unset), so DomainOf counts too.
func numberScalarType(t TypeInfo) bool {
	switch t.Builtin {
	case dialect.BuiltinInt, dialect.BuiltinFloat, dialect.BuiltinNumber:
		return true
	}
	switch DomainOf(t) {
	case DomainInt, DomainFloat, DomainNumber:
		return true
	}
	return false
}

func canOrder(t TypeInfo) bool {
	if t.Class == ClassScalar && t.Scalar == dialect.ScalarNil {
		return true
	}
	switch DomainOf(t) {
	case DomainInt, DomainInt64, DomainFloat, DomainNumber, DomainBigFloat:
		return true
	}
	return false
}

func (c *checker) checkCast(v *ast.CastExpr) TypeInfo {
	src := c.checkExpr(v.Value)
	target := c.classify(v.Type)
	if target.Class == ClassUnknown {
		c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown cast target %s", v.Type.Type.Name)
		return target
	}
	// Casting to a tuple type is allowed only from object or
	// List<object> (V1 tupleCastAllowed, D-5).
	if target.Symbol != nil && target.Symbol.ID.Kind == KindTuple {
		allowed := isObjectTop(src) ||
			(src.Class == ClassGeneric && src.Family == ast.FamilyList && len(src.Args) == 1 && isObjectTop(src.Args[0]))
		if !allowed {
			c.diag(contract.RuleSemaTypeMismatch, v.Span_, "cannot cast %s to tuple type", typeName(src))
		}
	}
	return target
}
