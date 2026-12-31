package lower

import (
	"strconv"

	"craftland/compiler/internal/contract"
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/frontend/ast"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
)

// convertBySpan copies the checker-resolved handle for one
// type position (keyed by the DomainType's own span in
// CheckResult.TypesBySpan) into IR form. A miss is a checker
// bug surfaced as lower.type_missing — lower never falls back
// to resolving the spelling itself.
func (l *lowerer) convertBySpan(dt ast.DomainType) ir.TypeRef {
	h, ok := l.res.TypesBySpan[dt.Span()]
	if !ok {
		l.diag(RuleLowerTypeMissing, dt.Span(), "no checked type for type position")
		return unknownTypeRef()
	}
	return l.convertType(h, dt.Span())
}

// unknownTypeRef is the fail-closed IR unknown: storage and
// return stamp the RetSub sentinel, matching the projection
// emit applied to TypeUnknown before stamping existed.
func unknownTypeRef() ir.TypeRef {
	return ir.TypeRef{
		Class: ir.TypeUnknown,
		IDs: ir.TypeIDs{
			Storage: dialect.RetSub, HasStorage: true,
			Return: dialect.RetSub, HasReturn: true,
		},
	}
}

// stampIDs fills the wire-ID projections of out from the sema
// resolver. Lower runs after the allocator freeze, so this is
// the one place resolution happens; emit/assembly only read.
func (l *lowerer) stampIDs(out ir.TypeRef, h sema.TypeHandle) ir.TypeRef {
	set := l.reg.TypeIDs(h)
	out.IDs = ir.TypeIDs{
		Storage: set.Storage, HasStorage: set.HasStorage,
		Declared: set.Declared, HasDeclared: set.HasDeclared,
		Return: set.Return, HasReturn: set.HasReturn,
	}
	return out
}

// convertBySpanSoft is convertBySpan without the diag: a
// miss yields the unknown sentinel. Used only for typeof,
// whose target stock treats dynamically when unresolvable
// (typeof(NopeComp) emits the -1 sentinel, probe 2026-12-30).
func (l *lowerer) convertBySpanSoft(dt ast.DomainType) ir.TypeRef {
	h, ok := l.res.TypesBySpan[dt.Span()]
	if !ok {
		return unknownTypeRef()
	}
	return l.convertType(h, dt.Span())
}

func (l *lowerer) convertBySpanPtr(dt *ast.DomainType) *ir.TypeRef {
	if dt == nil {
		return nil
	}
	t := l.convertBySpan(*dt)
	return &t
}

// convertType renders one resolved sema handle into IR form.
// Numeric identity comes from the frozen allocator only:
// scalar pins live in the dialect carrier row, named project
// symbols come from their allocation space, structural shapes
// from the derived table interned before the freeze.
func (l *lowerer) convertType(h sema.TypeHandle, span contract.Span) ir.TypeRef {
	if !h.Valid() {
		l.diag(RuleLowerTypeMissing, span, "invalid type handle")
		return unknownTypeRef()
	}
	switch p := h.Payload.(type) {
	case *sema.ScalarTypePayload:
		row, _ := dialect.CarrierOf(p.Carrier)
		out := ir.TypeRef{
			Class:         ir.TypeScalar,
			Carrier:       p.Carrier,
			Scalar:        row.Scalar,
			ColorCarrier:  p.Carrier == dialect.BuiltinColor,
			ScalarCarrier: p.Carrier,
		}
		return l.stampIDs(out, h)
	case *sema.NamedTypePayload:
		out := ir.TypeRef{Class: ir.TypeNamed, Payload: &ir.NamedTypePayload{Symbol: p.Target, Name: p.Target.Name}}
		if car, ok := l.reg.ScalarCarrier(h); ok {
			out.ScalarCarrier = car
			if row, ok2 := dialect.CarrierOf(car); ok2 {
				out.Scalar = row.Scalar
				out.ColorCarrier = car == dialect.BuiltinColor
			}
		}
		if _, ok, diag := l.numericID(h, p.Target); !ok && diag {
			l.diag(RuleLowerTypeIDMissing, span, "named type %s has no allocated ID", p.Target)
		}
		return l.stampIDs(out, h)
	case *sema.ListTypePayload:
		return l.convertGeneric(h, span, ir.FamilyList, []sema.TypeHandle{p.Elem})
	case *sema.MapTypePayload:
		return l.convertGeneric(h, span, ir.FamilyMap, []sema.TypeHandle{p.Key, p.Elem})
	case *sema.GenericTypePayload:
		return l.convertGeneric(h, span, p.Family, p.Args)
	case *sema.FuncTypePayload:
		out := ir.TypeRef{Class: ir.TypeFunc}
		ft := &ir.FuncTypeRef{Async: p.Async}
		for _, prm := range p.Params {
			pt := l.convertType(prm.Type, span)
			ft.Sig.Params = append(ft.Sig.Params, ir.Param{Type: pt, Out: prm.Out, Slot: -1})
		}
		if p.HasResult {
			rt := l.convertType(p.Result, span)
			ft.Sig.Result = &rt
		}
		out.Payload = &ir.FuncPayload{Func: ft}
		if _, ok := l.reg.DerivedTypeID(h); !ok {
			l.diag(RuleLowerTypeIDMissing, span, "func type has no derived ID")
		}
		return l.stampIDs(out, h)
	}
	l.diag(RuleLowerTypeMissing, span, "unhandled type payload %T", h.Payload)
	return unknownTypeRef()
}

func (l *lowerer) convertGeneric(h sema.TypeHandle, span contract.Span, fam ir.GenericFamily, args []sema.TypeHandle) ir.TypeRef {
	out := ir.TypeRef{Class: ir.TypeGeneric}
	gp := &ir.GenericPayload{Family: fam}
	for _, a := range args {
		gp.Args = append(gp.Args, l.convertType(a, span))
	}
	out.Payload = gp
	// Bare entity resolves through DerivedTypeID to the
	// dialect pin (240); every other generic shape must have
	// been interned before the freeze.
	if _, ok := l.reg.DerivedTypeID(h); !ok {
		l.diag(RuleLowerTypeIDMissing, span, "generic type has no derived ID")
	}
	return l.stampIDs(out, h)
}

// isMapTypeHandle reports whether a checked type handle is a
// map shape (direct Map<K,V> or generic family map), used to
// reclassify bare {} literals by their target type in expr.
func isMapTypeHandle(h sema.TypeHandle) bool {
	switch p := h.Payload.(type) {
	case *sema.MapTypePayload:
		return true
	case *sema.GenericTypePayload:
		return p.Family == dialect.FamilyMap
	}
	return false
}

// numericID resolves the allocated numeric ID for a named type
// handle. diag reports whether a miss is an error: project
// symbols must have been allocated by the symbol phase;
// builtin/editor named parts wait for the wire-ID join (Task 5)
// and stay symbol-less without a diagnostic.
func (l *lowerer) numericID(h sema.TypeHandle, target sema.SymbolID) (dialect.ID, bool, bool) {
	if target.Kind == sema.KindFuncPoint {
		id, ok := l.reg.DerivedTypeID(h)
		return id, ok, !ok
	}
	space, hasSpace := sema.SpaceForKind(target.Kind)
	if !hasSpace {
		return 0, false, false
	}
	id, ok := l.al.IDFor(space, target.String())
	if ok {
		return id, true, false
	}
	return 0, false, target.Origin == sema.OriginProject
}

// convertAlias renders an alias declaration's type expression
// verbatim: leaves come from TypesBySpan, operator nodes keep
// their tree shape (lower does not pick alternatives).
func (l *lowerer) convertAlias(e ast.AliasExpr, site string) ir.TypeRef {
	switch a := e.(type) {
	case *ast.AliasTypeExpr:
		return l.convertBySpan(a.Type)
	case *ast.AliasParenExpr:
		return l.convertAlias(a.Inner, site)
	case *ast.AliasBinaryExpr:
		op := ir.AliasOr
		if a.Op == ast.AliasAnd {
			op = ir.AliasAnd
		}
		alts := make([]ir.TypeRef, 2)
		for i, sub := range []ast.AliasExpr{a.Left, a.Right} {
			cs := site + "/" + strconv.Itoa(i)
			ct := l.convertAlias(sub, cs)
			if ct.Class == ir.TypeAlias {
				if ap, ok := ct.Payload.(*ir.AliasPayload); ok {
					ap.ChildID = l.reg.AliasChildID(cs)
					ap.HasChildID = ap.ChildID != 0
				}
			}
			alts[i] = ct
		}
		return ir.TypeRef{
			Class: ir.TypeAlias,
			// Alias roots carry no handle; emit's alias branch
			// projected them to object (0) — stamp that here
			// with presence bits (0 is a valid pin).
			IDs: ir.TypeIDs{
				Storage: 0, HasStorage: true,
				Return: 0, HasReturn: true,
			},
			Payload: &ir.AliasPayload{
				Op:           op,
				Alternatives: alts,
			},
		}
	default:
		l.diag(RuleLowerUnsupported, e.Span(), "unhandled alias expr %T", e)
		return unknownTypeRef()
	}
}
