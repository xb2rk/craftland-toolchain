package emit

import (
	"craftland/compiler/internal/contract"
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
// them in EMISSION order (index-aligned with f.Headers),
// each group in post-order encounter sequence: nested
// generic arguments land before the outer shape referencing
// them (stock probe 2026-12-30). Stock emits each group
// right after its referencing declaration's entry;
// grouping follows assemblyHeaderOrder, so a generic first
// referenced by a source-first component but also by an
// earlier-emitted tuple declares with the tuple.
func (b *builder) collectHeaderGenericsByHeader(f *ir.File) [][]genericDecl {
	seen := map[uint64]bool{}
	out := make([][]genericDecl, len(f.Headers))
	var visit func(t ir.TypeRef, hi int, span contract.Span)
	visit = func(t ir.TypeRef, hi int, span contract.Span) {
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
		for _, a := range gp.Args {
			visit(a, hi, span)
		}
		parts := make([]dialect.ID, 0, len(gp.Args))
		for _, a := range gp.Args {
			if aid, ok := b.assemblyTypeID(a); ok {
				parts = append(parts, dialect.IDFromUint64(aid))
			} else {
				// Never drop an argument silently: a
				// dropped slot shifts T0/T1 positions.
				b.diag(RuleEmitMissingID, span, "generic argument type unresolved")
				parts = append(parts, 0)
			}
		}
		out[hi] = append(out[hi], genericDecl{id: id, family: dialect.ID(fam), parts: parts})
	}
	var visitAlias func(t ir.TypeRef, hi int, span contract.Span)
	visitAlias = func(t ir.TypeRef, hi int, span contract.Span) {
		if ap, ok := t.Payload.(*ir.AliasPayload); ok {
			for _, alt := range ap.Alternatives {
				visitAlias(alt, hi, span)
			}
			return
		}
		visit(t, hi, span)
	}
	collectFields := func(fields []ir.Field, hi int) {
		for i := range fields {
			if fields[i].Type != nil {
				visit(*fields[i].Type, hi, fields[i].Span)
			}
		}
	}
	for _, hi := range assemblyHeaderOrder(f.Headers) {
		h := f.Headers[hi]
		switch pl := h.Payload.(type) {
		case *ir.TupleHeaderPayload:
			collectFields(pl.Fields, hi)
		case *ir.ComponentHeaderPayload:
			collectFields(pl.Fields, hi)
		case *ir.AliasHeaderPayload:
			// Alias leaves that are generic shapes carry
			// their declare-16 entry before the alias entry
			// (stock probe 2026-12-30, AList shape).
			visitAlias(pl.Type, hi, h.Span)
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
