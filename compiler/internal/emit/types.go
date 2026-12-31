package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
)

// Erased collection type spellings in the mirror (V1
// storageTypeIDFor). Single-sourced here because emit is the
// only consumer.
const (
	erasedListType = "List<object>"
	erasedMapType  = "Map<object, object>"
	funcPointType  = "FuncPoint"
)

// scalarType builds the IR scalar TypeRef for a carrier.
func scalarType(c dialect.BuiltinType) ir.TypeRef {
	row, _ := dialect.CarrierOf(c)
	return ir.TypeRef{Class: ir.TypeScalar, Carrier: c, Scalar: row.Scalar}
}

// scalarCarrierOf returns the resolved scalar carrier of a
// type: the D3 stamp lower recorded from sema's ScalarCarrier
// decision (named types included), falling back to the directly
// recorded carrier for scalar refs.
func scalarCarrierOf(t ir.TypeRef) dialect.BuiltinType {
	if t.ScalarCarrier != dialect.BuiltinUnknown {
		return t.ScalarCarrier
	}
	return carrierOf(t)
}

// carrierOf returns the builtin carrier handle for a type when
// one is directly recorded (scalar types and named types over
// a scalar record Scalar on the envelope).
func carrierOf(t ir.TypeRef) dialect.BuiltinType {
	if t.Carrier != dialect.BuiltinUnknown {
		return t.Carrier
	}
	switch t.Scalar {
	case dialect.ScalarBool:
		return dialect.BuiltinBool
	case dialect.ScalarString:
		return dialect.BuiltinString
	case dialect.ScalarInt:
		return dialect.BuiltinInt
	case dialect.ScalarFloat:
		return dialect.BuiltinFloat
	case dialect.ScalarList:
		return dialect.BuiltinList
	case dialect.ScalarMap:
		return dialect.BuiltinMap
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok {
		switch gp.Family {
		case ir.FamilyList:
			return dialect.BuiltinList
		case ir.FamilyMap:
			return dialect.BuiltinMap
		}
	}
	return dialect.BuiltinUnknown
}

func pinOf(c dialect.BuiltinType) (uint64, bool) {
	row, ok := dialect.CarrierOf(c)
	if !ok || !row.HasPin {
		return 0, false
	}
	return row.Pin, true
}

// storageTypeIDOK reads the storage projection stamped by
// lower (sema's storageRules table, Phase 8R Inc2). Emit never
// re-resolves a type name or recovers identity: a missing
// stamp is a miss the caller diagnoses, fail-closed.
func (b *builder) storageTypeIDOK(t ir.TypeRef) (uint64, bool) {
	if t.IDs.HasStorage {
		return t.IDs.Storage.Uint64(), true
	}
	return 0, false
}

// namedDisplayName returns the display name of a named type
// ref (diagnostics only; never identity).
func namedDisplayName(t ir.TypeRef) string {
	_, n, _ := t.Named()
	return n
}

// typeIDOfOK reads the declared projection stamped by lower.
// Scalar pins remain a dialect fact read directly from the
// typed carrier (no name involved), matching the pre-stamp
// scalar branch for hand-built IR in tests.
func (b *builder) typeIDOfOK(t ir.TypeRef) (uint64, bool) {
	if t.IDs.HasDeclared {
		return t.IDs.Declared.Uint64(), true
	}
	if t.Class == ir.TypeScalar {
		if id, ok := pinOf(t.Carrier); ok {
			return id, true
		}
	}
	return 0, false
}

// returnTypeIDOf reads the return projection stamped by lower
// (V1 returnTypeID overrides applied in sema: Property and
// enum results carry their own IDs; everything else storage).
func (b *builder) returnTypeIDOf(t ir.TypeRef) (uint64, bool) {
	if t.IDs.HasReturn {
		return t.IDs.Return.Uint64(), true
	}
	return b.storageTypeIDOK(t)
}

// storageTypeID is the diag-free convenience form for sites
// where a miss has already been diagnosed upstream.
func (b *builder) storageTypeID(t ir.TypeRef) uint64 {
	id, _ := b.storageTypeIDOK(t)
	return id
}

// apiID reads a stock API ID for an emit-synthesized intrinsic
// call from the frozen table session built over
// IntrinsicAPINames (D4). User-code builtin calls carry their
// ID stamped on CallPayload instead (D3) and never reach here.
func (b *builder) apiID(module, name string) (uint64, bool) {
	id, ok := b.deps.IntrinsicAPIs[APIKey{Library: module, Name: name}]
	return id.Uint64(), ok
}

// Event and property IDs are stamped on IR by lower (D3);
// emit never resolves them through the Registry. The remaining
// oracle read in this file is apiID for emit-synthesized
// intrinsic calls, replaced by a frozen table in D4.

// typeLiteralID resolves a typeof/type-value position to its
// wire ID (storage projection; V3 typeLiteralID shape).
func (b *builder) typeLiteralID(t ir.TypeRef) uint64 {
	// Unknown typeof target: stock emits the -1 sentinel
	// (probe 2026-12-30, typeof(NopeComp)).
	if t.Class == ir.TypeUnknown {
		return ^uint64(0)
	}
	if id, ok := b.storageTypeIDOK(t); ok {
		return id
	}
	if id, ok := b.typeIDOfOK(t); ok {
		return id
	}
	return 0
}

// typeNameOf renders a display name for a type (func-call
// naming and diagnostics only; never identity).
func typeNameOf(t ir.TypeRef) string {
	if t.Class == ir.TypeFunc {
		if fp, ok := t.Payload.(*ir.FuncPayload); ok && fp.Func != nil {
			return funcCallName(t)
		}
	}
	if n := namedDisplayName(t); n != "" {
		return n
	}
	if car := carrierOf(t); car != dialect.BuiltinUnknown {
		if row, ok := dialect.CarrierOf(car); ok {
			return row.Name
		}
	}
	if gp, ok := t.Payload.(*ir.GenericPayload); ok {
		name := familyName(gp.Family)
		if len(gp.Args) == 0 {
			return name
		}
		parts := make([]string, len(gp.Args))
		for i, a := range gp.Args {
			parts[i] = typeNameOf(a)
		}
		out := name + "<"
		for i, p := range parts {
			if i > 0 {
				out += ","
			}
			out += p
		}
		return out + ">"
	}
	return "object"
}

func familyName(f ir.GenericFamily) string {
	switch f {
	case ir.FamilyList:
		return "List"
	case ir.FamilyMap:
		return "Map"
	case ir.FamilyEntity:
		return "entity"
	}
	return "object"
}

// funcCallName renders the stock indirect-call display name:
// "Func(<param types>)<result>".
func funcCallName(t ir.TypeRef) string {
	fp, ok := t.Payload.(*ir.FuncPayload)
	if !ok || fp.Func == nil {
		return "Func()"
	}
	out := "Func("
	for i, p := range fp.Func.Sig.Params {
		if i > 0 {
			out += ","
		}
		out += typeNameOf(p.Type)
	}
	out += ")"
	if fp.Func.Sig.Result != nil {
		out += typeNameOf(*fp.Func.Sig.Result)
	}
	return out
}

// typePresent reports whether t carries any identity facts
// worth diagnosing over when its ID misses.
func typePresent(t ir.TypeRef) bool {
	return t.Class != ir.TypeUnknown && t.Class != ir.TypeVoid
}
