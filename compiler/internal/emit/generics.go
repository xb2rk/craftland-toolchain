package emit

import (
	"craftland/compiler/internal/dialect"
	"craftland/compiler/internal/ir"
	"craftland/compiler/internal/wire"
)

// genericDeclFor materializes the assembly generic
// declaration for one collected derived ID (V1
// emitAssemblyGeneric shape). Erased all-object families
// (1/216) are bare family entries; an ID with no frozen
// derived shape (or a non-List/Map kind) has no declaration.
func (b *builder) genericDeclFor(id uint64) (*wire.Msg, bool) {
	if id == 0 {
		return nil, false
	}
	if id == dialect.AssemblyFamilyList || id == dialect.AssemblyFamilyMap {
		return assemblyGenericMsg(id, id, nil), true
	}
	if b.deps.Reg == nil {
		return nil, false
	}
	dt, ok := b.deps.Reg.DerivedByID(dialect.IDFromUint64(id))
	if !ok || len(dt.Parts) == 0 {
		return nil, false
	}
	family := uint64(0)
	switch dt.Kind {
	case "List":
		family = dialect.AssemblyFamilyList
	case "Map":
		family = dialect.AssemblyFamilyMap
	}
	if family == 0 {
		return nil, false
	}
	return assemblyGenericMsg(id, family, dt.Parts), true
}

// collectHeaderGenerics computes the derived generic IDs one
// header file's assembly must declare, in encounter order
// recursing into derived part IDs (Phase 8R Inc9: internal to
// emit; the Inc3 session pre-pass and its kind-keyed collect
// table are gone). Entry points are exactly the type
// positions the old collect table visited: tuple/component
// field types and event param types, per header in file
// order. Other kinds reference no property/event type.
func (b *builder) collectHeaderGenerics(f *ir.File) []uint64 {
	seen := map[uint64]bool{}
	var order []uint64
	var collect func(id uint64)
	collect = func(id uint64) {
		if id == 0 || seen[id] {
			return
		}
		if id == dialect.AssemblyFamilyList || id == dialect.AssemblyFamilyMap {
			seen[id] = true
			order = append(order, id)
			return
		}
		if b.deps.Reg == nil {
			return
		}
		dt, ok := b.deps.Reg.DerivedByID(dialect.IDFromUint64(id))
		if !ok || len(dt.Parts) == 0 {
			return
		}
		family := uint64(0)
		switch dt.Kind {
		case "List":
			family = dialect.AssemblyFamilyList
		case "Map":
			family = dialect.AssemblyFamilyMap
		}
		if family == 0 {
			return
		}
		seen[id] = true
		order = append(order, id)
		for _, part := range dt.Parts {
			collect(part)
		}
	}
	collectFields := func(fields []ir.Field) {
		for i := range fields {
			if fields[i].Type == nil {
				continue
			}
			if id, ok := b.assemblyTypeID(*fields[i].Type); ok {
				collect(id)
			}
		}
	}
	for _, h := range f.Headers {
		switch pl := h.Payload.(type) {
		case *ir.TupleHeaderPayload:
			collectFields(pl.Fields)
		case *ir.ComponentHeaderPayload:
			collectFields(pl.Fields)
		case *ir.EventHeaderPayload:
			for _, prm := range pl.Params {
				if id, ok := b.assemblyTypeID(prm.Type); ok {
					collect(id)
				}
			}
		}
	}
	return order
}

func assemblyGenericMsg(id, family uint64, parts []uint64) *wire.Msg {
	m := wire.NewMsg(wire.MsgUgcType)
	m.Set(wire.UgcType_Declare, wire.VarintValue(dialect.AssemblyGenericDeclare))
	m.Set(wire.UgcType_ID, wire.VarintValue(id))
	m.Set(wire.UgcType_GenericsID, wire.VarintValue(family))
	if len(parts) > 0 && parts[0] != 0 {
		m.Set(wire.UgcType_T0ID, wire.VarintValue(parts[0]))
	}
	if len(parts) > 1 && parts[1] != 0 {
		m.Set(wire.UgcType_T1ID, wire.VarintValue(parts[1]))
	}
	return m
}
