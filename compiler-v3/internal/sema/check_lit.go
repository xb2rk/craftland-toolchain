package sema

import (
	"craftland/compiler-v3/internal/contract"
	"craftland/compiler-v3/internal/dialect"
	"craftland/compiler-v3/internal/frontend/ast"
)

func (c *checker) checkListLit(v *ast.ListLitExpr) TypeInfo {
	var elemType TypeInfo
	hasElem := false
	if v.Type != nil {
		gt := c.classify(*v.Type)
		if gt.Class == ClassUnknown {
			c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown list type %s", v.Type.Type.Name)
		} else if gt.Class == ClassGeneric && len(gt.Args) > 0 {
			elemType = gt.Args[0]
			hasElem = true
		}
	}
	for _, el := range v.Elems {
		var et TypeInfo
		if hasElem {
			et = c.checkExprExpected(el, elemType)
			if !c.ix.strictIn(et, elemType, true) {
				c.diag(contract.RuleSemaTypeMismatch, el.Span(), "list element type mismatch")
			}
		} else {
			et = c.checkExpr(el)
			elemType = et
			hasElem = true
		}
	}
	if v.Type != nil {
		return c.classify(*v.Type)
	}
	return TypeInfo{Class: ClassGeneric, Family: ast.FamilyList, Args: []TypeInfo{elemType}}
}

func (c *checker) checkMapLit(v *ast.MapLitExpr) TypeInfo {
	var keyT, valT TypeInfo
	hasKV := false
	if v.Type != nil {
		gt := c.classify(*v.Type)
		if gt.Class == ClassUnknown {
			c.diag(contract.RuleSemaUnresolvedName, v.Type.Span_, "unknown map type %s", v.Type.Type.Name)
		} else if gt.Class == ClassGeneric && len(gt.Args) > 1 {
			keyT, valT, hasKV = gt.Args[0], gt.Args[1], true
		}
	}
	for _, item := range v.Items {
		var kt, vt TypeInfo
		if hasKV {
			kt = c.checkExprExpected(item.Key, keyT)
			vt = c.checkExprExpected(item.Value, valT)
			if !c.ix.strictIn(kt, keyT, true) || !c.ix.strictIn(vt, valT, true) {
				c.diag(contract.RuleSemaTypeMismatch, item.Span_, "map entry type mismatch")
			}
		} else {
			kt = c.checkExpr(item.Key)
			vt = c.checkExpr(item.Value)
			_ = kt
			_ = vt
		}
	}
	if v.Type != nil {
		return c.classify(*v.Type)
	}
	return TypeInfo{Class: ClassGeneric, Family: ast.FamilyMap}
}

func (c *checker) checkTupleLit(v *ast.TupleLitExpr) TypeInfo {
	res := c.ix.ResolveType(c.fid(), v.Qualifier, v.Name)
	var sym *Symbol
	if res.Found {
		sym = res.Symbol
	} else {
		c.diag(contract.RuleSemaUnresolvedName, v.Span_, "unknown tuple type %s", v.Name)
	}
	for _, f := range v.Fields {
		if sym == nil {
			c.checkExpr(f.Value)
			continue
		}
		var vt TypeInfo
		checkedWithExpect := false
		found := false
		for _, decl := range c.ix.mergedFields(sym) {
			if decl.Name == f.Name {
				found = true
				if decl.Type != nil {
					want := c.classifyInFile(sym.FileID, *decl.Type)
					vt = c.checkExprExpected(f.Value, want)
					checkedWithExpect = true
					if !c.ix.StrictAssignable(vt, want) {
						c.diag(contract.RuleSemaTypeMismatch, f.Value.Span(), "field %s type mismatch", f.Name)
					}
				}
				break
			}
		}
		if !checkedWithExpect {
			vt = c.checkExpr(f.Value)
		}
		_ = vt
		if !found {
			c.diag(contract.RuleSemaUnresolvedName, f.Span_, "type %s has no field %s", v.Name, f.Name)
		}
	}
	// Typed identity at construction (same boundary rule as vector
	// literals): the written spelling resolves once via dialect.
	bt, _ := dialect.BuiltinByName(v.Name)
	if sym != nil {
		return TypeInfo{Class: ClassNamed, Name: v.Name, Symbol: sym, Builtin: bt}
	}
	return TypeInfo{Class: ClassNamed, Name: v.Name, Builtin: bt}
}

func (c *checker) checkAnonFunc(fn *ast.AnonFuncExpr) {
	c.checkSigTypes(fn.Sig, fn.Span_)
	if fn.Async && fn.Sig.Result != nil {
		c.diag(contract.RuleSemaReturnMismatch, fn.Span_, "async func must not declare a result")
	}
	c.pushScope()
	for _, p := range fn.Sig.Params {
		c.define(p.Name, c.classify(p.Type))
	}
	savedResult, savedLoop, savedAsync := c.funcResult, c.inLoop, c.asyncCtx
	c.funcResult = fn.Sig.Result
	c.inLoop = 0
	c.asyncCtx = fn.Async
	c.checkBlock(fn.Body)
	c.funcResult, c.inLoop, c.asyncCtx = savedResult, savedLoop, savedAsync
	c.popScope()
	if fn.Sig.Result != nil && !blockHasValueReturn(fn.Body) {
		c.diag(contract.RuleSemaReturnMismatch, fn.Span_, "anonymous function may finish without returning")
	}
}

// --- calls ---
