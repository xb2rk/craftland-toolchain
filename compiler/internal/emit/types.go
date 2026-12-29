package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/sema"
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

// symbolOf recovers the sema identity of a named IR type from
// its numeric ID (lower filled SymbolID from the allocator).
// It serves structural checks (tuple detection), never type-ID
// resolution — that reads the stamped projections only.
func (b *builder) symbolOf(t ir.TypeRef) (sema.SymbolID, bool) {
	if !t.HasSymbol {
		return sema.SymbolID{}, false
	}
	id, ok := b.numToSym[t.SymbolID.Uint64()]
	return id, ok
}

// typeIDOfOK reads the declared projection stamped by lower.
// Scalar pins remain a dialect fact read directly from the
// typed carrier (no name involved), matching the pre-stamp
// scalar branch for hand-built IR in tests.
func (b *builder) typeIDOfOK(t ir.TypeRef) (uint64, bool) {
	if t.IDs.HasDeclared {
		return t.IDs.Declared.Uint64(), true
	}
	if t.HasSymbol {
		return t.SymbolID.Uint64(), true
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

// apiID resolves a mirror API ID by (library, name), falling
// back to the unique-across-files reading. Module may be a
// full path or a basename; both are tried (V3 apiID shape).
func (b *builder) apiID(module, name string) (uint64, bool) {
	if b.deps.Mirror == nil || name == "" {
		return 0, false
	}
	m := b.deps.Mirror
	for _, mod := range []string{module, baseName(module)} {
		if mod == "" || mod == "." {
			continue
		}
		if byFile, ok := m.APIsByFile[mod]; ok {
			if id, ok2 := byFile[name]; ok2 && id != 0 {
				return uint64(id), true
			}
		}
	}
	if id, ok := m.UniqueAPI(name); ok {
		return uint64(id), true
	}
	return 0, false
}

func baseName(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}

// propID resolves a component property ID through the single
// Registry-owned member lookup (Phase 8R Inc2); the former
// emit-local mirror scan duplicated assembly's propBinding.
func (b *builder) propID(owner sema.SymbolID, member string) (uint64, bool) {
	if b.deps.Reg == nil {
		return 0, false
	}
	id, _, ok := b.deps.Reg.PropBinding(owner, member, b.deps.Alloc)
	return id.Uint64(), ok
}

// eventIDForSymbol resolves an event value ID: allocated
// space for project events, joined stock/editor wire ID
// next (mirror/editor tables precomputed at Build), then the
// bare-name mirror fallback for registries built without the
// join.
func (b *builder) eventIDForSymbol(target sema.SymbolID) (uint64, bool) {
	if b.deps.Alloc != nil && target.Kind == sema.KindEvent {
		if space, ok := sema.SpaceForKind(target.Kind); ok {
			if id, ok2 := b.deps.Alloc.IDFor(space, target.String()); ok2 {
				return id.Uint64(), true
			}
		}
	}
	if b.deps.Reg != nil {
		if id, ok := b.deps.Reg.WireID(target); ok {
			return id.Uint64(), true
		}
	}
	return b.eventIDFor(target.Name)
}

// typeLiteralID resolves a typeof/type-value position to its
// wire ID (storage projection; V3 typeLiteralID shape).
func (b *builder) typeLiteralID(t ir.TypeRef) uint64 {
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
	if t.Name != "" {
		return t.Name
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
