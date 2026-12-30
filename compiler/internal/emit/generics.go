package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// genericDecl is one collected assembly generic declaration:
// the derived ID, its family tag, and its part IDs — all read
// from stamped TypeRefs (D4), never from the allocator table.
type genericDecl struct {
	id     uint64
	family dialect.ID
	parts  []dialect.ID
}

// collectHeaderGenerics computes the generic declarations one
// header file's assembly must carry, in encounter order
// recursing into generic argument shapes. Entry points mirror
// V1 assemblyPropertyTypeFor: tuple/component FIELD types only
// (event param types never register — Phase 8 C8). Only
// List/Map payloads declare; the erased all-object collapse
// (declared ID is the family tag itself) yields the bare
// family entry. Recursion follows payload args only, matching
// V1's Parts-chain walk (func/entity shapes declare nothing
// and are not recursed into).
// collectHeaderGenericsByHeader computes generic
// declarations grouped by the header that first references
// them (index-aligned with f.Headers), each group in
// encounter order recursing into generic argument shapes.
// Stock emits each group right after its referencing
// declaration's entry; later declarations' groups follow.
func (b *builder) collectHeaderGenericsByHeader(f *ir.File) [][]genericDecl {
	seen := map[uint64]bool{}
	out := make([][]genericDecl, len(f.Headers))
	var visit func(t ir.TypeRef, hi int)
	visit = func(t ir.TypeRef, hi int) {
		gp, ok := t.Payload.(*ir.GenericPayload)
		if !ok || (gp.Family != ir.FamilyList && gp.Family != ir.FamilyMap) {
			return
		}
		id, ok := b.assemblyTypeID(t)
		if !ok || id == 0 || seen[id] {
			return
		}
		seen[id] = true
		fam := dialect.AssemblyFamilyList
		if gp.Family == ir.FamilyMap {
			fam = dialect.AssemblyFamilyMap
		}
		if id == fam {
			out[hi] = append(out[hi], genericDecl{id: id, family: dialect.ID(id)})
			return
		}
		parts := make([]dialect.ID, 0, len(gp.Args))
		for _, a := range gp.Args {
			if aid, ok := b.assemblyTypeID(a); ok {
				parts = append(parts, dialect.IDFromUint64(aid))
			}
		}
		out[hi] = append(out[hi], genericDecl{id: id, family: dialect.ID(fam), parts: parts})
		for _, a := range gp.Args {
			visit(a, hi)
		}
	}
	collectFields := func(fields []ir.Field, hi int) {
		for i := range fields {
			if fields[i].Type != nil {
				visit(*fields[i].Type, hi)
			}
		}
	}
	for hi, h := range f.Headers {
		switch pl := h.Payload.(type) {
		case *ir.TupleHeaderPayload:
			collectFields(pl.Fields, hi)
		case *ir.ComponentHeaderPayload:
			collectFields(pl.Fields, hi)
		case *ir.EventHeaderPayload:
			// Event param types never register generic
			// declarations (V1 typeIDOfSource path).
		}
	}
	return out
}

func assemblyGenericMsg(id uint64, family dialect.ID, parts []dialect.ID) *wire.Msg {
	m := wire.NewMsg(wire.MsgUgcType)
	m.Set(wire.UgcType_Declare, wire.VarintValue(dialect.AssemblyGenericDeclare))
	m.Set(wire.UgcType_ID, wire.VarintValue(id))
	m.Set(wire.UgcType_GenericsID, wire.VarintValue(family.Uint64()))
	if len(parts) > 0 && parts[0] != 0 {
		m.Set(wire.UgcType_T0ID, wire.VarintValue(parts[0].Uint64()))
	}
	if len(parts) > 1 && parts[1] != 0 {
		m.Set(wire.UgcType_T1ID, wire.VarintValue(parts[1].Uint64()))
	}
	return m
}
